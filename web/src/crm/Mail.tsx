// Mail (crm-ux.md, mail): the user's connected mailboxes, the threads they
// can see with the records each is linked to, a reading pane with the
// sanitized bodies in a sandboxed frame and the attachments, reply and
// compose with ten seconds to undo, and linking a thread to another deal.

import { useCreateCommand } from "./commands";
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";

import { useSales } from "../context";
import { companyHref, crmHref, personHref, routeHref, type Route } from "../routes";
import { Chip, EmptyState, ErrorState, Icon, IconButton, Kbd, Modal, Popover, SandboxFrame, Segmented, Select, Skeleton, StatusDot, useShortcut, useToast } from "../ui";
import { formsApi, type DealOption } from "./formsApi";
import { mailApi, type MailboxView, type ThreadBrief, type ThreadDetail, type ThreadMessage, type ThreadQuery } from "./mailApi";
import { addressOf, bodyDoc, fileSize, firstReadText, hasQuote, hasRemoteImages, nameOf, openByDefault, replyRecipients, replySubject, splitAddresses, syncedText, textToHTML, UNDO_SEND_MS, validAddress } from "./maillogic";
import { clearDraft, loadDraft, NEW_DRAFT_KEY, saveDraft, settleOutcome, threadDraftKey } from "./mailDrafts";
import { errorText, useLoad } from "./useLoad";
import { filled, unfilled, useTemplates, varsFor, type TemplateVars } from "./templates";
import { userName } from "../users";

import "./forms.css";
import "./mail.css";
import { dayOf, formatDay, formatTime, todayHere, withZone } from "../ui/format";

// MAILBOX_MESSAGE is the type of the message the sign-in callback page
// posts to its opener (internal/api/v3.go, callbackPage).
const MAILBOX_MESSAGE = "aemarket-mailbox";

const PAGE = 50;

function mailHref(id?: string, query: Record<string, string> = {}): string {
  return routeHref({ view: "crm", crm: "mail", id, query });
}

function shortDate(iso: string): string {
  const today = todayHere();
  return dayOf(iso) === today ? formatTime(iso) : formatDay(dayOf(iso), today);
}

function longDate(iso: string): string {
  return withZone(`${formatDay(dayOf(iso), undefined, { year: true, weekday: true })}, ${formatTime(iso)}`);
}

type LinkFilter = "" | "linked" | "unlinked";

