// Actions: the landing tab — one prioritised to-do list for today, grouped by
// kind (the server's order and rows), each group collapsible and counted,
// each row one click to do (and log, with an eight-second undo) or to open.
// Groups with nothing to do share one line below the others, so the work
// starts on the first screen. Below the groups, today's research batch.

import { useState, type KeyboardEvent } from "react";

import { salesApi } from "../api";
import { ALL, CategoryBar, useCategory } from "../category";
import { AsyncButton, Empty, ExternalLink } from "../components";
import { Link, useSales } from "../context";
import { absoluteDate } from "../format";
import { PushForm } from "../forms";
import { HelpTip } from "../HelpTip";
import { eventDates } from "../events";
import { categoryLabel, kindLabel, segmentLabel } from "../kinds";
import { eventHref } from "../routes";
import { EventPresence, UrgencyMark } from "../SignalParts";
import { UNDO_MS } from "../QuickLog";
import type { ActionGroup, ActionItem, ActionKind, Company } from "../types";
import { BatchCompany } from "./Today";
import { DraftRow } from "../DraftRow";

/** What the do-button of a group says it records. */
const DO_LABEL: Partial<Record<ActionKind, string>> = {
  linkedin_task: "Done",
  write: "Offer sent",
  connect: "Request sent",
  invite_guest: "Invited to the podcast",
  share: "Shared with them",
  ping: "Pinged",
  engage: "Commented",
  start: "Commented",
  news: "Commented on their post",
};

/** Where the row's link goes, in words. */
function urlLabel(kind: ActionKind, item: ActionItem): string {
  if (kind === "share") {
    return "The piece";
  }
  if (kind === "act_now") {
    return "The source";
  }
  if (kind === "cfp") {
    return "The call for papers";
  }
  if (kind === "news") {
    return item.signal ? "The news" : "Their posts";
  }
  return item.person_id ? "Their activity on LinkedIn" : "Their page on LinkedIn";
}

/** filterActions: the groups with only the rows of a category ("all": every one) and an owner. Pure. */
export function filterActions(groups: readonly ActionGroup[], cat: string, owner: string): ActionGroup[] {
  return groups.map((g) => ({
    ...g,
    items: g.items.filter((i) => (cat === ALL || !i.category || i.category === cat) && (!owner || i.owner === owner)),
  }));
}

/** splitIdle: the groups with work (or with rows done in this visit) in the server's order,
 *  and the groups with nothing to do, which share one line below them. Pure. */
export function splitIdle(groups: readonly ActionGroup[], doneKinds: ReadonlySet<string>): { busy: ActionGroup[]; idle: ActionGroup[] } {
  const busy: ActionGroup[] = [];
  const idle: ActionGroup[] = [];
  for (const g of groups) {
    (g.items.length > 0 || doneKinds.has(g.kind) ? busy : idle).push(g);
  }
  return { busy, idle };
}

function rowKey(kind: string, item: ActionItem): string {
  return `${kind}:${item.person_id ?? ""}:${item.company_id ?? ""}:${item.content_id ?? ""}:${item.signal?.id ?? ""}:${item.event_id ?? ""}`;
}

interface Done {
  key: string;
  name: string;
  what: string;
  touchId?: string;
}

/** Who: the row's name — a person or a company opens its panel, an event its entry, a tender's buyer is text. */
function Who({ item, name, where }: { item: ActionItem; name: string; where: string }) {
  const { people, companies, openPanel } = useSales();
  const person = item.person_id ? people.get(item.person_id) : undefined;
  const company = item.company_id ? companies.get(item.company_id) : undefined;
  return (
    <div className="sales-act-who">
      {person || company ? (
        <button type="button" className="sales-linklike sales-strong" onClick={() => openPanel(person ? "person" : "company", (person?.id ?? company?.id) as string)}>
          {name}
        </button>
      ) : item.event_id ? (
        <Link href={eventHref(item.event_id)} className="sales-strong">
          {name}
        </Link>
      ) : (
        <span className="sales-strong">{name}</span>
      )}
      <span className="sales-muted">{where}</span>
    </div>
  );
}

