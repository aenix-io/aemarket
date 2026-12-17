// The Posts tab (docs/design/content.md, "The composer" and the Posts tab):
// every variant as a queue grouped by day and as a week or month calendar
// with the accounts' posting slots, where dragging a post reschedules it.
// /content/posts/<id> opens the composer.

import { lazy, Suspense, useCallback, useMemo, useRef, useState, type KeyboardEvent } from "react";

import { useSales } from "../context";
import { contentHref } from "../routes";
import { Badge, EmptyState, ErrorState, Icon, Select, Skeleton, useDrag, usePendingDeletes, useToast, measureTargets, type Hit } from "../ui";
import { addDays, addMonths } from "../ui/dates";
import { BROWSER_VIEW_URL, contentApi } from "./api";
import { destMap, errorText, useAccounts, useDestinations, useLoad } from "./hooks";
import {
  DEST_ICON,
  DEST_SHORT,
  dayLabel,
  shortDay,
  dropId,
  filterVariants,
  firstLine,
  groupQueue,
  localTime,
  monthWeeks,
  movable,
  needsReconnect,
  plainError,
  rescheduleTo,
  slotsOn,
  STATUS_TONE,
  variantDay,
  weekDays,
  type QueueFilter,
} from "./logic";
import type { ContentScreenProps } from "./screens";
import { STATUSES, STATUS_LABEL, type AccountView, type CalendarSlot, type DestInfo, type VariantView } from "./types";

const Composer = lazy(() => import("./Composer"));

export default function PostsScreen({ route, id }: ContentScreenProps) {
  if (id) {
    return (
      <Suspense fallback={<Skeleton shape="text" />}>
        <Composer id={id} route={route} />
      </Suspense>
    );
  }
  return <PostsList route={route} />;
}

type Mode = "queue" | "week" | "month";

