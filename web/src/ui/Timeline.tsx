// Timeline and Composer (crm-ux.md 7.1, 7.2). The composer is a tabbed shell
// (Note, Task, Mail, Call, Meeting) collapsed to "Write a note…" until used;
// notes and mail keep their draft per record; tasks read the date and time
// from the subject line. The timeline groups Upcoming, Pinned and days,
// collapses bursts of system events, filters by type, person and text, and
// offers pin, copy link and delete on every item.

import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from "react";

import { DatePicker } from "./DatePicker";
import { formatDate } from "./dates";
import { Markdown } from "./Markdown";
import { userName } from "../users";
import { dayOf, formatClock, formatDateTime, formatDue, formatTime, withZone } from "./format";
import { Icon, type IconName } from "./icons";
import { Menu, type MenuItem } from "./Overlay";
import { Chip, EmptyState, Tabs } from "./primitives";
import { FILTER_LABEL, groupTimeline, limitGroups, parseTaskLine, TIMELINE_PAGE, type ItemKind, type TimelineFilter, type TimelineItem } from "./timeline";

const KIND_ICON: Record<ItemKind, IconName> = { note: "note", task: "task", mail: "mail", call: "call", meeting: "meeting", file: "file", stage: "arrow-right", change: "edit", touch: "linkedin", system: "dot" };

export interface TimelineProps {
  items: TimelineItem[];
  today: string;
  onPin?: (id: string, pinned: boolean) => void;
  onDelete?: (id: string) => void;
  onCopyLink?: (id: string) => void;
  onToggleTask?: (id: string, done: boolean) => void;
  /** people: the people of a company timeline, for the person filter. */
  people?: string[];
  /** pageSize: items shown before "Show more" (TIMELINE_PAGE). */
  pageSize?: number;
  /** filters: the type filters offered; all of them by default. */
  filters?: TimelineFilter[];
}

function timeOf(at: string): string {
  return formatTime(at);
}