function Row({ group, item, onDone, onPush }: { group: ActionGroup; item: ActionItem; onDone: (d: Done) => void; onPush: (c: Company) => void }) {
  const { state, people, companies, canWrite, run, toast } = useSales();
  const person = item.person_id ? people.get(item.person_id) : undefined;
  const company = item.company_id ? companies.get(item.company_id) : undefined;
  const signal = item.signal ? state.signals.find((s) => s.id === item.signal?.id) : undefined;
  const event = item.event_id ? state.events.find((e) => e.id === item.event_id) : undefined;
  const name = person?.name ?? company?.name ?? event?.name ?? signal?.buyer ?? "—";
  const employer = person ? (company?.name ?? person.employer ?? segmentLabel(item.category || "other")) : "";
  const where = person
    ? group.kind === "start" && person.title
      ? `${person.title} · ${employer}`
      : employer
    : event
      ? eventDates(event)
      : signal && !company
        ? categoryLabel(signal.category)
        : segmentLabel(item.category || "other");
  const label = item.touch ? (group.kind === "linkedin_task" ? `Done: ${kindLabel(item.touch)}` : `Log: ${DO_LABEL[group.kind] ?? kindLabel(item.touch)}`) : "";
  if (group.kind === "approve" && item.draft_id) {
    return <DraftRow item={item} name={name} where={where} onDone={(what) => onDone({ key: rowKey(group.kind, item), name, what })} />;
  }

  const doIt = async () => {
    if (!item.touch) {
      return;
    }
    const res = await run(() =>
      group.kind === "linkedin_task" && item.sequence
        ? salesApi.sequence(item.sequence, "task-done").then((t) => t as { id?: string })
        : salesApi.logTouch({ kind: item.touch!, person_id: item.person_id, company_id: item.person_id ? undefined : item.company_id, content_id: item.content_id }),
    );
    if (res.ok) {
      onDone({ key: rowKey(group.kind, item), name, what: kindLabel(item.touch), touchId: res.value?.id });
      toast({ text: `Logged: ${kindLabel(item.touch)} · ${name}`, ms: UNDO_MS });
    }
  };
  const onKey = (e: KeyboardEvent<HTMLLIElement>) => {
    if (e.key === "l" && !e.metaKey && !e.ctrlKey && !e.altKey && canWrite && item.touch && e.target === e.currentTarget) {
      e.preventDefault();
      void doIt();
    }
  };
  return (
    <li className="sales-act-row" tabIndex={0} onKeyDown={onKey} aria-label={`${name}: ${item.reasons.join("; ")}`} data-fb={`actions.row.${group.kind}`}>
      <Who item={item} name={name} where={where} />
      <ul className="sales-act-reasons">
        {signal && group.kind === "act_now" && (
          <li className="sales-act-urgent">
            <UrgencyMark signal={signal} /> {signal.event_id ? <EventPresence signal={signal} /> : categoryLabel(signal.category)}
          </li>
        )}
        {item.reasons.map((r, i) => (
          <li key={i}>{r}</li>
        ))}
        {group.kind === "update" && item.research && <li className="sales-muted">Research: the agent's, through MCP</li>}
      </ul>
      <div className="sales-act-buttons">
        {item.url && (
          <ExternalLink href={item.url} className="btn sales-btn-sm" title="Opens in a new tab">
            {urlLabel(group.kind, item)}
          </ExternalLink>
        )}
        {canWrite && item.touch && (
          <AsyncButton className="btn btn-primary sales-btn-sm" onClick={doIt} title="Press l on the focused row">
            {label}
          </AsyncButton>
        )}
        {canWrite && group.kind === "push" && company && (
          <button type="button" className="btn btn-primary sales-btn-sm" onClick={() => onPush(company)}>
            Hand over…
          </button>
        )}
        {canWrite && group.kind === "update" && item.people && company && (
          <AsyncButton
            className="btn btn-primary sales-btn-sm"
            onClick={async () => {
              const r = await run(() => salesApi.pass(company.id, { people: true }));
              if (r.ok) {
                onDone({ key: rowKey(group.kind, item), name, what: "People checked" });
              }
            }}
          >
            People checked
          </AsyncButton>
        )}
      </div>
    </li>
  );
}

/** The rows a group shows before "Show all": a short list is read, a long one skimmed. */
export const GROUP_ROWS = 6;

function Group({
  group,
  done,
  open,
  onToggle,
  onDone,
  onUndo,
  onPush,
}: {
  group: ActionGroup;
  done: Done[];
  open: boolean;
  onToggle: () => void;
  onDone: (d: Done) => void;
  onUndo: (d: Done) => void;
  onPush: (c: Company) => void;
}) {
  const doneKeys = new Set(done.map((d) => d.key));
  const rows = group.items.filter((i) => !doneKeys.has(rowKey(group.kind, i)));
  const [all, setAll] = useState(false);
  const shown = all ? rows : rows.slice(0, GROUP_ROWS);
  const empty = rows.length === 0 && done.length === 0;
  const id = `sales-act-${group.kind}`;
  return (
    <section className={`sales-act-group${empty ? " sales-act-empty" : ""}`} aria-labelledby={`${id}-h`} data-fb={`actions.group.${group.kind}`}>
      <div className="sales-act-headrow">
        <h2 id={`${id}-h`} className="sales-act-head">
          <button type="button" aria-expanded={open && !empty} aria-controls={id} onClick={onToggle} disabled={empty}>
            <span className="sales-act-caret" aria-hidden="true">
              {open && !empty ? "▾" : "▸"}
            </span>
            {group.title} <span className="sales-count">{rows.length}</span>
            {empty && <span className="sales-muted sales-act-none"> · nothing to do</span>}
          </button>
        </h2>
        <HelpTip id={`actions.group.${group.kind}`} />
      </div>
      {open && !empty && (
        <ul id={id} className="sales-act-rows">
          {shown.map((item) => (
            <Row key={rowKey(group.kind, item)} group={group} item={item} onDone={onDone} onPush={onPush} />
          ))}
          {rows.length > shown.length && (
            <li className="sales-act-more">
              <button type="button" className="btn sales-btn-sm" onClick={() => setAll(true)} data-fb={`actions.more.${group.kind}`}>
                Show all {rows.length}
              </button>
            </li>
          )}
          {done.map((d) => (
            <li key={d.key} className="sales-act-done">
              <span>
                ✓ {d.what} · {d.name}
              </span>
              {d.touchId && (
                <button type="button" className="btn sales-btn-sm" onClick={() => onUndo(d)}>
                  Undo
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

export function ActionsScreen() {
  const { state, route, setQuery, companies, run, toast } = useSales();
  const [cat, setCat] = useCategory(true);
  const owner = route.query.owner ?? "";
  const [closed, setClosed] = useState<Set<string>>(() => new Set((route.query.closed ?? "").split(",").filter(Boolean)));
  const [done, setDone] = useState<Record<string, Done[]>>({});
  const [pushing, setPushing] = useState<Company | null>(null);
  const groups = filterActions(state.actions, cat, owner);
  const owners = [...new Set(state.actions.flatMap((g) => g.items.map((i) => i.owner)).filter((o): o is string => !!o))].sort();
  const counts: Record<string, number> = { [ALL]: 0 };
  for (const g of filterActions(state.actions, ALL, owner)) {
    for (const i of g.items) {
      counts[i.category] = (counts[i.category] ?? 0) + 1;
      counts[ALL]++;
    }
  }
  const toggle = (kind: string) => {
    const next = new Set(closed);
    if (next.has(kind)) {
      next.delete(kind);
    } else {
      next.add(kind);
    }
    setClosed(next);
    setQuery({ closed: [...next].join(",") });
  };
  const total = groups.reduce((n, g) => n + g.items.length, 0);
  const { busy, idle } = splitIdle(groups, new Set(Object.keys(done).filter((k) => (done[k] ?? []).length > 0)));
  const batch = state.today.batch.map((id) => companies.get(id)).filter((c): c is Company => !!c);
  const batchShown = cat === ALL ? batch : batch.filter((c) => c.segment === cat);
  const batchOpen = route.query.batch === "open";

  return (
    <div className="sales-page sales-actions-page">
      <CategoryBar value={cat} onChange={setCat} allowAll counts={counts} />
      <div className="sales-filters" data-fb="actions.filters">
        <HelpTip id="nav.actions" className="help-screen" />
        <select aria-label="Owner" value={owner} onChange={(e) => setQuery({ owner: e.target.value })}>
          <option value="">Everyone's</option>
          {owners.map((o) => (
            <option key={o} value={o}>
              {o}
            </option>
          ))}
        </select>
        <HelpTip id="actions.filter.owner" />
        <span className="sales-filters-end sales-muted">
          {total} to do today · {absoluteDate(state.today.date)}
          <HelpTip id="actions.rows" />
        </span>
      </div>
      {busy.map((g) => (
        <Group
          key={g.kind}
          group={g}
          done={done[g.kind] ?? []}
          open={!closed.has(g.kind)}
          onToggle={() => toggle(g.kind)}
          onDone={(d) => setDone((m) => ({ ...m, [g.kind]: [...(m[g.kind] ?? []), d] }))}
          onUndo={(d) => {
            void run(() => salesApi.deleteTouch(d.touchId as string)).then((r) => {
              if (r.ok) {
                setDone((m) => ({ ...m, [g.kind]: (m[g.kind] ?? []).filter((x) => x.key !== d.key) }));
                toast({ text: "Touch removed" });
              }
            });
          }}
          onPush={setPushing}
        />
      ))}
      {idle.length > 0 && (
        <p className="sales-act-idle" data-fb="actions.idle">
          <span className="sales-muted">Nothing to do today:</span>
          {idle.map((g) => (
            <span key={g.kind} className="sales-act-idle-item" data-fb={`actions.group.${g.kind}`}>
              {g.title}
              <HelpTip id={`actions.group.${g.kind}`} />
            </span>
          ))}
        </p>
      )}
      <section className="sales-section sales-act-batch" aria-label="Today's batch" data-fb="actions.batch">
        <div className="sales-act-headrow">
          <h2 className="sales-act-head">
            <button type="button" aria-expanded={batchOpen} onClick={() => setQuery({ batch: batchOpen ? "" : "open" })}>
              <span className="sales-act-caret" aria-hidden="true">
                {batchOpen ? "▾" : "▸"}
              </span>
              Today's batch <span className="sales-count">{batchShown.length}</span>
              <span className="sales-muted sales-act-none">
                {" "}
                · every company due for its weekly pass, with its people
                {state.today.due_total > batch.length && ` · ${state.today.due_total} due in all`}
              </span>
            </button>
          </h2>
          <HelpTip id="actions.batch" />
        </div>
        {batchOpen &&
          (batchShown.length === 0 ? (
            <Empty>No companies of this category are due today.</Empty>
          ) : (
            batchShown.map((c) => (
              <BatchCompany key={c.id} company={c} people={state.people.filter((p) => p.company_id === c.id && !p.alumni)} />
            ))
          ))}
      </section>
      {pushing && <PushForm company={pushing} onClose={() => setPushing(null)} />}
    </div>
  );
}