function PostsList({ route }: Pick<ContentScreenProps, "route">) {
  const { today, navigate, setQuery, state } = useSales();
  const q = route.query;
  const mode: Mode = q.view === "week" || q.view === "month" ? q.view : "queue";
  const anchor = q.at && /^\d{4}-\d{2}-\d{2}$/.test(q.at) ? q.at : today;
  const filter: QueueFilter = { destination: q.destination, account: q.account, status: q.status, article: q.article, q: q.q };

  const variants = useLoad(() => contentApi.variants(), []);
  const dests = useDestinations();
  const accounts = useAccounts();
  const range = mode === "month" ? monthWeeks(anchor) : [weekDays(anchor)];
  const from = range[0][0];
  const to = range[range.length - 1][6];
  const cal = useLoad(() => (mode === "queue" ? Promise.resolve(null) : contentApi.calendar(from, to)), [mode, from, to]);

  const gone = usePendingDeletes();
  const shown = useMemo(
    () => filterVariants((variants.data ?? []).filter((v) => !gone.has(`variant:${v.id}`)), filter),
    [variants.data, gone, filter.destination, filter.account, filter.status, filter.article, filter.q],
  );
  const byDest = destMap(dests.data);
  const accountsById = useMemo(() => new Map((accounts.data ?? []).map((a) => [a.id, a])), [accounts.data]);
  const toast = useToast();

  const [local, setLocal] = useState<Record<string, string>>({});
  const withLocal = useMemo(() => shown.map((v) => (local[v.id] ? { ...v, scheduled_at: local[v.id], day: undefined } : v)), [shown, local]);

  const reschedule = useCallback(
    async (v: VariantView, when: string) => {
      const before = v.scheduled_at ?? "";
      setLocal((m) => ({ ...m, [v.id]: when }));
      try {
        await contentApi.schedule(v.id, when);
        toast.change(`Moved to ${dayLabel(variantDay({ scheduled_at: when, created_at: when }), today)}, ${localTime(when)}`, async () => {
          await contentApi.schedule(v.id, before);
          setLocal((m) => {
            const n = { ...m };
            delete n[v.id];
            return n;
          });
          variants.reload();
        });
        variants.reload();
      } catch (e) {
        setLocal((m) => {
          const n = { ...m };
          delete n[v.id];
          return n;
        });
        toast.toast({ text: `The post was not moved: ${errorText(e)}`, tone: "error" });
      }
    },
    [toast, today, variants],
  );

  const articles = useMemo(() => {
    const ids = [...new Set((variants.data ?? []).map((v) => v.article_id).filter(Boolean))] as string[];
    return ids.map((x) => ({ value: x, label: x }));
  }, [variants.data]);

  const set = (patch: Record<string, string | undefined>) => setQuery(patch);

  return (
    <div className="sales-page cp-page" data-fb="content.posts">
      <div className="crm-toolbar cp-toolbar">
        <div className="ui-seg crm-seg" role="group" aria-label="View">
          {(["queue", "week", "month"] as Mode[]).map((m) => (
            <button key={m} type="button" aria-pressed={mode === m} className={mode === m ? "ui-pill-on" : ""} onClick={() => set({ view: m === "queue" ? undefined : m })}>
              {m === "queue" ? "Queue" : m === "week" ? "Week" : "Month"}
            </button>
          ))}
        </div>
        <Select
          label="Destination"
          placeholder="All destinations"
          clearable
          value={filter.destination ?? null}
          options={(dests.data ?? []).map((d) => ({ value: d.id, label: d.label }))}
          onChange={(v) => set({ destination: v ?? undefined })}
        />
        <Select
          label="Account"
          placeholder="All accounts"
          clearable
          value={filter.account ?? null}
          options={(accounts.data ?? []).map((a) => ({ value: a.id, label: `${a.name} · ${DEST_SHORT[a.destination]}` }))}
          onChange={(v) => set({ account: v ?? undefined })}
        />
        <Select
          label="Status"
          placeholder="Any status"
          clearable
          value={filter.status ?? null}
          options={STATUSES.map((s) => ({ value: s, label: STATUS_LABEL[s] }))}
          onChange={(v) => set({ status: v ?? undefined })}
        />
        {articles.length > 0 && (
          <Select label="Article" placeholder="Any article" clearable value={filter.article ?? null} options={articles} onChange={(v) => set({ article: v ?? undefined })} />
        )}
        <input className="ui-input cp-search" type="search" placeholder="Search the text" aria-label="Search the text" value={filter.q ?? ""} onChange={(e) => set({ q: e.target.value || undefined })} />
        <span className="ui-toolbar-gap" />
        {state.can_write && (
          <button type="button" className="ui-btn ui-btn-primary" onClick={() => navigate(contentHref("posts", "new"))}>
            <Icon name="plus" size={14} /> New post
          </button>
        )}
      </div>

      {variants.error ? (
        <ErrorState text={`The posts could not be loaded. ${variants.error}`} onRetry={variants.reload} />
      ) : !variants.data ? (
        <Skeleton shape="row" />
      ) : mode === "queue" ? (
        <Queue
          variants={withLocal}
          today={today}
          dests={byDest}
          accounts={accountsById}
          canWrite={state.can_write}
          canAdmin={!!state.can_admin}
          empty={(variants.data ?? []).length === 0}
          onOpen={(v) => navigate(contentHref("posts", v.id))}
          onNew={() => navigate(contentHref("posts", "new"))}
          onChanged={variants.reload}
        />
      ) : (
        <CalendarView
          mode={mode}
          weeks={range}
          anchor={anchor}
          today={today}
          variants={withLocal}
          slots={cal.data?.slots ?? []}
          accounts={accountsById}
          canWrite={state.can_write}
          onNav={(at) => set({ at: at === today ? undefined : at })}
          onOpen={(v) => navigate(contentHref("posts", v.id))}
          onMove={reschedule}
        />
      )}
    </div>
  );
}

// ---- the queue ----

interface QueueProps {
  variants: VariantView[];
  today: string;
  dests: Map<string, DestInfo>;
  accounts: Map<string, AccountView>;
  canWrite: boolean;
  canAdmin: boolean;
  empty: boolean;
  onOpen: (v: VariantView) => void;
  onNew: () => void;
  onChanged: () => void;
}