export function Timeline({ items, today, onPin, onDelete, onCopyLink, onToggleTask, people, pageSize = TIMELINE_PAGE, filters }: TimelineProps) {
  const [filter, setFilter] = useState<TimelineFilter>("all");
  const [limit, setLimit] = useState(pageSize);
  const more = useRef<HTMLButtonElement>(null);
  const [query, setQuery] = useState("");
  const [person, setPerson] = useState("");
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const [menuFor, setMenuFor] = useState<string | null>(null);
  const menuRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const all = useMemo(() => groupTimeline(person ? items.filter((i) => i.tags?.includes(person)) : items, today, filter, query), [items, person, today, filter, query]);
  const { groups, hidden } = useMemo(() => limitGroups(all, limit), [all, limit]);
  useEffect(() => setLimit(pageSize), [filter, query, person, pageSize]);
  // infinite scroll: the next page loads as "Show more" comes into view
  useEffect(() => {
    const el = more.current;
    if (!el || typeof IntersectionObserver === "undefined") {
      return;
    }
    const io = new IntersectionObserver((es) => {
      if (es.some((e) => e.isIntersecting)) {
        setLimit((l) => l + pageSize);
      }
    });
    io.observe(el);
    return () => io.disconnect();
  }, [hidden > 0, pageSize]);
  const hasMenu = !!(onPin || onDelete || onCopyLink);
  const menuItem = items.find((i) => i.id === menuFor);
  const menuItems: MenuItem[] = [];
  if (menuItem) {
    if (onPin && menuItem.kind === "note") {
      menuItems.push({ id: "pin", label: menuItem.pinned ? "Unpin" : "Pin to top", icon: "flag", run: () => onPin(menuItem.id, !menuItem.pinned) });
    }
    if (onCopyLink) {
      menuItems.push({ id: "link", label: "Copy link", icon: "link", run: () => onCopyLink(menuItem.id) });
    }
    if (onDelete) {
      menuItems.push({ id: "delete", label: "Delete", icon: "trash", danger: true, run: () => onDelete(menuItem.id) });
    }
  }

  const row = (i: TimelineItem): ReactNode => {
    const expanded = open[i.id];
    const overdue = i.kind === "task" && !i.done && dayOf(i.at) < today;
    return (
      <li key={i.id} className={`ui-tl-item ui-tl-${i.kind}`}>
        {i.kind === "task" && onToggleTask ? (
          <input type="checkbox" className="ui-tl-check" aria-label={`${i.done ? "Reopen" : "Done"}: ${i.title}`} checked={!!i.done} onChange={() => onToggleTask(i.id, !i.done)} />
        ) : (
          <Icon name={KIND_ICON[i.kind]} className="ui-tl-icon" />
        )}
        <div className="ui-tl-main">
          <button type="button" className="ui-tl-title" aria-expanded={i.body ? !!expanded : undefined} onClick={() => i.body && setOpen((o) => ({ ...o, [i.id]: !o[i.id] }))}>
            {i.href ? (
              <a href={i.href} className="ui-link" target="_blank" rel="noopener noreferrer" onClick={(e) => e.stopPropagation()}>
                {i.title}
              </a>
            ) : (
              <span className={i.done ? "ui-done" : undefined}>{i.title}</span>
            )}
            {i.tags?.map((t) => (
              <Chip key={t}>{t}</Chip>
            ))}
            {i.pinned && <Icon name="flag" size={12} label="Pinned" className="ui-faint" />}
          </button>
          {i.body && (
            <div className={`ui-tl-body ui-md${expanded ? "" : " ui-clamp-2"}`}>
              <Markdown text={i.body} />
            </div>
          )}
        </div>
        <span className={`ui-tl-when ui-tnum${overdue ? " ui-danger-text" : ""}`}>
          {i.kind === "task" && !i.done ? (
            <span title={timeOf(i.at) ? withZone(formatDateTime(i.at, today)) : undefined}>{formatDue(dayOf(i.at), timeOf(i.at) ? i.at.slice(11, 16) : undefined, today)}</span>
          ) : (
            <span title={withZone(formatDateTime(i.at, today))}>{timeOf(i.at)}</span>
          )}
          {i.by && <span className="ui-faint"> · {userName(i.by)}</span>}
          {i.meta && <span className="ui-faint"> · {i.meta}</span>}
        </span>
        {hasMenu && (
          <button
            ref={(el) => {
              if (el) menuRefs.current.set(i.id, el);
            }}
            type="button"
            className="ui-tl-more"
            aria-label={`${i.title}: actions`}
            aria-haspopup="menu"
            onClick={() => setMenuFor(i.id)}
          >
            <Icon name="more" size={14} />
          </button>
        )}
      </li>
    );
  };

  return (
    <div className="ui-timeline">
      <div className="ui-tl-filters" role="toolbar" aria-label="Filter the timeline">
        {(filters ?? (Object.keys(FILTER_LABEL) as TimelineFilter[])).map((f) => (
          <button key={f} type="button" className={`ui-pill${f === filter ? " ui-pill-on" : ""}`} aria-pressed={f === filter} onClick={() => setFilter(f)}>
            {FILTER_LABEL[f]}
          </button>
        ))}
        {people && people.length > 0 && (
          <select className="ui-input ui-input-small" aria-label="Person" value={person} onChange={(e) => setPerson(e.target.value)}>
            <option value="">Everyone</option>
            {people.map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>
        )}
        <span className="ui-toolbar-gap" />
        <label className="ui-search-inline">
          <Icon name="search" size={14} />
          <input className="ui-input ui-input-bare" aria-label="Search the timeline" placeholder="Search" value={query} onChange={(e) => setQuery(e.target.value)} />
        </label>
      </div>
      {groups.length === 0 && <EmptyState icon="clock" text={query || filter !== "all" || person ? "Nothing in the timeline matches this filter." : "Nothing has happened here yet. Notes, mail, calls and changes appear here."} />}
      {groups.map((g) => (
        <section key={g.id} className="ui-tl-group" aria-label={g.label}>
          <h3 className="ui-micro ui-tl-day">{g.label}</h3>
          <ul className="ui-tl-list">
            {g.entries.map((e) =>
              e.type === "item" ? (
                row(e.item)
              ) : open[e.id] ? (
                <li key={e.id} className="ui-tl-burst-open">
                  <button type="button" className="ui-link-btn" aria-expanded="true" onClick={() => setOpen((o) => ({ ...o, [e.id]: false }))}>
                    <Icon name="chevron-down" size={12} /> {e.items.length} field changes
                  </button>
                  <ul className="ui-tl-list">{e.items.map(row)}</ul>
                </li>
              ) : (
                <li key={e.id} className="ui-tl-item ui-tl-burst">
                  <Icon name="dot" className="ui-tl-icon ui-faint" />
                  <button type="button" className="ui-link-btn" aria-expanded="false" onClick={() => setOpen((o) => ({ ...o, [e.id]: true }))}>
                    {e.items.length} field changes <Icon name="chevron-right" size={12} />
                  </button>
                </li>
              ),
            )}
          </ul>
        </section>
      ))}
      {hidden > 0 && (
        <button ref={more} type="button" className="ui-btn ui-btn-ghost ui-btn-small ui-tl-showmore" onClick={() => setLimit((l) => l + pageSize)}>
          Show {Math.min(hidden, pageSize)} more of {hidden}
        </button>
      )}
      {menuFor && <Menu open onClose={() => setMenuFor(null)} anchor={{ current: menuRefs.current.get(menuFor) ?? null }} items={menuItems} label="Item actions" />}
    </div>
  );
}

export type ComposerKind = "note" | "task" | "mail" | "call" | "meeting" | "file";

export interface ComposerSubmit {
  kind: ComposerKind;
  text: string;
  due?: string;
  time?: string;
  to?: string;
  from?: string;
  subject?: string;
  outcome?: string;
  duration?: number;
  followUp?: { subject: string; due?: string };
  /** files: what the File tab uploads. */
  files?: File[];
}

export interface ComposerProps {
  /** recordKey: drafts are kept per record in localStorage. */
  recordKey: string;
  today: string;
  /** mailboxes: the current user's connected mailboxes; none shows Connect. */
  mailboxes: string[];
  onConnectMailbox?: () => void;
  onSubmit: (s: ComposerSubmit) => void | Promise<void>;
  defaultTo?: string;
  /** startOpen: render expanded (the demo page and tests). */
  startOpen?: boolean;
  /** startKind: the tab it opens on (Write opens Mail). */
  startKind?: ComposerKind;
  /** kinds: the composer's tabs, in order; note, task, mail, call and
   *  meeting by default ("file" adds the upload tab). */
  kinds?: ComposerKind[];
  /** connectText and connectLabel: what the Mail tab says without a
   *  mailbox that can send, and its button. */
  connectText?: string;
  connectLabel?: string;
  /** focusOnOpen: move focus into the text when it opens (default true);
   *  a tab that only shows the composer passes false, so keys pressed next
   *  are not typed into it. */
  focusOnOpen?: boolean;
  /** templates: ready emails for the Mail tab, already filled for the
   *  record; choosing one puts its subject and text in. */
  templates?: ComposerTemplate[];
}

/** ComposerTemplate: a ready email the Mail tab offers. */
export interface ComposerTemplate {
  id: string;
  name: string;
  subject?: string;
  body: string;
}

/** caretToEnd: a saved draft continues where it ended. */
function caretToEnd(el: HTMLInputElement | HTMLTextAreaElement) {
  const n = el.value.length;
  el.setSelectionRange(n, n);
}

export const OUTCOMES = ["Connected", "No answer", "Left voicemail", "Meeting held", "No-show"];

function draftKey(recordKey: string, kind: ComposerKind) {
  return `aemarket.draft.${recordKey}.${kind}`;
}

function readDraft(recordKey: string, kind: ComposerKind): string {
  try {
    return window.localStorage.getItem(draftKey(recordKey, kind)) ?? "";
  } catch {
    return "";
  }
}

const KIND_LABEL: Record<ComposerKind, string> = { note: "Note", task: "Task", mail: "Mail", call: "Call", meeting: "Meeting", file: "File" };
const PLACEHOLDER: Record<ComposerKind, string> = {
  note: "Write a note… (Markdown)",
  task: "What to do: “call Anna tomorrow 3pm”",
  mail: "Write the message",
  call: "What was said",
  meeting: "What was agreed",
  file: "",
};

export function Composer({ recordKey, today, mailboxes, onConnectMailbox, onSubmit, defaultTo, startOpen, startKind, kinds = ["note", "task", "mail", "call", "meeting"], connectText, connectLabel, focusOnOpen = true, templates = [] }: ComposerProps) {
  const [kind, setKind] = useState<ComposerKind>(startKind ?? kinds[0] ?? "note");
  const [files, setFiles] = useState<File[]>([]);
  const [dragOver, setDragOver] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const [active, setActive] = useState(!!startOpen || !!startKind);
  const [text, setText] = useState(() => (typeof window === "undefined" ? "" : readDraft(recordKey, startKind ?? kinds[0] ?? "note")));
  const [due, setDue] = useState<string | null>(null);
  const [subject, setSubject] = useState("");
  const [to, setTo] = useState(defaultTo ?? "");
  const [from, setFrom] = useState(mailboxes[0] ?? "");
  const [outcome, setOutcome] = useState(OUTCOMES[0]);
  const [duration, setDuration] = useState("");
  const [followUp, setFollowUp] = useState(false);
  const [followSubject, setFollowSubject] = useState("");
  const [followDue, setFollowDue] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const area = useRef<HTMLTextAreaElement>(null);
  const idBase = useId();
  const drafted = kind === "note" || kind === "mail";

  useEffect(() => {
    if (typeof window !== "undefined") {
      setText(drafted ? readDraft(recordKey, kind) : "");
    }
  }, [kind, recordKey]);
  useEffect(() => {
    if (!mailboxes.includes(from)) {
      setFrom(mailboxes[0] ?? "");
    }
  }, [mailboxes.join("\n")]);
  useEffect(() => {
    if (!drafted) {
      return;
    }
    try {
      if (text) {
        window.localStorage.setItem(draftKey(recordKey, kind), text);
      } else {
        window.localStorage.removeItem(draftKey(recordKey, kind));
      }
    } catch {
      // drafts are a convenience
    }
  }, [text, kind, recordKey]);
  useEffect(() => {
    const el = area.current;
    if (el) {
      el.style.height = "auto";
      el.style.height = `${Math.min(el.scrollHeight, window.innerHeight * 0.4)}px`;
    }
  }, [text, active, kind]);

  const parsed = kind === "task" ? parseTaskLine(text, today) : null;

  const wrap = (before: string, after = before) => {
    const el = area.current;
    if (!el) {
      return;
    }
    const { selectionStart: s, selectionEnd: e } = el;
    setText(text.slice(0, s) + before + text.slice(s, e) + after + text.slice(e));
    requestAnimationFrame(() => {
      el.focus();
      el.setSelectionRange(s + before.length, e + before.length);
    });
  };

  const reset = () => {
    setText("");
    setSubject("");
    setDue(null);
    setDuration("");
    setFollowUp(false);
    setFollowSubject("");
    setFollowDue(null);
    setFiles([]);
    setError(null);
  };

  const submit = async () => {
    const payload: ComposerSubmit = { kind, text: text.trim() };
    if (kind === "task") {
      const pt = parseTaskLine(text, today);
      if (!pt.subject) {
        setError("A task needs a subject.");
        return;
      }
      payload.text = pt.subject;
      payload.due = due ?? pt.due;
      payload.time = pt.time;
    } else if (kind === "mail") {
      if (!from) {
        setError("Connect a mailbox to send mail from aemarket.");
        return;
      }
      if (!to.trim() || !subject.trim()) {
        setError("A message needs a recipient and a subject.");
        return;
      }
      Object.assign(payload, { to: to.trim(), from, subject: subject.trim() });
    } else if (kind === "call" || kind === "meeting") {
      Object.assign(payload, { outcome, duration: duration ? Number(duration) : undefined, due: due ?? today });
      if (followUp) {
        if (!followSubject.trim()) {
          setError("The follow-up task needs a subject.");
          return;
        }
        payload.followUp = { subject: followSubject.trim(), due: followDue ?? undefined };
      }
    } else if (kind === "file") {
      if (files.length === 0) {
        setError("Choose a file or drop one here.");
        return;
      }
      payload.files = files;
    } else if (!payload.text) {
      setError("The note is empty.");
      return;
    }
    setBusy(true);
    try {
      await onSubmit(payload);
      reset();
      setActive(!!startOpen);
    } catch (err) {
      setError(`It was not saved: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setBusy(false);
    }
  };

  if (!active) {
    return (
      <button type="button" className="ui-composer-collapsed" onClick={() => setActive(true)}>
        <Icon name="edit" size={14} />
        {text ? "Continue the draft…" : "Write a note…"}
      </button>
    );
  }

  return (
    <div
      className="ui-composer"
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
          e.preventDefault();
          void submit();
        } else if (e.key === "Escape" && !startOpen) {
          e.stopPropagation();
          setActive(false);
        }
      }}
    >
      <Tabs
        label="Composer"
        idBase={idBase}
        value={kind}
        onChange={(k) => {
          setKind(k as ComposerKind);
          setError(null);
        }}
        items={kinds.map((k) => ({ id: k, label: KIND_LABEL[k], icon: k === "file" ? "file" : KIND_ICON[k] }))}
      />
      <div role="tabpanel" id={`${idBase}-panel-${kind}`} aria-labelledby={`${idBase}-tab-${kind}`} className="ui-composer-body">
        {kind === "mail" && (
          <>
            {mailboxes.length === 0 ? (
              <div className="ui-composer-connect">
                <span>{connectText ?? "Connect your Google mailbox to send from aemarket."}</span>
                {onConnectMailbox && (
                  <button type="button" className="ui-btn ui-btn-small" onClick={onConnectMailbox}>
                    {connectLabel ?? "Connect"}
                  </button>
                )}
              </div>
            ) : (
              <label className="ui-form-row">
                <span>From</span>
                <select className="ui-input" value={from} onChange={(e) => setFrom(e.target.value)}>
                  {mailboxes.map((m) => (
                    <option key={m}>{m}</option>
                  ))}
                </select>
              </label>
            )}
            <label className="ui-form-row">
              <span>To</span>
              <input className="ui-input" value={to} onChange={(e) => setTo(e.target.value)} placeholder="name@company.com" />
            </label>
            <label className="ui-form-row">
              <span>Subject</span>
              <input className="ui-input" value={subject} onChange={(e) => setSubject(e.target.value)} />
            </label>
            {templates.length > 0 && (
              <label className="ui-form-row">
                <span>Template</span>
                <select
                  className="ui-input"
                  value=""
                  onChange={(e) => {
                    const t = templates.find((x) => x.id === e.target.value);
                    if (!t) {
                      return;
                    }
                    if (t.subject) {
                      setSubject(t.subject);
                    }
                    setText(t.body);
                    area.current?.focus();
                  }}
                >
                  <option value="">{text.trim() ? "Replace the text with a template…" : "Start from a template…"}</option>
                  {templates.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name}
                    </option>
                  ))}
                </select>
              </label>
            )}
          </>
        )}
        {drafted && (
          <div className="ui-composer-tools" role="toolbar" aria-label="Formatting">
            <button type="button" className="ui-icon-btn" aria-label="Bold" onClick={() => wrap("**")}>
              <b>B</b>
            </button>
            <button type="button" className="ui-icon-btn" aria-label="Italic" onClick={() => wrap("_")}>
              <i>I</i>
            </button>
            <button type="button" className="ui-icon-btn" aria-label="List" onClick={() => wrap("\n- ", "")}>
              <Icon name="textarea" size={14} />
            </button>
            <button type="button" className="ui-icon-btn" aria-label="Link" onClick={() => wrap("[", "](https://)")}>
              <Icon name="link" size={14} />
            </button>
          </div>
        )}
        {kind === "file" ? (
          <div
            className={`ui-dropzone ui-composer-drop${dragOver ? " ui-dropzone-hot" : ""}`}
            onDragOver={(e) => {
              e.preventDefault();
              setDragOver(true);
            }}
            onDragLeave={() => setDragOver(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragOver(false);
              setFiles((f) => [...f, ...Array.from(e.dataTransfer.files)]);
            }}
          >
            <input ref={fileInput} type="file" multiple hidden aria-label="Files to attach" onChange={(e) => setFiles((f) => [...f, ...Array.from(e.target.files ?? [])])} />
            <button type="button" className="ui-btn ui-btn-small" onClick={() => fileInput.current?.click()}>
              <Icon name="file" size={14} />
              Choose files
            </button>
            <span className="ui-faint">or drop them here, 50 MB at most each</span>
            {files.length > 0 && (
              <div className="ui-chips" aria-label="Files to attach">
                {files.map((f, i) => (
                  <Chip key={`${f.name}-${i}`} icon="file" onRemove={() => setFiles((x) => x.filter((_, j) => j !== i))} removeLabel={`Remove ${f.name}`}>
                    {f.name}
                  </Chip>
                ))}
              </div>
            )}
          </div>
        ) : kind === "task" ? (
          <input
            className="ui-input ui-composer-line"
            autoFocus={!startOpen && focusOnOpen}
            onFocus={(e) => caretToEnd(e.currentTarget)}
            aria-label="Task"
            placeholder={PLACEHOLDER.task}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.metaKey && !e.ctrlKey) {
                e.preventDefault();
                void submit();
              }
            }}
          />
        ) : (
          <textarea ref={area} className="ui-input ui-composer-text" autoFocus={!startOpen && focusOnOpen} onFocus={(e) => caretToEnd(e.currentTarget)} aria-label={KIND_LABEL[kind]} placeholder={PLACEHOLDER[kind]} value={text} onChange={(e) => setText(e.target.value)} rows={3} />
        )}
        {parsed && parsed.parts.length > 0 && (
          <div className="ui-chips" aria-label="Recognised in the task">
            {parsed.parts.map((pt) => (
              <Chip key={pt.kind} hue="blue" icon={pt.kind === "due" ? "calendar" : pt.kind === "time" ? "clock" : "task"} onRemove={() => setText(text.replace(pt.text, "").replace(/\s+/g, " ").trim())} removeLabel={`Remove ${pt.text}`}>
                {pt.kind === "due" && parsed.due ? formatDate(parsed.due, today) : pt.kind === "time" && parsed.time ? formatClock(parsed.time) : pt.text}
              </Chip>
            ))}
          </div>
        )}
        {(kind === "task" || kind === "call" || kind === "meeting") && (
          <div className="ui-composer-row">
            <DatePicker value={due ?? (kind === "task" ? (parsed?.due ?? null) : today)} onChange={setDue} today={today} label={kind === "task" ? "Due" : "When"} placeholder="Due date" />
            {kind !== "task" && (
              <>
                <input className="ui-input ui-input-small ui-tnum" style={{ width: 96 }} inputMode="numeric" aria-label="Duration in minutes" placeholder="Minutes" value={duration} onChange={(e) => setDuration(e.target.value.replace(/\D/g, ""))} />
                <select className="ui-input ui-input-small" aria-label="Outcome" value={outcome} onChange={(e) => setOutcome(e.target.value)}>
                  {OUTCOMES.map((o) => (
                    <option key={o}>{o}</option>
                  ))}
                </select>
              </>
            )}
          </div>
        )}
        {(kind === "call" || kind === "meeting") && (
          <>
            <label className="ui-form-check">
              <input type="checkbox" checked={followUp} onChange={(e) => setFollowUp(e.target.checked)} />
              Create follow-up task
            </label>
            {followUp && (
              <div className="ui-composer-row">
                <input className="ui-input" aria-label="Follow-up task" placeholder="Send the proposal" value={followSubject} onChange={(e) => setFollowSubject(e.target.value)} />
                <DatePicker value={followDue} onChange={setFollowDue} today={today} label="Follow-up due" />
              </div>
            )}
          </>
        )}
        {error && (
          <span className="ui-field-error" role="alert">
            {error}
          </span>
        )}
        <div className="ui-composer-actions">
          {!startOpen && (
            <button type="button" className="ui-btn ui-btn-ghost ui-btn-small" onClick={() => setActive(false)}>
              Cancel
            </button>
          )}
          <button type="button" className="ui-btn ui-btn-primary ui-btn-small" disabled={busy} onClick={() => void submit()}>
            {kind === "mail" ? "Send" : kind === "task" ? "Create task" : kind === "note" ? "Save note" : kind === "file" ? `Upload${files.length > 1 ? ` ${files.length} files` : ""}` : `Log ${kind}`}
          </button>
        </div>
      </div>
    </div>
  );
}