export default function Mail({ route }: { route: Route }) {
  const { navigate, setQuery, canWrite } = useSales();
  const toast = useToast();
  const boxes = useLoad(() => mailApi.mailboxes(), []);
  // The Google sign-in runs in a popup; its callback page posts the result
  // back here, and the mailbox list reloads.
  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      if (e.origin !== window.location.origin || (e.data as { type?: string })?.type !== MAILBOX_MESSAGE) {
        return;
      }
      const d = e.data as { ok: boolean; email?: string; detail?: string };
      toast.toast(d.ok ? { text: `Connected ${d.email}.` } : { tone: "error", text: `The mailbox was not connected: ${d.detail || "Google did not allow access"}.` });
      setConnecting(false);
      void boxes.reload();
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  // A first read goes on in the background: show how far it is.
  const firstRead = (boxes.data ?? []).some((m) => m.mine && m.sync.backfill);
  useEffect(() => {
    if (!firstRead) {
      return;
    }
    const t = window.setInterval(() => void boxes.reload(), 15_000);
    return () => window.clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [firstRead]);
  const q = route.query;
  const filter: ThreadQuery = {
    q: q.q || undefined,
    link: (q.link as LinkFilter) || "",
    deal_id: q.deal || undefined,
    mailbox_id: q.box || undefined,
    mine: q.mine === "1" || undefined,
  };
  const fkey = JSON.stringify(filter);
  const [threads, setThreads] = useState<ThreadBrief[]>([]);
  const [total, setTotal] = useState<number | null>(null);
  const [listErr, setListErr] = useState("");
  const [loading, setLoading] = useState(false);
  const [search, setSearch] = useState(q.q ?? "");
  const [composing, setComposing] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [connecting, setConnecting] = useState(false);
  const listRef = useRef<HTMLUListElement>(null);

  const load = useCallback(
    async (offset: number) => {
      setLoading(true);
      try {
        const p = await mailApi.threads({ ...JSON.parse(fkey), offset, limit: PAGE });
        setThreads((xs) => (offset === 0 ? p.threads : [...xs, ...p.threads]));
        setTotal(p.total);
        setListErr("");
      } catch (e) {
        setListErr(errorText(e));
      } finally {
        setLoading(false);
      }
    },
    [fkey],
  );
  useEffect(() => {
    void load(0);
  }, [load]);
  useEffect(() => {
    const t = window.setTimeout(() => search !== (q.q ?? "") && setQuery({ q: search || undefined }), 250);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [search]);

  const open = route.id;
  const idx = threads.findIndex((t) => t.id === open);
  const go = (id?: string) => id && navigate(mailHref(id, q as Record<string, string>));
  useShortcut("j", () => go(threads[Math.min(idx + 1, threads.length - 1)]?.id), { label: "Next thread", group: "Mail" });
  useShortcut("k", () => go(threads[Math.max(idx - 1, 0)]?.id), { label: "Previous thread", group: "Mail" });
  useCreateCommand("mail", "New email", () => setComposing(true), canWrite, "email");
  useShortcut("escape", () => open && navigate(mailHref(undefined, q as Record<string, string>)), { label: "Close the thread", group: "Mail", enabled: !!open, id: "mail:close" });

  useEffect(() => {
    listRef.current?.querySelector<HTMLElement>(`[data-thread="${open}"]`)?.scrollIntoView({ block: "nearest" });
  }, [open]);

  const sync = async () => {
    setSyncing(true);
    try {
      boxes.set(() => []);
      const b = await mailApi.syncMail();
      boxes.set(() => b);
      await load(0);
      const failed = b.filter((m) => m.sync.error);
      toast.toast(failed.length ? { tone: "error", text: `${failed.map((m) => m.email).join(", ")} did not sync: ${failed[0].sync.error}` } : { tone: "success", text: syncedText(b) });
    } catch (e) {
      toast.toast({ tone: "error", text: `Mail did not sync: ${errorText(e)}` });
      void boxes.reload();
    } finally {
      setSyncing(false);
    }
  };

  const reconsent = async (m: MailboxView) => {
    try {
      const win = window.open("", MAILBOX_MESSAGE, "width=520,height=680");
      const { url } = await mailApi.reconsent(m.id);
      openSignIn(win, url);
    } catch (e) {
      toast.toast({ tone: "error", text: `${m.email} could not be reconnected: ${errorText(e)}` });
    }
  };

  const shareByDefault = async (m: MailboxView, share: boolean) => {
    boxes.set((xs) => (xs ?? []).map((x) => (x.id === m.id ? { ...x, share_threads: share } : x)));
    try {
      await mailApi.shareByDefault(m.id, share);
      toast.toast({ text: share ? `New threads of ${m.email} are shared with the team.` : `New threads of ${m.email} stay private to you.` });
    } catch (e) {
      boxes.set((xs) => (xs ?? []).map((x) => (x.id === m.id ? { ...x, share_threads: !share } : x)));
      toast.toast({ tone: "error", text: `${m.email} was not changed: ${errorText(e)}` });
    }
  };

  const mine = (boxes.data ?? []).filter((m) => m.mine);
  const own = (boxes.data ?? []).map((m) => m.email);
  const linkItems = [
    { id: "", label: "All" },
    { id: "unlinked", label: "Not linked" },
    { id: "linked", label: "Linked" },
  ] as const;

  return (
    <div className="ml" data-fb="crm.mail">
      <aside className="ml-side" aria-label="Mailboxes and filters">
        <div className="ml-side-head">
          <h1 className="fm-h1">Mail</h1>
          <span className="ui-toolbar-gap" />
          {canWrite && (
            <button type="button" className="ui-btn ui-btn-primary ui-btn-small" onClick={() => setComposing(true)} title="Write an email (C)">
              <Icon name="edit" size={14} /> Write
            </button>
          )}
        </div>
        <h2 className="ui-micro ml-side-h">Your mailboxes</h2>
        {boxes.error && <p className="ui-danger-text">The mailboxes could not be loaded: {boxes.error.detail}</p>}
        {boxes.data && mine.length === 0 && <p className="fm-muted ml-side-p">No mailbox of yours is connected. Connect one to see its mail here and write from it.</p>}
        <ul className="ml-boxes">
          {mine.map((m) => (
            <li key={m.id} className={q.box === m.id ? "ml-box-on" : undefined}>
              <button type="button" className="ml-box" onClick={() => setQuery({ box: q.box === m.id ? undefined : m.id })} aria-pressed={q.box === m.id}>
                <StatusDot status={m.needs_reconsent || m.sync.error ? "failed" : m.can_read ? "ok" : "pending"} label={m.email} />
              </button>
              <label className="fm-check ml-box-share">
                <input type="checkbox" checked={m.share_threads} disabled={!canWrite} onChange={(e) => void shareByDefault(m, e.target.checked)} />
                <span>Share new threads with the team</span>
              </label>
              {m.needs_reconsent ? (
                <button type="button" className="ui-link-btn ml-box-fix" onClick={() => void reconsent(m)}>
                  Reconnect: Google asks for access again
                </button>
              ) : m.sync.error ? (
                <span className="ml-box-note ui-danger-text">{m.sync.error}</span>
              ) : (
                m.sync.synced_at && !m.sync.backfill && <span className="ml-box-note fm-muted">synced {shortDate(m.sync.synced_at)}</span>
              )}
              {m.sync.backfill && <span className="ml-box-note fm-muted">{firstReadText(m.sync.backfill)}</span>}
            </li>
          ))}
        </ul>
        <div className="ml-side-actions">
          {canWrite && (
            <button type="button" className="ui-btn ui-btn-small" onClick={() => setConnecting(true)}>
              <Icon name="plus" size={14} /> Connect a mailbox
            </button>
          )}
          {mine.length > 0 && (
            <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" disabled={syncing} onClick={() => void sync()}>
              {syncing ? "Syncing…" : "Sync now"}
            </button>
          )}
        </div>
        <h2 className="ui-micro ml-side-h">Show</h2>
        <Segmented label="Linked to a deal" value={filter.link ?? ""} onChange={(v) => setQuery({ link: v || undefined, deal: undefined })} items={linkItems.map((x) => ({ ...x }))} />
        <label className="fm-check">
          <input type="checkbox" checked={!!filter.mine} onChange={(e) => setQuery({ mine: e.target.checked ? "1" : undefined })} />
          <span>Only my mailboxes</span>
        </label>
        <DealFilter dealId={filter.deal_id} onChange={(id) => setQuery({ deal: id || undefined, link: undefined })} />
      </aside>

      <section className="ml-list" aria-label="Threads">
        <div className="ml-list-head">
          <label className="ui-search-inline ml-search">
            <Icon name="search" size={14} />
            <input className="ui-input-bare" placeholder="Find in subjects, people and companies" value={search} onChange={(e) => setSearch(e.target.value)} aria-label="Find threads" />
          </label>
          {total !== null && <span className="fm-muted ui-tnum">{total}</span>}
        </div>
        {listErr && <ErrorState text={`The threads could not be loaded: ${listErr}`} onRetry={() => void load(0)} />}
        {total === null && !listErr && <Skeleton shape="row" columns={2} />}
        {total === 0 && (
          <EmptyState
            icon="mail"
            text={filter.q ? `No thread matches "${filter.q}".` : filter.link === "unlinked" ? "Every thread is linked to a deal." : mine.length === 0 && !filter.link ? "There is no mail yet. Connect a mailbox to bring its threads in." : "No thread matches these filters."}
            secondary={filter.q || filter.link || filter.deal_id || filter.mine || filter.mailbox_id ? { label: "Clear the filters", run: () => { setSearch(""); navigate(mailHref()); } } : undefined}
          />
        )}
        <ul className="ml-threads" ref={listRef}>
          {threads.map((t) => (
            <li key={t.id} data-thread={t.id}>
              <a
                href={mailHref(t.id, q as Record<string, string>)}
                className={`ml-thread${t.id === open ? " ml-thread-on" : ""}`}
                aria-current={t.id === open ? "true" : undefined}
                onClick={(e) => {
                  if (!e.metaKey && !e.ctrlKey) {
                    e.preventDefault();
                    go(t.id);
                  }
                }}
              >
                <span className="ml-t-top">
                  <span className="ml-t-who">{t.sent ? `To ${t.participants.filter((p) => !own.includes(addressOf(p))).map(nameOf).slice(0, 2).join(", ") || "yourself"}` : nameOf(t.from ?? t.participants[0] ?? "")}</span>
                  {t.messages > 1 && <span className="ml-t-n ui-tnum">{t.messages}</span>}
                  {t.attachments > 0 && <Icon name="attach" size={12} />}
                  {!t.shared && <Icon name="lock" size={12} label={t.owner ? `Private to ${t.owner}` : "Private"} />}
                  <span className="ml-t-at ui-tnum">{shortDate(t.at)}</span>
                </span>
                <span className="ml-t-subject">{t.subject || "(no subject)"}</span>
                <span className="ml-t-excerpt">{t.excerpt}</span>
                <span className="ml-t-links">
                  {t.deal ? (
                    <Chip hue="blue" icon="deal">
                      {t.deal}
                    </Chip>
                  ) : t.company ? (
                    <Chip hue="gray" icon="company">
                      {t.company}
                    </Chip>
                  ) : (
                    <span className="ml-t-unlinked">Not linked</span>
                  )}
                </span>
              </a>
            </li>
          ))}
        </ul>
        {total !== null && threads.length < total && (
          <button type="button" className="ui-btn ml-more" disabled={loading} onClick={() => void load(threads.length)}>
            {loading ? "Loading…" : `Show ${Math.min(PAGE, total - threads.length)} more of ${total - threads.length}`}
          </button>
        )}
      </section>

      <section className={`ml-read${open ? " ml-read-open" : ""}`} aria-label="Thread">
        {open ? (
          <ThreadPane
            key={open}
            id={open}
            own={own}
            boxes={mine}
            onClose={() => navigate(mailHref(undefined, q as Record<string, string>))}
            onLinked={(t) => setThreads((xs) => xs.map((x) => (x.id === t.id ? { ...x, deal_id: t.deal_id, deal: t.deal, shared: t.shared ?? x.shared } : x)))}
            onSent={() => void load(0)}
          />
        ) : (
          <EmptyState icon="mail" text={total ? "Choose a thread to read it. J and K move between threads." : "Threads open here."} />
        )}
      </section>

      {composing && <ComposeDialog boxes={mine} onClose={() => setComposing(false)} onSent={() => void load(0)} />}
      {connecting && <ConnectDialog onClose={() => setConnecting(false)} />}
    </div>
  );
}

// ---- sharing ----

/** ShareSwitch: a thread is private to its owner unless shared; its owner
 *  and admins switch that, everyone else sees which it is. */
function ShareSwitch({ thread, onChange }: { thread: ThreadDetail; onChange: (shared: boolean) => void }) {
  const { state } = useSales();
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const mayChange = !!state.can_admin || (!!thread.owner && thread.owner === state.me);
  const shared = !!thread.shared;
  if (!mayChange) {
    return shared ? null : (
      <span className="fm-muted ml-share">
        <Icon name="lock" size={12} /> Private to {thread.owner || "its owner"}
      </span>
    );
  }
  const flip = async () => {
    setBusy(true);
    try {
      const t = await mailApi.shareThread(thread.id, !shared);
      onChange(!!t.shared);
      toast.toast({ text: t.shared ? "The team can read this thread now." : `Only ${thread.owner || "its owner"} and admins can read this thread now.` });
    } catch (e) {
      toast.toast({ tone: "error", text: `The thread was not changed: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  return (
    <label className="fm-check ml-share" title="Shared threads are read by the whole team; a private one only by its owner and admins">
      <input type="checkbox" checked={shared} disabled={busy} onChange={() => void flip()} />
      <span>Shared with the team</span>
    </label>
  );
}

// ---- deal picker ----

function useDealSearch(text: string) {
  const [res, setRes] = useState<DealOption[]>([]);
  useEffect(() => {
    let live = true;
    const t = window.setTimeout(async () => {
      try {
        const xs = await formsApi.deals({ q: text.trim() || undefined, limit: 20, status: text.trim() ? "" : "open" });
        if (live) {
          setRes(xs);
        }
      } catch {
        if (live) {
          setRes([]);
        }
      }
    }, 200);
    return () => {
      live = false;
      window.clearTimeout(t);
    };
  }, [text]);
  return res;
}

function DealPicker({ open, onClose, anchor, onPick, footer }: { open: boolean; onClose: () => void; anchor: RefObject<HTMLElement | null>; onPick: (d: DealOption) => void; footer?: ReactNode }) {
  const [text, setText] = useState("");
  const [cur, setCur] = useState(0);
  const res = useDealSearch(text);
  return (
    <Popover open={open} onClose={onClose} anchor={anchor} label="Find a deal" width={340} align="end">
      <div className="ml-picker">
        <input
          className="ui-input"
          autoFocus
          placeholder="Find a deal by title or company"
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            setCur(0);
          }}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setCur((c) => Math.min(c + 1, res.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setCur((c) => Math.max(c - 1, 0));
            } else if (e.key === "Enter" && res[cur]) {
              e.preventDefault();
              onPick(res[cur]);
            }
          }}
          aria-label="Find a deal"
        />
        <ul className="ml-picker-list" role="listbox" aria-label="Deals">
          {res.map((d, i) => (
            <li
              key={d.id}
              role="option"
              aria-selected={i === cur}
              className={i === cur ? "fb-slash-on" : undefined}
              onMouseEnter={() => setCur(i)}
              onMouseDown={(e) => {
                e.preventDefault();
                onPick(d);
              }}
            >
              <span className="ml-picker-title">{d.title}</span>
              <span className="fm-muted">
                {d.pipeline_name}
                {d.stage_name ? ` › ${d.stage_name}` : ""}
                {d.status !== "open" ? ` · ${d.status}` : ""}
              </span>
            </li>
          ))}
          {res.length === 0 && <li className="fm-muted ml-picker-none">{text ? "No deal matches." : "Type to find a deal."}</li>}
        </ul>
        {footer}
      </div>
    </Popover>
  );
}

function DealFilter({ dealId, onChange }: { dealId?: string; onChange: (id: string) => void }) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const anchor = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (dealId && !name) {
      formsApi.deal(dealId)
        .then((d) => setName(d.title))
        .catch(() => setName(dealId));
    }
    if (!dealId) {
      setName("");
    }
  }, [dealId, name]);
  return (
    <div className="ml-dealfilter">
      <h2 className="ui-micro ml-side-h">By deal</h2>
      {dealId ? (
        <Chip hue="blue" icon="deal" onRemove={() => onChange("")} removeLabel="Show every deal">
          {name || "…"}
        </Chip>
      ) : (
        <button ref={anchor} type="button" className="ui-btn ui-btn-small" onClick={() => setOpen(true)}>
          <Icon name="deal" size={14} /> Choose a deal
        </button>
      )}
      <DealPicker
        open={open}
        onClose={() => setOpen(false)}
        anchor={anchor}
        onPick={(d) => {
          setOpen(false);
          setName(d.title);
          onChange(d.id);
        }}
      />
    </div>
  );
}

function LinkPicker({ thread, onLinked }: { thread: ThreadDetail & { deal?: string }; onLinked: (t: ThreadDetail, dealTitle: string) => void }) {
  const [open, setOpen] = useState(false);
  const anchor = useRef<HTMLButtonElement>(null);
  const toast = useToast();
  useShortcut("l", () => setOpen(true), { label: "Link to a deal", group: "Mail" });
  const link = async (d: DealOption | null) => {
    setOpen(false);
    const before = thread.deal_id ?? "";
    try {
      const t = await mailApi.linkThread(thread.id, d?.id ?? "");
      onLinked(t, d?.title ?? "");
      toast.change(d ? `Linked to ${d.title}` : "Unlinked from the deal", async () => {
        const back = await mailApi.linkThread(thread.id, before);
        onLinked(back, before ? thread.deal ?? "" : "");
      });
    } catch (e) {
      toast.toast({ tone: "error", text: `The thread was not linked: ${errorText(e)}` });
    }
  };
  return (
    <>
      <button ref={anchor} type="button" className="ui-btn ui-btn-small" onClick={() => setOpen(true)} title="Link to a deal (L)">
        <Icon name="link" size={14} /> {thread.deal_id ? "Link to another deal" : "Link to a deal"}
      </button>
      <DealPicker
        open={open}
        onClose={() => setOpen(false)}
        anchor={anchor}
        onPick={(d) => void link(d)}
        footer={
          thread.deal_id ? (
            <button type="button" className="ui-link-btn" onClick={() => void link(null)}>
              Unlink from the current deal
            </button>
          ) : undefined
        }
      />
    </>
  );
}

// ---- the reading pane ----

function ThreadPane({ id, own, boxes, onClose, onLinked, onSent }: { id: string; own: string[]; boxes: MailboxView[]; onClose: () => void; onLinked: (t: { id: string; deal_id?: string; deal?: string; shared?: boolean }) => void; onSent: () => void }) {
  const { navigate, canWrite } = useSales();
  const th = useLoad(() => mailApi.thread(id), [id]);
  const [dealTitle, setDealTitle] = useState<string>("");
  const [opened, setOpened] = useState<Set<number> | null>(null);
  const [images, setImages] = useState(false);
  const [quotes, setQuotes] = useState<Set<number>>(new Set());
  const [reply, setReplyMode] = useState<null | "reply" | "all" | "forward">(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [draftKey, setDraftKey] = useState(0);
  // mode0 remembers the last mode, so a restored draft opens as it was.
  const mode0 = useRef<"reply" | "all" | "forward" | null>(null);
  const setReply = (m: null | "reply" | "all" | "forward") => {
    if (m) {
      mode0.current = m;
    }
    setReplyMode(m);
  };
  const t = th.data;
  useEffect(() => {
    if (t && opened === null) {
      setOpened(openByDefault(t.messages.length));
    }
  }, [t, opened]);
  useEffect(() => {
    if (t?.deal_id && t.deal) {
      setDealTitle(t.deal);
    } else if (t?.deal_id) {
      formsApi.deal(t.deal_id)
        .then((d) => setDealTitle(d.title))
        .catch(() => setDealTitle(""));
    } else {
      setDealTitle("");
    }
  }, [t?.deal_id]);
  useShortcut("r", () => canWrite && setReply("reply"), { label: "Reply", group: "Mail", enabled: canWrite });
  useShortcut("a", () => canWrite && setReply("all"), { label: "Reply to all", group: "Mail", enabled: canWrite });
  useShortcut("f", () => canWrite && setReply("forward"), { label: "Forward", group: "Mail", enabled: canWrite });

  if (th.error) {
    return th.error.status === 404 ? (
      <ErrorState text="This conversation was not found. The mailbox sync may have removed it." />
    ) : (
      <ErrorState text={`The conversation could not be loaded. ${th.error.detail}`} code={th.error.code} details={th.error.debug || th.error.raw} onRetry={() => void th.reload()} />
    );
  }
  if (!t) {
    return <Skeleton shape="text" count={10} />;
  }
  const files = new Map((t.files ?? []).map((f) => [f.id, f]));
  const unassigned = (t.files ?? []).filter((f) => !t.messages.some((m) => m.file_ids?.includes(f.id)));
  const anyImages = t.messages.some((m) => hasRemoteImages(m.body_html));
  const open = opened ?? new Set<number>();
  const link = (href: string, text: string) => (
    <a
      href={href}
      className="ui-link"
      onClick={(e) => {
        if (!e.metaKey && !e.ctrlKey) {
          e.preventDefault();
          navigate(href);
        }
      }}
    >
      {text}
    </a>
  );
  return (
    <div className="ml-pane">
      <header className="ml-pane-head">
        <IconButton icon="arrow-left" label="Back to the threads" shortcut="escape" onClick={onClose} className="ml-back" />
        <h2 className="ml-subject">{t.subject || "(no subject)"}</h2>
        <div className="ml-pane-links">
          {t.deal_id ? (
            link(crmHref("deals", t.deal_id), dealTitle || "Open the deal")
          ) : (
            <span className="ml-t-unlinked">Not linked to a deal</span>
          )}
          {t.company_id && <> · {link(companyHref(t.company_id), t.company || "Open the company")}</>}
          {(t.person_ids ?? []).slice(0, 3).map((p, i) => (
            <span key={p}>
              {" "}
              · {link(personHref(p), t.people?.[i] || "Open the person")}
            </span>
          ))}
          {(t.person_ids?.length ?? 0) > 3 && <span className="fm-muted"> · {(t.person_ids?.length ?? 0) - 3} more</span>}
          <span className="ui-toolbar-gap" />
          <ShareSwitch
            thread={t}
            onChange={(shared) => {
              th.set(() => ({ ...t, shared }));
              onLinked({ id: t.id, deal_id: t.deal_id, deal: dealTitle || undefined, shared });
            }}
          />
          {canWrite && (
            <LinkPicker
              thread={{ ...t, deal: dealTitle }}
              onLinked={(nt, title) => {
                th.set(() => ({ ...t, deal_id: nt.deal_id, company_id: nt.company_id }));
                setDealTitle(title);
                onLinked({ id: nt.id, deal_id: nt.deal_id, deal: title || undefined });
              }}
            />
          )}
        </div>
        {anyImages && !images && (
          <p className="ml-images">
            <Icon name="eye-off" size={14} /> Remote images are blocked so senders cannot tell when you read their mail.
            <button type="button" className="ui-link-btn" onClick={() => setImages(true)}>
              Show images
            </button>
          </p>
        )}
      </header>
      <ol className="ml-msgs">
        {t.messages.map((m, i) => {
          const isOpen = open.has(i);
          const toggle = () =>
            setOpened((s) => {
              const n = new Set(s ?? []);
              if (n.has(i)) {
                n.delete(i);
              } else {
                n.add(i);
              }
              return n;
            });
          return (
            <li key={i} className={`ml-msg${isOpen ? " ml-msg-open" : ""}${m.sent || own.includes(addressOf(m.from)) ? " ml-msg-ours" : ""}`}>
              <button type="button" className="ml-msg-head" aria-expanded={isOpen} onClick={toggle}>
                <span className="ml-avatar" aria-hidden="true">
                  {nameOf(m.from).slice(0, 1).toUpperCase()}
                </span>
                <span className="ml-msg-who">
                  <span className="ml-msg-from">{nameOf(m.from)}</span>
                  {isOpen ? (
                    <span className="ml-msg-to">
                      {addressOf(m.from)} to {(m.to ?? []).map(nameOf).join(", ")}
                      {m.cc?.length ? `, copy to ${m.cc.map(nameOf).join(", ")}` : ""}
                    </span>
                  ) : (
                    <span className="ml-msg-to">{snippet(m)}</span>
                  )}
                </span>
                {(m.file_ids?.length ?? 0) > 0 && <Icon name="attach" size={12} />}
                <span className="ml-msg-at ui-tnum" title={longDate(m.at)}>
                  {shortDate(m.at)}
                </span>
              </button>
              {isOpen && (
                <div className="ml-msg-body">
                  <SandboxFrame doc={bodyDoc(m, { showImages: images, showQuote: quotes.has(i) })} title={`Message from ${nameOf(m.from)}`} minHeight={40} />
                  {hasQuote(m.body_html ?? "") && !quotes.has(i) && (
                    <button type="button" className="ml-quote-btn" onClick={() => setQuotes((s) => new Set([...s, i]))} title="Show the quoted text" aria-label="Show the quoted text">
                      •••
                    </button>
                  )}
                  {(m.file_ids ?? []).length > 0 && (
                    <ul className="ml-files">
                      {(m.file_ids ?? []).map((fid) => {
                        const f = files.get(fid);
                        return (
                          <li key={fid}>
                            <a className="ml-file" href={`/api/files/${encodeURIComponent(fid)}`} target="_blank" rel="noreferrer" download={f?.name}>
                              <Icon name="file" size={14} />
                              <span className="ml-file-name">{f?.name ?? "Attachment"}</span>
                              {f && <span className="fm-muted">{fileSize(f.size)}</span>}
                            </a>
                          </li>
                        );
                      })}
                    </ul>
                  )}
                </div>
              )}
            </li>
          );
        })}
      </ol>
      {unassigned.length > 0 && (
        <ul className="ml-files ml-files-thread">
          {unassigned.map((f) => (
            <li key={f.id}>
              <a className="ml-file" href={`/api/files/${encodeURIComponent(f.id)}`} target="_blank" rel="noreferrer" download={f.name}>
                <Icon name="file" size={14} />
                <span className="ml-file-name">{f.name}</span>
                <span className="fm-muted">{fileSize(f.size)}</span>
              </a>
            </li>
          ))}
        </ul>
      )}
      {canWrite &&
        (reply ? (
          <Composer
            key={draftKey}
            boxes={boxes}
            thread={t}
            mode={reply}
            own={own}
            initial={draft}
            onClose={() => {
              setReply(null);
              setDraft(null);
            }}
            onSent={() => {
              setReply(null);
              setDraft(null);
            }}
            onRestore={(dr) => {
              setDraft(dr);
              setDraftKey((k) => k + 1);
              setReply(mode0.current ?? "reply");
            }}
            onDelivered={() => {
              onSent();
              void th.reload().then(() => setOpened(null));
            }}
          />
        ) : (
          <div className="ml-reply-bar">
            <button type="button" className="ui-btn" onClick={() => setReply("reply")}>
              <Icon name="reply" size={14} /> Reply <Kbd keys="r" />
            </button>
            <button type="button" className="ui-btn" onClick={() => setReply("all")}>
              Reply to all <Kbd keys="a" />
            </button>
            <button type="button" className="ui-btn" onClick={() => setReply("forward")}>
              <Icon name="forward" size={14} /> Forward <Kbd keys="f" />
            </button>
          </div>
        ))}
    </div>
  );
}

function snippet(m: ThreadMessage): string {
  const text = m.body_text || (m.body_html ?? "").replace(/<style[\s\S]*?<\/style>/gi, " ").replace(/<[^>]+>/g, " ");
  return text
    .replace(/&nbsp;/g, " ")
    .replace(/&amp;/g, "&")
    .replace(/[\u034f\u200b-\u200f\u2060\ufeff]/g, "")
    .replace(/\s+/g, " ")
    .trim()
    .slice(0, 140);
}

// ---- writing ----

interface Draft {
  from: string;
  to: string;
  cc: string;
  subject: string;
  body: string;
}

/** SEND_CONFIRM_MS: how long the composer waits for the server to say a
 * held message went, a server restart included. */
const SEND_CONFIRM_MS = 3 * 60_000;

function useSender() {
  const toast = useToast();
  return useCallback(
    async (input: Parameters<typeof mailApi.sendMail>[0], restore: () => void, done: () => void, delivered?: () => void, draftKey?: string) => {
      try {
        const p = await mailApi.sendMail(input);
        let cancelled = false;
        toast.toast({
          text: `Sending to ${input.to.join(", ")}`,
          ms: UNDO_SEND_MS,
          actions: [
            {
              label: "Undo",
              run: async () => {
                cancelled = true;
                try {
                  const c = await mailApi.cancelMail(p.pending_id);
                  if (c.status === "cancelled") {
                    restore();
                    toast.toast({ text: "Sending cancelled; the draft is back.", ms: 3000 });
                  } else {
                    toast.toast({ tone: "error", text: "It was too late to cancel: the email is already sent." });
                  }
                } catch (e) {
                  toast.toast({ tone: "error", text: `Sending was not cancelled: ${errorText(e)}` });
                }
              },
            },
          ],
        });
        done();
        window.setTimeout(async () => {
          if (cancelled) {
            return;
          }
          // The server may restart while the message is held: it keeps the
          // message and sends it on time, so the polls go on for a while
          // before the outcome counts as unknown.
          const seen: (string | null)[] = [];
          const started = Date.now();
          while (Date.now() - started < SEND_CONFIRM_MS) {
            let s: Awaited<ReturnType<typeof mailApi.pendingMail>> | null = null;
            try {
              s = await mailApi.pendingMail(p.pending_id);
            } catch {
              s = null;
            }
            seen.push(s?.status ?? null);
            const outcome = settleOutcome(seen);
            if (outcome === "sent") {
              if (draftKey) {
                clearDraft(draftKey);
              }
              delivered?.();
              toast.toast({ tone: "success", text: "The email is sent.", ms: 3000 });
              return;
            }
            if (outcome === "failed") {
              restore();
              toast.toast({ tone: "error", text: `The email was not sent: ${s?.error ?? "the mailbox refused it"}. The draft is back.` });
              return;
            }
            if (outcome === "cancelled") {
              return;
            }
            await new Promise((r) => window.setTimeout(r, Date.now() - started < 30_000 ? 1500 : 5000));
          }
          restore();
          toast.toast({
            tone: "error",
            text: "The server did not confirm that the email went out. Check your Sent folder before sending it again; the draft is kept.",
          });
        }, UNDO_SEND_MS + 500);
      } catch (e) {
        // The draft was put away on send; a refusal brings it back.
        restore();
        toast.toast({ tone: "error", text: `The email was not sent: ${errorText(e)}. The draft is back.` });
      }
    },
    [toast],
  );
}

function checkDraft(d: Draft): string {
  const to = splitAddresses(d.to);
  const cc = splitAddresses(d.cc);
  if (!d.from) {
    return "Choose the mailbox to send from.";
  }
  if (to.length === 0) {
    return "Add at least one recipient.";
  }
  const bad = [...to, ...cc].find((a) => !validAddress(addressOf(a)));
  if (bad) {
    return `${bad} is not an email address.`;
  }
  if (!d.body.trim()) {
    return "Write the message.";
  }
  const gaps = unfilled(`${d.subject}\n${d.body}`);
  if (gaps.length) {
    return `Replace ${gaps.map((g) => `{{${g}}}`).join(", ")} with the real text before sending.`;
  }
  return "";
}

function DraftFields({ d, set, boxes, autoFocus, vars }: { d: Draft; set: (p: Partial<Draft>) => void; boxes: MailboxView[]; autoFocus: "to" | "body"; vars?: TemplateVars }) {
  const [showCc, setShowCc] = useState(!!d.cc);
  const senders = boxes.filter((b) => b.can_send);
  const { state } = useSales();
  const all = useTemplates();
  const templates = useMemo(() => filled(all, { my_name: userName(state.me), ...vars }), [all, state.me, vars]);
  return (
    <div className="ml-draft">
      <div className="ml-draft-row">
        <span className="fm-label">From</span>
        <Select label="From" value={d.from || null} placeholder={senders.length ? "Choose a mailbox" : "No mailbox of yours can send"} options={senders.map((b) => ({ value: b.id, label: b.email }))} onChange={(v) => set({ from: v ?? "" })} />
      </div>
      <label className="ml-draft-row">
        <span className="fm-label">To</span>
        <input className="ui-input" autoFocus={autoFocus === "to"} value={d.to} onChange={(e) => set({ to: e.target.value })} placeholder="name@example.com, another@example.com" />
        {!showCc && (
          <button type="button" className="ui-link-btn" onClick={() => setShowCc(true)}>
            Add Cc
          </button>
        )}
      </label>
      {showCc && (
        <label className="ml-draft-row">
          <span className="fm-label">Cc</span>
          <input className="ui-input" value={d.cc} onChange={(e) => set({ cc: e.target.value })} />
        </label>
      )}
      <label className="ml-draft-row">
        <span className="fm-label">Subject</span>
        <input className="ui-input" value={d.subject} onChange={(e) => set({ subject: e.target.value })} />
      </label>
      {templates.length > 0 && (
        <label className="ml-draft-row">
          <span className="fm-label">Template</span>
          <select
            className="ui-input"
            value=""
            onChange={(e) => {
              const t = templates.find((x) => x.id === e.target.value);
              if (t) {
                // A reply keeps its "Re:" subject; a new email takes the template's.
                set({ body: t.body + (d.body.includes("---------- Forwarded message") ? d.body : ""), ...(t.subject && !d.subject ? { subject: t.subject } : {}) });
              }
            }}
          >
            <option value="">{d.body.trim() ? "Replace the text with a template…" : "Start from a template…"}</option>
            {templates.map((t) => (
              <option key={t.id} value={t.id}>
                {t.name}
              </option>
            ))}
          </select>
        </label>
      )}
      <textarea className="ui-input ml-body" rows={8} autoFocus={autoFocus === "body"} value={d.body} onChange={(e) => set({ body: e.target.value })} aria-label="Message" />
    </div>
  );
}

function Composer({
  boxes,
  thread,
  mode,
  own,
  initial,
  onClose,
  onSent,
  onRestore,
  onDelivered,
}: {
  boxes: MailboxView[];
  thread: ThreadDetail;
  mode: "reply" | "all" | "forward";
  own: string[];
  /** initial: a draft brought back by Undo or a failed send. */
  initial?: Draft | null;
  onClose: () => void;
  onSent: () => void;
  onRestore: (d: Draft) => void;
  onDelivered: () => void;
}) {
  const send = useSender();
  const init = useMemo<Draft>(() => {
    const r = mode === "forward" ? { to: [], cc: [] } : replyRecipients(thread, own, mode === "all");
    const mb = boxes.find((b) => b.id === thread.mailbox_id && b.can_send) ?? boxes.find((b) => b.can_send);
    const last = thread.messages[thread.messages.length - 1];
    const fwd = mode === "forward" && last ? `\n\n---------- Forwarded message ----------\nFrom: ${last.from}\nDate: ${longDate(last.at)}\nSubject: ${thread.subject}\n\n${snippetFull(last)}` : "";
    return { from: mb?.id ?? "", to: r.to.join(", "), cc: r.cc.join(", "), subject: mode === "forward" ? `Fwd: ${thread.subject}` : replySubject(thread.subject), body: fwd };
  }, [thread, mode, own, boxes]);
  const key = threadDraftKey(thread.id, mode);
  // The person written to: the sender of the last message that is not ours.
  const vars = useMemo<TemplateVars>(() => {
    const theirs = [...thread.messages].reverse().find((m) => !own.some((o) => addressOf(m.from).toLowerCase() === o.toLowerCase()));
    const name = theirs && nameOf(theirs.from).includes("@") ? "" : theirs ? nameOf(theirs.from) : "";
    return varsFor({ person: name, deal: thread.deal });
  }, [thread, own]);
  const [d, setD] = useState<Draft>(() => initial ?? loadDraft(key) ?? init);
  const [err, setErr] = useState("");
  const set = (p: Partial<Draft>) =>
    setD((x) => {
      const next = { ...x, ...p };
      saveDraft(key, next);
      return next;
    });
  const submit = () => {
    const e = checkDraft(d);
    setErr(e);
    if (e) {
      return;
    }
    saveDraft(key, d);
    const last = thread.messages[thread.messages.length - 1];
    const keep = d;
    void send(
      {
        mailbox_id: d.from,
        to: splitAddresses(d.to),
        cc: splitAddresses(d.cc),
        subject: d.subject,
        body_text: d.body,
        body_html: textToHTML(d.body),
        thread_id: mode === "forward" ? undefined : thread.id,
        in_reply_to: mode === "forward" ? undefined : last?.message_id,
        deal_id: thread.deal_id,
      },
      // The composer closes on send, so the pane brings the draft back.
      () => onRestore(keep),
      onSent,
      onDelivered,
      key,
    );
  };
  useShortcut("mod+enter", submit, { label: "Send", group: "Mail", allowInInput: true, id: "mail:send-reply" });
  return (
    <section className="ml-composer" aria-label={mode === "forward" ? "Forward" : "Reply"}>
      <DraftFields d={d} set={set} boxes={boxes} autoFocus={mode === "forward" ? "to" : "body"} vars={vars} />
      {err && (
        <p className="ui-field-error" role="alert">
          {err}
        </p>
      )}
      <div className="ml-composer-actions">
        <button type="button" className="ui-btn ui-btn-primary" onClick={submit}>
          <Icon name="send" size={14} /> Send <Kbd keys="mod+enter" />
        </button>
        <button
          type="button"
          className="ui-btn ui-btn-ghost"
          onClick={() => {
            clearDraft(key);
            onClose();
          }}
        >
          Discard
        </button>
        <span className="fm-hint">You have ten seconds to undo after sending.</span>
      </div>
    </section>
  );
}

function snippetFull(m: ThreadMessage): string {
  return m.body_text || (m.body_html ?? "").replace(/<br\s*\/?>/gi, "\n").replace(/<\/p>/gi, "\n\n").replace(/<[^>]+>/g, "").replace(/&nbsp;/g, " ").replace(/&amp;/g, "&").trim();
}

function ComposeDialog({ boxes, onClose, onSent }: { boxes: MailboxView[]; onClose: () => void; onSent: () => void }) {
  const send = useSender();
  const [d, setD] = useState<Draft>(() => {
    const kept = loadDraft(NEW_DRAFT_KEY);
    const from = boxes.find((b) => b.can_send)?.id ?? "";
    return kept ? { ...kept, from: boxes.some((b) => b.id === kept.from && b.can_send) ? kept.from : from } : { from, to: "", cc: "", subject: "", body: "" };
  });
  const [err, setErr] = useState("");
  const [hidden, setHidden] = useState(false);
  const set = (p: Partial<Draft>) =>
    setD((x) => {
      const next = { ...x, ...p };
      saveDraft(NEW_DRAFT_KEY, next);
      return next;
    });
  const discard = () => {
    clearDraft(NEW_DRAFT_KEY);
    onClose();
  };
  const submit = () => {
    const e = checkDraft(d);
    setErr(e);
    if (e) {
      return;
    }
    saveDraft(NEW_DRAFT_KEY, d);
    const keep = d;
    setHidden(true);
    void send(
      { mailbox_id: d.from, to: splitAddresses(d.to), cc: splitAddresses(d.cc), subject: d.subject, body_text: d.body, body_html: textToHTML(d.body) },
      () => {
        setD(keep);
        setHidden(false);
      },
      () => {
        window.setTimeout(() => setHidden((h) => (h ? (onClose(), h) : h)), UNDO_SEND_MS + 200);
      },
      onSent,
      NEW_DRAFT_KEY,
    );
  };
  return (
    <Modal
      open={!hidden}
      onClose={onClose}
      title="New email"
      width={620}
      footer={
        <>
          <span className="fm-hint ml-footer-hint">Ten seconds to undo after sending.</span>
          <button type="button" className="ui-btn" onClick={discard}>
            Discard
          </button>
          <button type="button" className="ui-btn ui-btn-primary" onClick={submit}>
            Send <Kbd keys="mod+enter" />
          </button>
        </>
      }
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            submit();
          }
        }}
      >
        <DraftFields d={d} set={set} boxes={boxes} autoFocus="to" />
        {err && (
          <p className="ui-field-error" role="alert">
            {err}
          </p>
        )}
      </form>
    </Modal>
  );
}

// openSignIn sends the popup opened on the click to Google, or the page
// itself when the browser blocked the popup.
function openSignIn(win: Window | null, url: string) {
  if (win) {
    win.location.href = url;
  } else {
    window.location.assign(url);
  }
}

function ConnectDialog({ onClose }: { onClose: () => void }) {
  const [email, setEmail] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const go = async () => {
    if (!validAddress(email.trim())) {
      setErr("Write the address of a Google Workspace mailbox, such as name@aenix.io.");
      return;
    }
    setBusy(true);
    try {
      const win = window.open("", MAILBOX_MESSAGE, "width=520,height=680");
      const { url } = await mailApi.connectMailbox(email.trim());
      openSignIn(win, url);
    } catch (e) {
      setErr(errorText(e));
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title="Connect a mailbox"
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void go()}>
            Continue to Google
          </button>
        </>
      }
    >
      <form
        className="fm-dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void go();
        }}
      >
        <p>Google asks you to allow reading and sending mail for this address. Threads with people in the CRM then appear here and on their deals.</p>
        <label className="fm-field">
          <span className="fm-label">Address</span>
          <input className="ui-input" data-autofocus type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="name@aenix.io" />
        </label>
        {err && (
          <p className="ui-field-error" role="alert">
            {err}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}