export function Queue(p: QueueProps) {
  const groups = groupQueue(p.variants, p.today);
  const listRef = useRef<HTMLDivElement>(null);
  if (groups.length === 0) {
    return p.empty ? (
      <EmptyState
        icon="text"
        text="No posts yet. Open an article and press Publish to write a post for each network, or write a single post here."
        primary={p.canWrite ? { label: "New post", run: p.onNew } : undefined}
      />
    ) : (
      <EmptyState icon="filter" text="No post matches these filters." />
    );
  }
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") {
      return;
    }
    const rows = Array.from(listRef.current?.querySelectorAll<HTMLElement>("[data-row]") ?? []);
    const i = rows.indexOf(document.activeElement as HTMLElement);
    const next = e.key === "ArrowDown" ? Math.min(rows.length - 1, i + 1) : Math.max(0, i - 1);
    if (rows[next]) {
      e.preventDefault();
      rows[next].focus();
    }
  };
  return (
    <div className="cp-queue" ref={listRef} onKeyDown={onKey}>
      {groups.map((g) => (
        <section key={g.key} className="crm-group" aria-label={g.label}>
          <h3 className={`crm-group-head cp-group-head${g.key === "attention" ? " ui-danger-text" : ""}`}>
            {g.label} <span className="crm-group-count ui-tnum">{g.variants.length}</span>
          </h3>
          <ul className="cp-rows">
            {g.variants.map((v) => (
              <QueueRow key={v.id} v={v} {...p} />
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

function QueueRow({ v, dests, accounts, canWrite, canAdmin, onOpen, onChanged }: { v: VariantView } & QueueProps) {
  const toast = useToast();
  const [url, setUrl] = useState("");
  const [busy, setBusy] = useState(false);
  const d = dests.get(v.destination);
  const acct = v.account_id ? accounts.get(v.account_id) : undefined;
  const act = async (label: string, fn: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await fn();
      toast.toast({ text: label, tone: "success" });
      onChanged();
    } catch (e) {
      toast.toast({ text: errorText(e), tone: "error" });
    } finally {
      setBusy(false);
    }
  };
  const time = localTime(v.scheduled_at || v.result?.published_at);
  return (
    <li className={`cp-row cp-row-${v.status}`}>
      <div
        className="cp-row-main"
        role="button"
        tabIndex={0}
        data-row
        aria-label={`${DEST_SHORT[v.destination]}: ${firstLine(v, 60)}, ${STATUS_LABEL[v.status]}`}
        onClick={() => onOpen(v)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            onOpen(v);
          }
        }}
      >
        <span className="cp-dest" title={d?.label ?? v.destination}>
          <Icon name={DEST_ICON[v.destination]} size={16} />
          <span className="cp-dest-label">{DEST_SHORT[v.destination]}</span>
        </span>
        <span className="cp-row-account ui-faint ui-ellipsis">{v.account_name || acct?.name || "No account"}</span>
        <span className="cp-row-text ui-ellipsis">{firstLine(v) || <span className="ui-placeholder">Empty</span>}</span>
        <span className="cp-row-time ui-tnum ui-faint">{time}</span>
        <Badge tone={STATUS_TONE[v.status]}>{STATUS_LABEL[v.status]}</Badge>
        {v.stale && <Badge tone="warning" title="The article changed since this was written">Article changed</Badge>}
        {v.checks.some((c) => c.level === "error") && v.status !== "published" && (
          <Icon name="alert" size={14} className="ui-danger-text" label="This post has problems to fix before approval" />
        )}
      </div>
      {v.status === "failed" && (
        <div className="cp-row-extra">
          <span className="ui-danger-text">{plainError(v.result?.error)}</span>
          {needsReconnect(acct) ? (
            <a className="ui-btn ui-btn-small" href={contentHref("channels")}>
              Reconnect {acct?.name}
            </a>
          ) : (
            canWrite && (
              <button type="button" className="ui-btn ui-btn-small" disabled={busy} onClick={() => act("The post will be tried again.", () => contentApi.retry(v.id))}>
                Retry
              </button>
            )
          )}
        </div>
      )}
      {v.status === "handed_off" && (
        <div className="cp-row-extra">
          {d?.connector === "browser" ? (
            <>
              <span>The browser stopped where you finish by hand.</span>
              {canAdmin && (
                <a className="ui-btn ui-btn-small" href={BROWSER_VIEW_URL} target="_blank" rel="noreferrer">
                  Open the browser view
                </a>
              )}
            </>
          ) : d?.connector === "git" ? (
            <>
              <span>The pull request is open and waits for checks or approval.</span>
              {v.result?.handoff && (
                <a className="ui-btn ui-btn-small" href={v.result.handoff} target="_blank" rel="noreferrer">
                  Open the pull request
                </a>
              )}
            </>
          ) : (
            <>
              {v.result?.handoff && (
                <a className="ui-btn ui-btn-small" href={v.result.handoff} target="_blank" rel="noreferrer">
                  Open the prefilled form
                </a>
              )}
              {canWrite && (
                <form
                  className="cp-inline-form"
                  onSubmit={(e) => {
                    e.preventDefault();
                    if (url.trim()) {
                      void act("Marked as published.", () => contentApi.markPublished(v.id, url.trim()));
                    }
                  }}
                >
                  <input className="ui-input ui-input-small" type="url" placeholder="Paste the post's address" aria-label="Address of the published post" value={url} onChange={(e) => setUrl(e.target.value)} />
                  <button type="submit" className="ui-btn ui-btn-small" disabled={busy || !url.trim()}>
                    Mark as published
                  </button>
                </form>
              )}
            </>
          )}
        </div>
      )}
      {v.status === "published" && v.result?.url && (
        <div className="cp-row-extra">
          <a href={v.result.url} target="_blank" rel="noreferrer" className="ui-link">
            {v.result.url}
          </a>
        </div>
      )}
    </li>
  );
}

// ---- the calendar ----

interface CalendarProps {
  mode: "week" | "month";
  weeks: string[][];
  anchor: string;
  today: string;
  variants: VariantView[];
  slots: CalendarSlot[];
  accounts: Map<string, AccountView>;
  canWrite: boolean;
  onNav: (at: string) => void;
  onOpen: (v: VariantView) => void;
  onMove: (v: VariantView, when: string) => void;
}

/** dropTargetsFirstSlots: slots sit inside days; the slot wins a hit. */
export function slotsFirst<T extends { id: string }>(ts: T[]): T[] {
  return [...ts].sort((a, b) => Number(b.id.startsWith("slot:")) - Number(a.id.startsWith("slot:")));
}

export function CalendarView(p: CalendarProps) {
  const rootRef = useRef<HTMLDivElement>(null);
  const byId = useMemo(() => new Map(p.variants.map((v) => [v.id, v])), [p.variants]);
  const byDay = useMemo(() => {
    const m = new Map<string, VariantView[]>();
    for (const v of p.variants) {
      if (!v.scheduled_at && !v.result?.published_at) {
        continue;
      }
      const d = variantDay(v);
      m.set(d, [...(m.get(d) ?? []), v]);
    }
    for (const list of m.values()) {
      list.sort((a, b) => (a.scheduled_at || a.result?.published_at || "").localeCompare(b.scheduled_at || b.result?.published_at || ""));
    }
    return m;
  }, [p.variants]);
  const drag = useDrag({
    getTargets: (item) => slotsFirst(measureTargets(rootRef.current, item, "y")),
    onDrop: (item: string, hit: Hit | null) => {
      const v = byId.get(item);
      if (!v || !hit) {
        return;
      }
      const when = rescheduleTo(hit.target, v.scheduled_at);
      if (when && when !== v.scheduled_at) {
        p.onMove(v, when);
      }
    },
    onClick: (item) => {
      const v = byId.get(item);
      if (v) {
        p.onOpen(v);
      }
    },
    autoScroll: () => [rootRef.current],
  });
  const step = (n: number) => p.onNav(p.mode === "month" ? addMonths(p.anchor, n) : addDays(p.anchor, 7 * n));
  const title =
    p.mode === "month"
      ? new Date(`${p.anchor.slice(0, 7)}-01T00:00:00Z`).toLocaleDateString("en-GB", { month: "long", year: "numeric", timeZone: "UTC" })
      : `${shortDay(p.weeks[0][0], p.weeks[0][6].slice(0, 4))} – ${shortDay(p.weeks[0][6])} ${p.weeks[0][6].slice(0, 4)}`;
  const hotTarget = drag.state?.hit?.target;
  return (
    <div className={`cp-cal cp-cal-${p.mode}`}>
      <div className="cp-cal-nav">
        <button type="button" className="ui-icon-btn" aria-label={p.mode === "month" ? "Previous month" : "Previous week"} onClick={() => step(-1)}>
          <Icon name="chevron-left" size={16} />
        </button>
        <button type="button" className="ui-btn ui-btn-small" onClick={() => p.onNav(p.today)}>
          Today
        </button>
        <button type="button" className="ui-icon-btn" aria-label={p.mode === "month" ? "Next month" : "Next week"} onClick={() => step(1)}>
          <Icon name="chevron-right" size={16} />
        </button>
        <h2 className="cp-cal-title">{title}</h2>
      </div>
      <div className="cp-cal-grid" ref={rootRef} role="grid" aria-label="Posts by day">
        <div className="cp-cal-row cp-cal-head" role="row">
          {["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map((w) => (
            <div key={w} role="columnheader" className="cp-cal-wd">
              {w}
            </div>
          ))}
        </div>
        {p.weeks.map((week) => (
          <div key={week[0]} className="cp-cal-row" role="row">
            {week.map((day) => {
              const out = p.mode === "month" && day.slice(0, 7) !== p.anchor.slice(0, 7);
              const slots = slotsOn(day, p.slots);
              const list = byDay.get(day) ?? [];
              return (
                <div
                  key={day}
                  role="gridcell"
                  aria-label={dayLabel(day, p.today)}
                  data-drop-id={dropId(day)}
                  className={`cp-cal-day${day === p.today ? " cp-cal-today" : ""}${out ? " cp-cal-out" : ""}${hotTarget === dropId(day) ? " cp-cal-hot" : ""}${day < p.today ? " cp-cal-past" : ""}`}
                >
                  <div className="cp-cal-date ui-tnum">{Number(day.slice(8))}</div>
                  {p.mode === "week" &&
                    slots.map((s) => (
                      <div
                        key={s.time}
                        data-drop-id={dropId(day, s.time)}
                        className={`cp-cal-slot${hotTarget === dropId(day, s.time) ? " cp-cal-hot" : ""}`}
                        title={`Posting time of ${s.accounts.map((a) => p.accounts.get(a)?.name ?? a).join(", ")}`}
                      >
                        <span className="ui-tnum">{s.time}</span>
                      </div>
                    ))}
                  {p.mode === "month" && slots.length > 0 && <div className="cp-cal-slotmarks" aria-hidden="true" title={`${slots.length} posting times`} />}
                  {list.map((v) => {
                    const canMove = p.canWrite && movable(v);
                    return (
                      <div
                        key={v.id}
                        data-drag-id={v.id}
                        className={`cp-cal-card cp-cal-card-${v.status}${drag.state?.item === v.id ? " ui-dragging-src" : ""}`}
                        role="button"
                        tabIndex={0}
                        aria-label={`${DEST_SHORT[v.destination]} at ${localTime(v.scheduled_at || v.result?.published_at)}: ${firstLine(v, 60)}, ${STATUS_LABEL[v.status]}`}
                        {...(canMove ? drag.handleProps(v.id) : { onClick: () => p.onOpen(v) })}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") {
                            p.onOpen(v);
                          }
                        }}
                      >
                        <Icon name={DEST_ICON[v.destination]} size={12} />
                        <span className="ui-tnum">{localTime(v.scheduled_at || v.result?.published_at)}</span>
                        <span className="ui-ellipsis">{firstLine(v, 40)}</span>
                      </div>
                    );
                  })}
                </div>
              );
            })}
          </div>
        ))}
      </div>
      {drag.state && (
        <div className="ui-drag-ghost cp-cal-ghost" style={{ left: drag.state.point.x - drag.state.offset.x, top: drag.state.point.y - drag.state.offset.y, width: drag.state.size.w }}>
          {firstLine(byId.get(drag.state.item) ?? { parts: [] }, 40)}
        </div>
      )}
    </div>
  );
}
