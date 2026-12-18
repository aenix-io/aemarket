// The Tasks screen (crm-ux.md section 8): the inbox of open tasks, calls and
// meetings with the deals' next steps beside them, grouped by due date. Two
// panes on a wide screen, as in Close: the queue on the left, the selected
// task and its record on the right; J/K walk the queue, E marks done (a
// call or meeting asks for its outcome first), S snoozes to a visible date,
// Enter opens the record.

import { restoreDeleted } from "./opsApi";
import { useCommands } from "../ui/CommandPalette";
import type { Command } from "../ui/palette";
import { errorCode } from "./hooks";
import { Fragment, useCallback, useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";

import { useSales, useSalesMaybe } from "../context";
import { companyHref, crmHref, personHref, type Route } from "../routes";
import {
  Avatar,
  BulkBar,
  Chip,
  DateCalendar,
  DatePicker,
  EmptyState,
  ErrorState,
  formatDate,
  Icon,
  IconButton,
  Kbd,
  MenuButton,
  Modal,
  Popover,
  Select,
  Skeleton,
  Tabs,
  Timeline,
  Tooltip,
  useShortcut,
  useShortcutDocs,
  usePendingDeletes,
  useToast,
  type IconName,
  type MenuItem,
  type TimelineItem,
} from "../ui";
import { parseTaskLine } from "../ui/timeline";
import { ACTIVITY_KINDS, crmApi, type ActivityInput, type ActivityKind, type DealCareView, type DealView, type NextStepView, type TaskList, type TaskView, type TimelineEntry } from "./api";
import { NextStepForm, NextStepPopover } from "./NextStep";
import {
  CALL_OUTCOMES,
  defaultOpen,
  formatWhen,
  GROUP_LABEL,
  groupInbox,
  itemDay,
  itemOwner,
  itemRecord,
  itemSubject,
  localDay,
  MEETING_OUTCOMES,
  needsOutcome,
  nextKey,
  outcomeNote,
  relativeDue,
  snoozeChoices,
  snoozePatch,
  stepItem,
  taskItem,
  type GroupBy,
  type Item,
} from "./tasks";
import "./crm.css";
import { ownerOptions, userName, withSeats } from "../users";
import { kindLabel } from "../kinds";
import { formatClock, formatMoney, withZone, zoneName } from "../ui/format";

export const KIND_ICON: Record<ActivityKind, IconName> = {
  task: "task",
  call: "call",
  meeting: "meeting",
  email: "mail",
  deadline: "flag",
  lunch: "meeting",
};

export const KIND_NAME: Record<ActivityKind, string> = {
  task: "Task",
  call: "Call",
  meeting: "Meeting",
  email: "Email",
  deadline: "Deadline",
  lunch: "Lunch",
};

const LEAVE_MS = 1500;

/** useWide: whether the window has room for the two panes. */
function useWide(px = 1100): boolean {
  const q = `(min-width: ${px}px)`;
  const [wide, setWide] = useState(() => (typeof window === "undefined" || !window.matchMedia ? true : window.matchMedia(q).matches));
  useEffect(() => {
    if (typeof window === "undefined" || !window.matchMedia) {
      return;
    }
    const m = window.matchMedia(q);
    const on = () => setWide(m.matches);
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, [q]);
  return wide;
}

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

// ---------------------------------------------------------------------------
// The screen: loading, the URL, and every change with its undo.

export default function TasksScreen({ route }: { route: Route }) {
  const { state, setQuery, navigate } = useSales();
  const { toast, change, remove: removeSoft } = useToast();
  const pending = usePendingDeletes();
  const q = route.query;
  const owner = q.owner === "all" ? "" : q.owner || "me";
  const view = q.view === "done" ? "done" : "open";
  const kinds = useMemo(() => (q.kind ? q.kind.split(",").filter(Boolean) : []), [q.kind]);
  const [list, setList] = useState<TaskList | null>(null);
  const [done, setDone] = useState<TaskList | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [errorCode_, setErrorCode] = useState<string | undefined>(undefined);
  const [leaving, setLeaving] = useState<ReadonlySet<string>>(new Set());
  const [planAfter, setPlanAfter] = useState<{ deal_id: string; deal_title: string; company_id?: string; person_ids?: string[] } | null>(null);
  const seq = useRef(0);

  const load = useCallback(async () => {
    const n = ++seq.current;
    try {
      const [open, closed] = await Promise.all([
        crmApi.tasks({ owner, status: "open", kinds }),
        crmApi.tasks({ owner, status: "done", kinds, limit: view === "done" ? 300 : 60 }),
      ]);
      if (n === seq.current) {
        setList(open);
        setDone(closed);
        setError(null);
      }
    } catch (e) {
      if (n === seq.current) {
        setError(errText(e));
        setErrorCode(errorCode(e));
      }
    }
  }, [owner, kinds.join(","), view]);

  useEffect(() => {
    void load();
  }, [load]);

  const replaceTask = (t: Partial<TaskView> & { id: string }) =>
    setList((l) => (l ? { ...l, tasks: l.tasks.map((x) => (x.id === t.id ? { ...x, ...t } : x)) } : l));

  const fail = (what: string, e: unknown, retry?: () => void) =>
    toast({ text: `${what}: ${errText(e)}`, tone: "error", actions: retry ? [{ label: "Retry", run: retry }] : undefined });

  /** finish: mark items done; the rows strike through, stay for 1.5 s and
   *  then fold into "Done today". */
  const finish = async (items: Item[], note?: string) => {
    const keys = items.map((i) => i.key);
    setLeaving((s) => new Set([...s, ...keys]));
    const undo: (() => Promise<unknown>)[] = [];
    const failed: string[] = [];
    await Promise.all(
      items.map(async (it) => {
        try {
          if (it.type === "task") {
            await crmApi.completeActivity(it.task.id, true, note);
            const oldNote = it.task.note ?? "";
            undo.push(async () => {
              await crmApi.completeActivity(it.task.id, false);
              if (note) {
                await crmApi.updateActivity(it.task.id, { note: oldNote });
              }
            });
          } else {
            const old = { next_step: it.step.subject, next_step_at: it.step.due ?? "" };
            await crmApi.updateDeal(it.step.deal_id, { next_step: "", next_step_at: "" });
            undo.push(() => crmApi.updateDeal(it.step.deal_id, old));
          }
        } catch (e) {
          failed.push(it.key);
          fail(`"${itemSubject(it)}" was not marked done`, e, () => void finish([it], note));
        }
      }),
    );
    if (failed.length) {
      setLeaving((s) => new Set([...s].filter((k) => !failed.includes(k))));
    }
    // A deal's last open task done: ask at once what comes next, so the
    // deal is not left without a plan.
    const single = items.length === 1 && items[0].type === "task" && !failed.length ? items[0].task : null;
    if (single?.deal_id && list && !list.tasks.some((t) => t.deal_id === single.deal_id && t.id !== single.id)) {
      setPlanAfter({ deal_id: single.deal_id, deal_title: single.deal_title ?? single.subject, company_id: single.company_id, person_ids: single.person_ids });
    }
    if (undo.length) {
      change(items.length === 1 ? `Done: ${itemSubject(items[0])}` : `${undo.length} done`, async () => {
        await Promise.all(undo.map((u) => u()));
        await load();
      });
    }
    window.setTimeout(() => {
      setLeaving((s) => new Set([...s].filter((k) => !keys.includes(k))));
      void load();
    }, LEAVE_MS);
  };

  const reopen = async (t: TaskView) => {
    try {
      await crmApi.completeActivity(t.id, false);
      change(`Open again: ${t.subject}`, async () => {
        await crmApi.completeActivity(t.id, true);
        await load();
      });
      await load();
    } catch (e) {
      fail(`"${t.subject}" was not opened again`, e);
    }
  };

  const snooze = async (items: Item[], at: Date, moveDue: boolean) => {
    const undo: (() => Promise<unknown>)[] = [];
    for (const it of items) {
      const p = snoozePatch(it, at, moveDue);
      try {
        if (it.type === "task") {
          const t = it.task;
          replaceTask({ id: t.id, remind_at: p.remind_at, show_on: p.due && p.due > localDay(at) ? p.due : localDay(at), snoozed_until: p.remind_at, overdue: false, ...(p.due ? { due: p.due } : {}) });
          await crmApi.updateActivity(t.id, { remind_at: p.remind_at, ...(p.due ? { due: p.due } : {}) });
          const back: ActivityInput = { remind_at: t.snoozed_until ? (t.remind_at ?? "") : "" };
          if (p.due) {
            back.due = t.due ?? "";
          }
          undo.push(() => crmApi.updateActivity(t.id, back));
        } else {
          await crmApi.updateDeal(it.step.deal_id, { next_step_at: p.next_step_at });
          const old = it.step.due ?? "";
          undo.push(() => crmApi.updateDeal(it.step.deal_id, { next_step_at: old }));
        }
      } catch (e) {
        fail(`"${itemSubject(it)}" was not snoozed`, e);
      }
    }
    if (undo.length) {
      change(`Snoozed to ${formatWhen(at, new Date())}`, async () => {
        await Promise.all(undo.map((u) => u()));
        await load();
      });
    }
    await load();
  };

  const reschedule = async (items: Item[], day: string) => {
    const undo: (() => Promise<unknown>)[] = [];
    for (const it of items) {
      try {
        if (it.type === "task") {
          const old = it.task.due ?? "";
          await crmApi.updateActivity(it.task.id, { due: day });
          undo.push(() => crmApi.updateActivity(it.task.id, { due: old }));
        } else {
          const old = it.step.due ?? "";
          await crmApi.updateDeal(it.step.deal_id, { next_step_at: day });
          undo.push(() => crmApi.updateDeal(it.step.deal_id, { next_step_at: old }));
        }
      } catch (e) {
        fail(`"${itemSubject(it)}" was not moved`, e);
      }
    }
    if (undo.length) {
      change(`Moved to ${formatDate(day, list?.today ?? state.today.date)}`, async () => {
        await Promise.all(undo.map((u) => u()));
        await load();
      });
    }
    await load();
  };

  const update = async (t: TaskView, patch: ActivityInput) => {
    try {
      const a = await crmApi.updateActivity(t.id, patch);
      replaceTask(a);
      void load();
    } catch (e) {
      fail(`"${t.subject}" was not saved`, e);
      throw e;
    }
  };

  const updateStep = async (s: NextStepView, patch: { next_step?: string; next_step_at?: string }) => {
    try {
      await crmApi.updateDeal(s.deal_id, patch);
      void load();
    } catch (e) {
      fail("The next step was not saved", e);
      throw e;
    }
  };

  const create = async (input: ActivityInput) => {
    const a = await crmApi.createActivity(input);
    change(`Task added: ${a.subject}`, async () => {
      await crmApi.deleteActivity(a.id);
      await load();
    });
    await load();
    setQuery({ task: `t:${a.id}` });
  };

  // remove: the kit's soft delete; the task leaves the list at once and is
  // deleted when the Undo toast is gone.
  const remove = (t: TaskView) =>
    removeSoft({
      name: `Task “${t.subject}”`,
      key: `task:${t.id}`,
      hide: () => {},
      restore: () => {},
      commit: () => crmApi.deleteActivity(t.id).then(load),
      serverUndo: () => restoreDeleted("activity", t.id).then(load),
    });

  const reassign = async (items: Item[], login: string) => {
    for (const it of items) {
      if (it.type === "task") {
        try {
          await crmApi.updateActivity(it.task.id, { owner: login });
        } catch (e) {
          fail(`"${it.task.subject}" was not reassigned`, e);
        }
      }
    }
    await load();
  };

  const openRecord = (it: Item) => {
    const r = itemRecord(it);
    if (!r) {
      toast({ text: "This task is not linked to a deal, a company or a person.", ms: 4000 });
      return;
    }
    navigate(r.kind === "deal" ? crmHref("deals", r.id) : r.kind === "company" ? companyHref(r.id) : personHref(r.id));
  };

  return (
    <>
    {planAfter && (
      <Modal open onClose={() => setPlanAfter(null)} title={`What comes next on ${planAfter.deal_title}?`} width={440}>
        <p className="ui-faint">That was the last open task on this deal. Plan the next step so the deal is not forgotten.</p>
        <NextStepForm
          today={list?.today ?? state.today.date}
          links={{ deal_id: planAfter.deal_id, company_id: planAfter.company_id, person_ids: planAfter.person_ids }}
          autoFocus
          onCancel={() => setPlanAfter(null)}
          onSaved={() => {
            setPlanAfter(null);
            void load();
          }}
        />
      </Modal>
    )}
    <TasksInbox
      list={list && pending.size ? { ...list, tasks: list.tasks.filter((t) => !pending.has(`task:${t.id}`)) } : list}
      done={done && pending.size ? { ...done, tasks: done.tasks.filter((t) => !pending.has(`task:${t.id}`)) } : done}
      error={error}
      errorCode={errorCode_}
      retry={() => void load()}
      me={state.me}
      today={list?.today ?? state.today.date}
      owner={owner}
      view={view}
      kinds={kinds}
      groupBy={(q.group as GroupBy) || "due"}
      search={q.q ?? ""}
      selected={q.task ?? ""}
      leaving={leaving}
      canWrite={state.can_write}
      setQuery={setQuery}
      onDone={(items, note) => void finish(items, note)}
      onReopen={(t) => void reopen(t)}
      onSnooze={(items, at, moveDue) => void snooze(items, at, moveDue)}
      onReschedule={(items, day) => void reschedule(items, day)}
      onUpdate={update}
      onUpdateStep={updateStep}
      onCreate={create}
      onDelete={remove}
      onReassign={(items, login) => void reassign(items, login)}
      onOpenRecord={openRecord}
    />
    </>
  );
}

// ---------------------------------------------------------------------------
// The inbox, drawn from its data and callbacks.

export interface TasksInboxProps {
  list: TaskList | null;
  done: TaskList | null;
  error: string | null;
  /** errorCode: the server's code for the failure, shown under the text. */
  errorCode?: string;
  retry: () => void;
  me: string;
  today: string;
  /** owner: a login, "me", or "" for everyone. */
  owner: string;
  view: "open" | "done";
  kinds: string[];
  groupBy: GroupBy;
  search: string;
  /** selected: the key of the selected item ("t:<id>" or "s:<deal id>"). */
  selected: string;
  leaving: ReadonlySet<string>;
  canWrite: boolean;
  setQuery: (patch: Record<string, string | undefined>) => void;
  onDone: (items: Item[], note?: string) => void;
  onReopen: (t: TaskView) => void;
  onSnooze: (items: Item[], at: Date, moveDue: boolean) => void;
  onReschedule: (items: Item[], day: string) => void;
  onUpdate: (t: TaskView, patch: ActivityInput) => Promise<void>;
  onUpdateStep: (s: NextStepView, patch: { next_step?: string; next_step_at?: string }) => Promise<void>;
  onCreate: (input: ActivityInput) => Promise<void>;
  onDelete: (t: TaskView) => void;
  onReassign: (items: Item[], login: string) => void;
  onOpenRecord: (it: Item) => void;
}

type Overlay =
  | { kind: "snooze"; items: Item[]; anchor: RefObject<HTMLElement | null> }
  | { kind: "reschedule"; items: Item[]; anchor: RefObject<HTMLElement | null> }
  | { kind: "outcome"; item: Item & { type: "task" }; anchor: RefObject<HTMLElement | null> }
  | null;

function matches(it: Item, q: string): boolean {
  if (!q) {
    return true;
  }
  const hay =
    it.type === "task"
      ? [it.task.subject, it.task.note, it.task.deal_title, it.task.company_name, ...it.task.people.map((p) => p.name)].join(" ")
      : [it.step.subject, it.step.deal_title, it.step.company_name].join(" ");
  return hay.toLowerCase().includes(q.toLowerCase());
}

export function TasksInbox(p: TasksInboxProps) {
  const { list, done, today } = p;
  const wide = useWide();
  const [selection, setSelection] = useState<ReadonlySet<string>>(new Set());
  const [overlay, setOverlay] = useState<Overlay>(null);
  const [composing, setComposing] = useState(false);
  const sales = useSalesMaybe();
  // "New task" from the palette or the Create menu arrives as ?new=1
  useEffect(() => {
    if (sales?.route.query.new && p.canWrite) {
      sales.setQuery({ new: undefined });
      setComposing(true);
    }
  }, [sales?.route.query.new]);
  const rowRefs = useRef(new Map<string, HTMLElement>());
  const listRef = useRef<HTMLDivElement>(null);

  const items = useMemo<Item[]>(() => {
    if (!list) {
      return [];
    }
    const tasks = list.tasks.map(taskItem);
    const steps = p.kinds.length === 0 ? list.next_steps.map(stepItem) : [];
    return [...tasks, ...steps].filter((it) => matches(it, p.search));
  }, [list, p.kinds.join(","), p.search]);

  const groups = useMemo(() => groupInbox(items, today, p.groupBy), [items, today, p.groupBy]);
  const doneToday = useMemo(() => (done?.tasks ?? []).filter((t) => t.done_at && localDay(new Date(t.done_at)) === today && matches(taskItem(t), p.search)), [done, today, p.search]);
  const [open, setOpen] = useState<Set<string> | null>(null);
  const openGroups = open ?? new Set([...defaultOpen(groups), "care"]);
  const toggleGroup = (id: string) => {
    const next = new Set(openGroups);
    if (next.has(id)) {
      next.delete(id);
    } else {
      next.add(id);
    }
    setOpen(next);
  };

  const visible = useMemo(() => groups.filter((g) => openGroups.has(g.id)).flatMap((g) => g.items), [groups, openGroups]);
  const visibleKeys = visible.map((i) => i.key);
  const doneItems = useMemo(() => (done?.tasks ?? []).filter((t) => matches(taskItem(t), p.search)), [done, p.search]);

  const byKey = useMemo(() => {
    const m = new Map<string, Item>();
    for (const it of items) {
      m.set(it.key, it);
    }
    for (const t of done?.tasks ?? []) {
      m.set(`t:${t.id}`, taskItem(t));
    }
    return m;
  }, [items, done]);
  const current = byKey.get(p.selected) ?? null;

  // Keep a selection on a wide screen: the first task of the queue.
  useEffect(() => {
    if (wide && p.view === "open" && !p.selected && visibleKeys[0]) {
      p.setQuery({ task: visibleKeys[0] });
    }
  }, [wide, p.view, p.selected, visibleKeys[0]]);

  const select = (key: string | null) => {
    p.setQuery({ task: key ?? undefined });
    if (key) {
      window.requestAnimationFrame?.(() => rowRefs.current.get(key)?.scrollIntoView?.({ block: "nearest" }));
    }
  };
  const move = (delta: 1 | -1) => {
    const keys = p.view === "done" ? doneItems.map((t) => `t:${t.id}`) : visibleKeys;
    if (keys.length === 0) {
      return;
    }
    const i = keys.indexOf(p.selected);
    const next = i < 0 ? keys[0] : keys[Math.max(0, Math.min(keys.length - 1, i + delta))];
    select(next);
    rowRefs.current.get(next)?.focus({ preventScroll: true });
  };

  // A deleted task leaves the list: focus goes to the next row (or the one
  // before), not to the page, and the panel follows it.
  const removeTask = (t: TaskView) => {
    const keys = p.view === "done" ? doneItems.map((x) => `t:${x.id}`) : visibleKeys;
    const i = keys.indexOf(`t:${t.id}`);
    const next = keys[i + 1] ?? keys[i - 1] ?? null;
    p.onDelete(t);
    if (next) {
      select(next);
    }
    window.requestAnimationFrame?.(() => (next ? rowRefs.current.get(next) : listRef.current)?.focus({ preventScroll: true }));
  };

  const targets = (): Item[] => {
    if (selection.size > 0) {
      return [...selection].map((k) => byKey.get(k)).filter((x): x is Item => !!x);
    }
    return current ? [current] : [];
  };
  const anchorOf = (it: Item | null): RefObject<HTMLElement | null> => ({ current: (it && rowRefs.current.get(it.key)) || listRef.current });

  const complete = (its: Item[], anchor?: RefObject<HTMLElement | null>) => {
    if (!p.canWrite || its.length === 0) {
      return;
    }
    const one = its[0];
    if (its.length === 1 && one.type === "task" && !one.task.done && needsOutcome(one.task.kind)) {
      setOverlay({ kind: "outcome", item: one, anchor: anchor ?? anchorOf(one) });
      return;
    }
    if (its.length === 1 && one.type === "task" && one.task.done) {
      p.onReopen(one.task);
      return;
    }
    const keys = visibleKeys.filter((k) => !its.some((i) => i.key === k));
    const after = nextKey(visibleKeys, its[its.length - 1].key);
    p.onDone(its);
    setSelection(new Set());
    if (after && keys.includes(after)) {
      select(after);
    }
  };

  const free = () => overlay === null && !composing;
  useCommands((): Command[] => {
    if (!p.canWrite || !targets().length) {
      return [];
    }
    const snoozeIt = () => {
      const its = targets();
      if (its.length) {
        setOverlay({ kind: "snooze", items: its, anchor: anchorOf(its[0]) });
      }
    };
    return [
      { id: "tasks:done", label: "Mark done", icon: "check", kind: "command", context: true, shortcut: "e", run: () => complete(targets()) },
      { id: "tasks:snooze", label: "Snooze…", icon: "clock", kind: "command", context: true, shortcut: "s", run: snoozeIt },
    ];
  });
  useShortcut("j", () => move(1), { label: "Next task", group: "Tasks", when: free });
  useShortcut("k", () => move(-1), { label: "Previous task", group: "Tasks", when: free });
  useShortcut("arrowdown", () => move(1), { label: "Next task", group: "Tasks", when: free, hidden: true });
  useShortcut("arrowup", () => move(-1), { label: "Previous task", group: "Tasks", when: free, hidden: true });
  useShortcut("e", () => complete(targets()), { label: "Mark done", group: "Tasks", when: free, enabled: p.canWrite });
  useShortcut("d", () => complete(targets()), { label: "Mark done (alternative key)", group: "Tasks", when: free, enabled: p.canWrite });
  useShortcut(
    "s",
    () => {
      const its = targets();
      if (its.length) {
        setOverlay({ kind: "snooze", items: its, anchor: anchorOf(its[0]) });
      }
    },
    { label: "Snooze", group: "Tasks", when: free, enabled: p.canWrite },
  );
  useShortcut(
    "h",
    () => {
      const its = targets();
      if (its.length) {
        setOverlay({ kind: "snooze", items: its, anchor: anchorOf(its[0]) });
      }
    },
    { label: "Snooze (alternative key)", group: "Tasks", when: free, enabled: p.canWrite },
  );
  useShortcut(
    "r",
    () => {
      const its = targets();
      if (its.length) {
        setOverlay({ kind: "reschedule", items: its, anchor: anchorOf(its[0]) });
      }
    },
    { label: "Reschedule", group: "Tasks", when: free, enabled: p.canWrite },
  );
  useShortcut("enter", () => current && p.onOpenRecord(current), { label: "Open the record", group: "Tasks", when: free });
  useShortcut(
    "x",
    () => {
      if (!current) {
        return;
      }
      const next = new Set(selection);
      if (next.has(current.key)) {
        next.delete(current.key);
      } else {
        next.add(current.key);
      }
      setSelection(next);
    },
    { label: "Select the task", group: "Tasks", when: free, enabled: p.canWrite },
  );
  useShortcut("escape", () => setSelection(new Set()), { label: "Clear the selection", group: "Tasks", enabled: selection.size > 0, hidden: true });
  useShortcutDocs("Tasks", [{ keys: "mod+z", label: "Undo the last done or snooze" }]);

  const counts = { open: list ? list.tasks.length + list.next_steps.length : 0, done: done?.total ?? 0 };
  const owners = withSeats([p.me, ...(list?.owners ?? [])]);

  const toolbar = (
    <div className="crm-toolbar" role="toolbar" aria-label="Task filters">
      <Tabs
        label="Open or done"
        idBase="crm-tasks-view"
        value={p.view}
        onChange={(v) => p.setQuery({ view: v === "done" ? "done" : undefined, task: undefined })}
        items={[
          { id: "open", label: "To do", count: list ? counts.open : undefined },
          { id: "done", label: "Done", count: done ? counts.done : undefined },
        ]}
      />
      <span className="ui-toolbar-gap" />
      <div className="ui-seg crm-seg" role="group" aria-label="Whose tasks">
        <button type="button" className={p.owner !== "" ? "ui-seg-on" : ""} aria-pressed={p.owner !== ""} onClick={() => p.setQuery({ owner: undefined, task: undefined })}>
          Mine
        </button>
        <button type="button" className={p.owner === "" ? "ui-seg-on" : ""} aria-pressed={p.owner === ""} onClick={() => p.setQuery({ owner: "all", task: undefined })}>
          Everyone
        </button>
      </div>
      <MenuButton
        label="Types"
        className="ui-btn ui-btn-ghost"
        items={[
          { id: "all", label: "All types", checked: p.kinds.length === 0, run: () => p.setQuery({ kind: undefined }) },
          { id: "sep", label: "", divider: true },
          ...ACTIVITY_KINDS.map<MenuItem>((k) => ({
            id: k,
            label: KIND_NAME[k],
            icon: KIND_ICON[k],
            checked: p.kinds.includes(k),
            run: () => {
              const next = p.kinds.includes(k) ? p.kinds.filter((x) => x !== k) : [...p.kinds, k];
              p.setQuery({ kind: next.length ? next.join(",") : undefined });
            },
          })),
        ]}
      >
        <Icon name="filter" size={14} />
        {p.kinds.length === 0 ? "All types" : p.kinds.map((k) => KIND_NAME[k as ActivityKind] ?? k).join(", ")}
      </MenuButton>
      {p.view === "open" && (
        <MenuButton
          label="Group"
          className="ui-btn ui-btn-ghost"
          items={(Object.keys(GROUP_LABEL) as GroupBy[]).map((g) => ({ id: g, label: GROUP_LABEL[g], checked: p.groupBy === g, run: () => p.setQuery({ group: g === "due" ? undefined : g }) }))}
        >
          <Icon name="group" size={14} />
          {GROUP_LABEL[p.groupBy]}
        </MenuButton>
      )}
      <label className="crm-search">
        <Icon name="search" size={14} />
        <span className="ui-visually-hidden">Search tasks</span>
        <input className="ui-input-bare" type="search" placeholder="Search" value={p.search} onChange={(e) => p.setQuery({ q: e.target.value || undefined })} />
      </label>
      {p.canWrite && (
        <Tooltip label="New task" shortcut="c t">
          <button type="button" className="ui-btn ui-btn-primary" onClick={() => setComposing(true)}>
            <Icon name="plus" size={14} />
            Task
          </button>
        </Tooltip>
      )}
    </div>
  );

  const doneTodayGroup =
    doneToday.length > 0 ? (
      <section className="crm-group" aria-label="Done today">
            <h3 className="crm-group-head">
              <button type="button" aria-expanded={openGroups.has("done")} onClick={() => toggleGroup("done")}>
                <Icon name={openGroups.has("done") ? "chevron-down" : "chevron-right"} size={14} />
                Done today
                <span className="crm-group-count ui-tnum">{doneToday.length}</span>
              </button>
            </h3>
            {openGroups.has("done") && (
              <div role="list">
                {doneToday.map((t) => (
                  <TaskRow
                    key={t.id}
                    it={taskItem(t)}
                    today={today}
                    me={p.me}
                    everyone={p.owner === ""}
                    selected={p.selected === `t:${t.id}`}
                    checked={false}
                    leaving={false}
                    canWrite={p.canWrite}
                    refCb={(el) => (el ? rowRefs.current.set(`t:${t.id}`, el) : rowRefs.current.delete(`t:${t.id}`))}
                    onSelect={() => select(`t:${t.id}`)}
                    onCheck={() => p.onReopen(t)}
                    onToggleSelect={() => undefined}
                    onSnooze={() => undefined}
                  />
                ))}
              </div>
            )}
          </section>
    ) : null;

  const care = p.view === "open" && !p.search ? (list?.care ?? []) : [];
  const careGroup =
    care.length > 0 ? (
      <CareGroup
        care={care}
        today={today}
        everyone={p.owner === ""}
        open={openGroups.has("care")}
        onToggle={() => toggleGroup("care")}
        canWrite={p.canWrite}
        onOpenDeal={(id) => p.onOpenRecord({ type: "step", key: `s:${id}`, step: { deal_id: id, deal_title: "", subject: "", overdue: false } })}
        onPlanned={p.retry}
      />
    ) : null;

  let body: ReactNode;
  if (p.error && !list) {
    body = <ErrorState text={`The tasks could not be loaded. ${p.error}`} code={p.errorCode} onRetry={p.retry} />;
  } else if (!list || !done) {
    body = <Skeleton shape="row" count={10} columns={3} />;
  } else if (p.view === "done") {
    body =
      doneItems.length === 0 ? (
        <EmptyState icon="check" text={p.search ? "No done task matches the search." : "Nothing has been marked done yet."} />
      ) : (
        <div className="crm-group" role="list" aria-label="Done">
          {doneItems.map((t) => (
            <TaskRow
              key={t.id}
              it={taskItem(t)}
              today={today}
              me={p.me}
              everyone={p.owner === ""}
              selected={p.selected === `t:${t.id}`}
              checked={false}
              leaving={false}
              canWrite={p.canWrite}
              refCb={(el) => (el ? rowRefs.current.set(`t:${t.id}`, el) : rowRefs.current.delete(`t:${t.id}`))}
              onSelect={() => select(`t:${t.id}`)}
              onCheck={() => p.onReopen(t)}
              onToggleSelect={() => undefined}
              onSnooze={() => undefined}
            />
          ))}
          {done.total > doneItems.length && !p.search && <p className="crm-more ui-faint">The latest {doneItems.length} of {done.total} done tasks are shown.</p>}
        </div>
      );
  } else if (items.length === 0) {
    const next = [...(list?.tasks ?? [])].find((t) => t.show_on && t.show_on > today);
    body = (
      <EmptyState
        icon="task"
        text={
          p.search || p.kinds.length
            ? "No task matches the filters."
            : next
              ? `Nothing due. The next task is ${relativeDue(next.show_on, next.due_time, today).toLowerCase()}: ${next.subject}.`
              : "Nothing due, and no task is planned."
        }
        primary={
          p.search || p.kinds.length
            ? { label: "Clear filters", run: () => p.setQuery({ q: undefined, kind: undefined }) }
            : p.canWrite
              ? { label: "New task", run: () => setComposing(true) }
              : undefined
        }
      />
    );
    if (doneToday.length > 0 || careGroup) {
      body = (
        <>
          {body}
          {careGroup}
          {doneTodayGroup}
        </>
      );
    }
  } else {
    // The deals to plan come right after what is due today.
    const careAfter = groups.some((g) => g.id === "today") ? "today" : groups.some((g) => g.id === "overdue") ? "overdue" : null;
    body = (
      <>
        {careAfter === null && careGroup}
        {groups.map((g) => {
          const isOpen = openGroups.has(g.id);
          return (
            <Fragment key={g.id}>
            <section className="crm-group" aria-label={g.label}>
              <h3 className="crm-group-head">
                <button type="button" aria-expanded={isOpen} onClick={() => toggleGroup(g.id)} className={g.tone === "danger" ? "ui-danger-text" : undefined}>
                  <Icon name={isOpen ? "chevron-down" : "chevron-right"} size={14} />
                  {g.label}
                  <span className="crm-group-count ui-tnum">{g.items.length}</span>
                </button>
              </h3>
              {isOpen && (
                <div role="list">
                  {g.items.map((it) => (
                    <TaskRow
                      key={it.key}
                      it={it}
                      today={today}
                      me={p.me}
                      everyone={p.owner === ""}
                      selected={p.selected === it.key}
                      checked={selection.has(it.key)}
                      leaving={p.leaving.has(it.key)}
                      canWrite={p.canWrite}
                      refCb={(el) => (el ? rowRefs.current.set(it.key, el) : rowRefs.current.delete(it.key))}
                      onSelect={() => select(it.key)}
                      onCheck={() => complete([it])}
                      onToggleSelect={() => {
                        const next = new Set(selection);
                        if (next.has(it.key)) {
                          next.delete(it.key);
                        } else {
                          next.add(it.key);
                        }
                        setSelection(next);
                      }}
                      onSnooze={(anchor) => setOverlay({ kind: "snooze", items: [it], anchor })}
                    />
                  ))}
                </div>
              )}
            </section>
            {careAfter === g.id && careGroup}
            </Fragment>
          );
        })}
        {doneTodayGroup}
      </>
    );
  }

  const pane = current ? (
    <ItemPane
      key={`${current.key}:${current.type === "task" ? `${current.task.updated_at ?? ""}:${current.task.done ? 1 : 0}` : (current.step.due ?? "")}`}
      it={current}
      today={today}
      owners={owners}
      canWrite={p.canWrite}
      onDone={(anchor) => complete([current], anchor)}
      onSnooze={(anchor) => setOverlay({ kind: "snooze", items: [current], anchor })}
      onUpdate={p.onUpdate}
      onUpdateStep={p.onUpdateStep}
      onDelete={removeTask}
      onOpenRecord={() => p.onOpenRecord(current)}
    />
  ) : null;

  return (
    <div className={`crm-tasks${wide ? " crm-tasks-wide" : ""}`} data-fb="crm.tasks">
      <div className="crm-tasks-list">
        {toolbar}
        {composing && (
          <NewTask
            today={today}
            me={p.me}
            owners={owners}
            onCancel={() => setComposing(false)}
            onCreate={async (input) => {
              await p.onCreate(input);
              setComposing(false);
            }}
          />
        )}
        {selection.size > 0 && (
          <BulkBar
            count={selection.size}
            total={visibleKeys.length}
            noun={["task", "tasks"]}
            onClear={() => setSelection(new Set())}
            onRun={(a) => a.run([...selection])}
            actions={[
              { id: "done", label: "Done", icon: "check", run: () => complete(targets()) },
              { id: "snooze", label: "Snooze", icon: "snooze", run: () => setOverlay({ kind: "snooze", items: targets(), anchor: { current: listRef.current } }) },
              { id: "reschedule", label: "Reschedule", icon: "calendar", run: () => setOverlay({ kind: "reschedule", items: targets(), anchor: { current: listRef.current } }) },
              ...owners.map((o) => ({
                id: `owner:${o}`,
                label: `Assign to ${userName(o)}`,
                icon: "person" as IconName,
                run: () => {
                  p.onReassign(targets(), o);
                  setSelection(new Set());
                },
              })),
            ]}
          />
        )}
        <div ref={listRef} className="crm-tasks-scroll" aria-busy={!list}>
          {p.error && list && <p className="crm-inline-error ui-danger-text" role="alert">The list could not be refreshed. {p.error} <button type="button" className="ui-link-btn" onClick={p.retry}>Retry</button></p>}
          {body}
        </div>
      </div>
      {wide ? (
        <div className="crm-tasks-pane">{pane ?? <EmptyState icon="task" text={p.view === "done" ? "Choose a done task to see it." : "Choose a task to see it with its record."} />}</div>
      ) : (
        pane &&
        current && (
          <PeekPaneNarrow title={itemSubject(current)} onClose={() => p.setQuery({ task: undefined })}>
            {pane}
          </PeekPaneNarrow>
        )
      )}
      {overlay?.kind === "snooze" && (
        <SnoozeMenu
          anchor={overlay.anchor}
          today={today}
          count={overlay.items.length}
          hasDue={overlay.items.some((i) => i.type === "task" && !!i.task.due)}
          onClose={() => setOverlay(null)}
          onPick={(at, moveDue) => {
            const its = overlay.items;
            setOverlay(null);
            const after = nextKey(visibleKeys, its[its.length - 1].key);
            p.onSnooze(its, at, moveDue);
            setSelection(new Set());
            if (after) {
              select(after);
            }
          }}
        />
      )}
      {overlay?.kind === "reschedule" && (
        <Popover open onClose={() => setOverlay(null)} anchor={overlay.anchor} label="Reschedule" width={280} className="ui-date-pop">
          <DateCalendar
            value={itemDay(overlay.items[0]) ?? null}
            today={today}
            label="New due date"
            onClose={() => setOverlay(null)}
            onPick={(d) => {
              const its = overlay.items;
              setOverlay(null);
              if (d) {
                p.onReschedule(its, d);
                setSelection(new Set());
              }
            }}
          />
        </Popover>
      )}
      {overlay?.kind === "outcome" && (
        <OutcomeForm
          anchor={overlay.anchor}
          task={overlay.item.task}
          onClose={() => setOverlay(null)}
          onSubmit={(note) => {
            const it = overlay.item;
            setOverlay(null);
            const after = nextKey(visibleKeys, it.key);
            p.onDone([it], note);
            if (after) {
              select(after);
            }
          }}
        />
      )}
    </div>
  );
}

function PeekPaneNarrow({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  useShortcut("escape", onClose, { label: "Close the task", group: "Tasks", allowInInput: false });
  return (
    <aside className="crm-tasks-drawer" role="dialog" aria-modal="false" aria-label={title}>
      <div className="crm-drawer-head">
        <IconButton icon="x" label="Close" shortcut="escape" onClick={onClose} />
      </div>
      {children}
    </aside>
  );
}

// ---------------------------------------------------------------------------
// A row of the queue.

function TaskRow({
  it,
  today,
  me,
  everyone,
  selected,
  checked,
  leaving,
  canWrite,
  refCb,
  onSelect,
  onCheck,
  onToggleSelect,
  onSnooze,
}: {
  it: Item;
  today: string;
  me: string;
  everyone: boolean;
  selected: boolean;
  checked: boolean;
  leaving: boolean;
  canWrite: boolean;
  refCb: (el: HTMLElement | null) => void;
  onSelect: () => void;
  onCheck: () => void;
  onToggleSelect: () => void;
  onSnooze: (anchor: RefObject<HTMLElement | null>) => void;
}) {
  const snoozeRef = useRef<HTMLButtonElement>(null);
  const isTask = it.type === "task";
  const t = isTask ? it.task : null;
  const s = !isTask ? it.step : null;
  const done = !!t?.done;
  const day = itemDay(it);
  const overdue = !done && !!day && day < today;
  const owner = itemOwner(it);
  const subject = itemSubject(it);
  const due = done && t?.done_at ? `Done ${relativeDue(localDay(new Date(t.done_at)), undefined, today).toLowerCase()}` : relativeDue(day, t?.due_time, today);
  return (
    <div
      ref={refCb}
      role="listitem"
      tabIndex={selected ? 0 : -1}
      className={`crm-row${selected ? " crm-row-on" : ""}${checked ? " crm-row-checked" : ""}${leaving || done ? " crm-row-done" : ""}${leaving ? " crm-row-leaving" : ""}`}
      aria-current={selected ? "true" : undefined}
      onClick={(e) => {
        if (e.shiftKey || e.metaKey || e.ctrlKey) {
          onToggleSelect();
        } else {
          onSelect();
        }
      }}
      onFocus={() => !selected && onSelect()}
    >
      {canWrite ? (
        <button
          type="button"
          className={`crm-check${done || leaving ? " crm-check-on" : ""}`}
          role="checkbox"
          aria-checked={done || leaving}
          aria-label={done ? `Open "${subject}" again` : `Mark "${subject}" done`}
          onClick={(e) => {
            e.stopPropagation();
            onCheck();
          }}
        >
          {(done || leaving) && <Icon name="check" size={12} />}
        </button>
      ) : (
        <span className="crm-check-ph" />
      )}
      {t?.kind === "task" ? <span className="crm-row-icon" /> : <Icon name={t ? KIND_ICON[t.kind] : "deal"} size={16} className="crm-row-icon" label={t ? KIND_NAME[t.kind] : "Deal next step"} />}
      <div className="crm-row-main">
        <span className="crm-row-subject" title={subject}>
          {subject}
        </span>
        <span className="crm-row-links">
          {t?.deal_title && (
            <Chip icon="deal" title={`Deal: ${t.deal_title}`}>
              {t.deal_title}
            </Chip>
          )}
          {t?.company_name && (!t.deal_title || t.company_name !== t.deal_title) && (
            <Chip icon="company" title={`Company: ${t.company_name}`}>
              {t.company_name}
            </Chip>
          )}
          {t?.people.slice(0, 2).map((pp) => (
            <Chip key={pp.id} icon="person" title={`Person: ${pp.name}`}>
              {pp.name}
            </Chip>
          ))}
          {s && (
            <>
              <Chip icon="deal" title={`Deal: ${s.deal_title}`}>
                {s.deal_title}
              </Chip>
              <span className="ui-faint">next step{s.stage_name ? ` · ${s.stage_name}` : ""}</span>
            </>
          )}
        </span>
      </div>
      <span className={`crm-row-due ui-tnum${overdue ? " ui-danger-text" : ""}`} title={day ? (t?.due_time ? withZone(`${formatDate(day, today)}, ${formatClock(t.due_time)}`) : formatDate(day, today)) : undefined}>
        {t?.snoozed_until && !done && <Icon name="snooze" size={12} label="Snoozed" />}
        {due}
      </span>
      {everyone && owner && owner !== me ? <Avatar name={userName(owner)} size={20} title={userName(owner)} /> : <span className="crm-avatar-ph" />}
      {canWrite && !done && (
        <button
          ref={snoozeRef}
          type="button"
          className="ui-icon-btn crm-row-snooze"
          aria-label={`Snooze "${subject}"`}
          title="Snooze (S)"
          onClick={(e) => {
            e.stopPropagation();
            onSnooze(snoozeRef);
          }}
        >
          <Icon name="snooze" size={14} />
        </button>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Snooze: each choice with the date and time it lands on.

function SnoozeMenu({
  anchor,
  today,
  count,
  hasDue,
  onClose,
  onPick,
}: {
  anchor: RefObject<HTMLElement | null>;
  today: string;
  count: number;
  hasDue: boolean;
  onClose: () => void;
  onPick: (at: Date, moveDue: boolean) => void;
}) {
  const now = new Date();
  const choices = snoozeChoices(now);
  const [moveDue, setMoveDue] = useState(false);
  const [picking, setPicking] = useState(false);
  const [active, setActive] = useState(0);
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  useEffect(() => {
    refs.current[0]?.focus();
  }, []);
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const n = choices.length + 1;
      const next = (active + (e.key === "ArrowDown" ? 1 : n - 1)) % n;
      setActive(next);
      refs.current[next]?.focus();
    }
  };
  return (
    <Popover open onClose={onClose} anchor={anchor} label={count > 1 ? `Snooze ${count} tasks` : "Snooze"} width={picking ? 280 : 300} className="crm-snooze" autoFocus={false}>
      {picking ? (
        <DateCalendar
          value={null}
          today={today}
          label="Snooze until"
          onClose={() => setPicking(false)}
          onPick={(d) => {
            if (d) {
              const [y, m, dd] = d.split("-").map(Number);
              onPick(new Date(y, m - 1, dd, 9, 0, 0, 0), moveDue);
            }
          }}
        />
      ) : (
        <div role="menu" aria-label="Snooze until" onKeyDown={onKey}>
          <div className="ui-menu-label">Snooze until</div>
          {choices.map((c, i) => (
            <button
              key={c.id}
              ref={(el) => {
                refs.current[i] = el;
              }}
              type="button"
              role="menuitem"
              className={`ui-menu-item${active === i ? " ui-menu-active" : ""}`}
              onClick={() => onPick(c.at, moveDue)}
              onFocus={() => setActive(i)}
            >
              <span>{c.label}</span>
              <span className="ui-menu-hint ui-tnum">{c.when}</span>
            </button>
          ))}
          <button
            ref={(el) => {
              refs.current[choices.length] = el;
            }}
            type="button"
            role="menuitem"
            className={`ui-menu-item${active === choices.length ? " ui-menu-active" : ""}`}
            onClick={() => setPicking(true)}
            onFocus={() => setActive(choices.length)}
          >
            <span>Pick a date…</span>
            <span className="ui-menu-hint">09:00</span>
          </button>
          {hasDue && (
            <label className="crm-snooze-due">
              <input type="checkbox" checked={moveDue} onChange={(e) => setMoveDue(e.target.checked)} />
              Move the due date too
            </label>
          )}
        </div>
      )}
    </Popover>
  );
}

// ---------------------------------------------------------------------------
// A finished call or meeting: what came of it.

function OutcomeForm({ anchor, task, onClose, onSubmit }: { anchor: RefObject<HTMLElement | null>; task: TaskView; onClose: () => void; onSubmit: (note: string) => void }) {
  const options = task.kind === "call" ? CALL_OUTCOMES : MEETING_OUTCOMES;
  const [outcome, setOutcome] = useState(options[0]);
  const [text, setText] = useState("");
  const area = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    area.current?.focus();
  }, []);
  const submit = () => onSubmit(outcomeNote(outcome, text));
  return (
    <Popover open onClose={onClose} anchor={anchor} label={`How did the ${KIND_NAME[task.kind].toLowerCase()} go?`} width={360} className="crm-outcome" autoFocus={false}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <div className="crm-outcome-title">How did the {KIND_NAME[task.kind].toLowerCase()} go?</div>
        <div className="ui-chips" role="radiogroup" aria-label="Outcome">
          {options.map((o) => (
            <button key={o} type="button" role="radio" aria-checked={outcome === o} className={`ui-pill${outcome === o ? " ui-pill-on" : ""}`} onClick={() => setOutcome(o)}>
              {o}
            </button>
          ))}
        </div>
        <label className="crm-field">
          <span className="crm-label">A short note</span>
          <textarea
            ref={area}
            className="ui-input crm-textarea"
            rows={3}
            value={text}
            placeholder="What was agreed, what happens next"
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                e.preventDefault();
                submit();
              }
            }}
          />
        </label>
        <div className="crm-form-actions">
          <button type="button" className="ui-btn ui-btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="ui-btn ui-btn-primary">
            Mark done <Kbd keys="mod+enter" />
          </button>
        </div>
      </form>
    </Popover>
  );
}

// ---------------------------------------------------------------------------
// The new task line: plain words ("call Anna tomorrow 15:00"), its kind,
// day, time and owner, and the deal, company and people it belongs to.

interface LinkRef {
  kind: "deal" | "company" | "person";
  id: string;
  name: string;
  companyId?: string;
}

const PARSED_KIND: Record<string, ActivityKind> = { call: "call", mail: "email", meeting: "meeting", linkedin: "task" };

export function NewTask({ today, me, owners, onCancel, onCreate }: { today: string; me: string; owners: string[]; onCancel: () => void; onCreate: (input: ActivityInput) => Promise<void> }) {
  const [text, setText] = useState("");
  const [kind, setKind] = useState<ActivityKind | null>(null);
  const [due, setDue] = useState<string | null>(null);
  const [time, setTime] = useState("");
  const [owner, setOwner] = useState(me);
  const [links, setLinks] = useState<LinkRef[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    input.current?.focus();
  }, []);
  const parsed = parseTaskLine(text, today);
  const effKind: ActivityKind = kind ?? (parsed.kind ? PARSED_KIND[parsed.kind] : "task");
  const effDue = due ?? parsed.due ?? null;
  const effTime = time || parsed.time || "";
  const subject = parsed.subject || text.trim();

  const submit = async () => {
    if (!subject) {
      setError("Write what to do.");
      input.current?.focus();
      return;
    }
    if (effTime && !effDue) {
      setError("A time needs a day.");
      return;
    }
    const deal = links.find((l) => l.kind === "deal");
    const company = links.find((l) => l.kind === "company");
    const people = links.filter((l) => l.kind === "person").map((l) => l.id);
    setBusy(true);
    setError(null);
    try {
      await onCreate({
        kind: effKind,
        subject: subject.charAt(0).toUpperCase() + subject.slice(1),
        ...(effDue ? { due: effDue } : {}),
        ...(effTime ? { due_time: effTime } : {}),
        owner,
        ...(deal ? { deal_id: deal.id } : {}),
        ...(company ? { company_id: company.id } : {}),
        ...(people.length ? { person_ids: people } : {}),
      });
    } catch (e) {
      setError(`The task was not added: ${errText(e)}`);
      setBusy(false);
    }
  };

  return (
    <form
      className="crm-newtask"
      aria-label="New task"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation();
          onCancel();
        }
      }}
    >
      <div className="crm-newtask-line">
        <Icon name={KIND_ICON[effKind]} size={16} className="crm-row-icon" />
        <input
          ref={input}
          className="ui-input-bare crm-newtask-input"
          aria-label="What to do"
          placeholder="What to do: “call Anna tomorrow 15:00”"
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            setError(null);
          }}
        />
      </div>
      {parsed.parts.length > 0 && (
        <div className="ui-chips crm-newtask-parsed" aria-label="Read from the text">
          {parsed.parts.map((pt) => (
            <Chip key={pt.kind} hue="blue" icon={pt.kind === "type" ? KIND_ICON[effKind] : pt.kind === "time" ? "clock" : "calendar"}>
              {pt.kind === "due" && effDue ? formatDate(effDue, today) : pt.kind === "type" ? KIND_NAME[effKind] : pt.text}
            </Chip>
          ))}
        </div>
      )}
      <div className="crm-newtask-fields">
        <Select label="Type" value={effKind} onChange={(v) => setKind((v as ActivityKind) || null)} options={ACTIVITY_KINDS.map((k) => ({ value: k, label: KIND_NAME[k] }))} />
        <DatePicker label="Due" value={effDue} onChange={setDue} today={today} placeholder="No date" />
        <label className="crm-time">
          <Icon name="clock" size={14} />
          <span className="ui-visually-hidden">Time, {zoneName()}</span>
          <input className="ui-input-bare ui-tnum" type="time" value={effTime} onChange={(e) => setTime(e.target.value)} />
          {effTime && <span className="ui-faint">{zoneName()}</span>}
        </label>
        <Select label="Owner" value={owner} onChange={(v) => setOwner(v || me)} options={ownerOptions(owners, me)} />
        <LinkPicker
          links={links}
          onAdd={(l) => setLinks((ls) => (l.kind !== "person" ? [...ls.filter((x) => x.kind !== l.kind), l] : ls.some((x) => x.id === l.id) ? ls : [...ls, l]))}
        />
      </div>
      {links.length > 0 && (
        <div className="ui-chips crm-newtask-links">
          {links.map((l) => (
            <Chip key={`${l.kind}:${l.id}`} icon={l.kind} onRemove={() => setLinks((ls) => ls.filter((x) => x !== l))} removeLabel={`Unlink ${l.name}`}>
              {l.name}
            </Chip>
          ))}
        </div>
      )}
      {error && (
        <p className="ui-field-error" role="alert">
          {error}
        </p>
      )}
      <div className="crm-form-actions">
        <button type="button" className="ui-btn ui-btn-ghost" onClick={onCancel}>
          Cancel
        </button>
        <button type="submit" className="ui-btn ui-btn-primary" disabled={busy}>
          {busy ? <Icon name="spinner" size={14} /> : <Icon name="plus" size={14} />}
          Add task
        </button>
      </div>
    </form>
  );
}

/** LinkPicker: one search over the deals (asked from the server), the
 *  companies and the people (already loaded for the Dream 100 screens). */
function LinkPicker({ links, onAdd }: { links: LinkRef[]; onAdd: (l: LinkRef) => void }) {
  const { companies, people } = useSales();
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [deals, setDeals] = useState<DealView[]>([]);
  const [active, setActive] = useState(0);
  useEffect(() => {
    if (!open || q.trim().length < 2) {
      setDeals([]);
      return;
    }
    let live = true;
    const t = window.setTimeout(() => {
      crmApi
        .deals({ q: q.trim(), limit: 6 })
        .then((d) => live && setDeals(d))
        .catch(() => live && setDeals([]));
    }, 150);
    return () => {
      live = false;
      window.clearTimeout(t);
    };
  }, [open, q]);
  const needle = q.trim().toLowerCase();
  const results: LinkRef[] = needle.length < 2 ? [] : [
    ...deals.map((d) => ({ kind: "deal" as const, id: d.id, name: d.title, companyId: d.company_id })),
    ...[...companies.values()].filter((c) => c.name.toLowerCase().includes(needle)).slice(0, 6).map((c) => ({ kind: "company" as const, id: c.id, name: c.name })),
    ...[...people.values()].filter((pp) => pp.name.toLowerCase().includes(needle)).slice(0, 6).map((pp) => ({ kind: "person" as const, id: pp.id, name: pp.name, companyId: pp.company_id ?? undefined })),
  ].filter((r) => !links.some((l) => l.kind === r.kind && l.id === r.id));
  const pick = (r: LinkRef) => {
    onAdd(r);
    setQ("");
    setOpen(false);
  };
  return (
    <>
      <button ref={ref} type="button" className="ui-btn ui-btn-ghost" aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <Icon name="link" size={14} />
        Link to a deal, company or person
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} label="Link the task" width={360}>
        <div className="ui-optlist">
          <div className="ui-optlist-search">
            <Icon name="search" size={14} />
            <input
              className="ui-input-bare"
              role="combobox"
              aria-expanded={results.length > 0}
              aria-controls="crm-link-results"
              aria-label="Search deals, companies and people"
              placeholder="Search deals, companies and people"
              value={q}
              autoFocus
              onChange={(e) => {
                setQ(e.target.value);
                setActive(0);
              }}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown") {
                  e.preventDefault();
                  setActive((a) => Math.min(results.length - 1, a + 1));
                } else if (e.key === "ArrowUp") {
                  e.preventDefault();
                  setActive((a) => Math.max(0, a - 1));
                } else if (e.key === "Enter" && results[active]) {
                  e.preventDefault();
                  pick(results[active]);
                }
              }}
            />
          </div>
          <div id="crm-link-results" role="listbox" className="ui-optlist-items" aria-label="Records">
            {needle.length < 2 && <div className="ui-opt-none">Type two letters of a name.</div>}
            {needle.length >= 2 && results.length === 0 && <div className="ui-opt-none">Nothing found.</div>}
            {results.map((r, i) => (
              <div
                key={`${r.kind}:${r.id}`}
                role="option"
                aria-selected={i === active}
                className={`ui-opt${i === active ? " ui-opt-active" : ""}`}
                onMouseEnter={() => setActive(i)}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => pick(r)}
              >
                <Icon name={r.kind} size={14} />
                <span className="ui-ellipsis">{r.name}</span>
                <span className="ui-faint crm-opt-kind">{r.kind}</span>
              </div>
            ))}
          </div>
        </div>
      </Popover>
    </>
  );
}

// ---------------------------------------------------------------------------
// The right pane: the selected task or next step, and its record.

function ItemPane({
  it,
  today,
  owners,
  canWrite,
  onDone,
  onSnooze,
  onUpdate,
  onUpdateStep,
  onDelete,
  onOpenRecord,
}: {
  it: Item;
  today: string;
  owners: string[];
  canWrite: boolean;
  onDone: (anchor: RefObject<HTMLElement | null>) => void;
  onSnooze: (anchor: RefObject<HTMLElement | null>) => void;
  onUpdate: (t: TaskView, patch: ActivityInput) => Promise<void>;
  onUpdateStep: (s: NextStepView, patch: { next_step?: string; next_step_at?: string }) => Promise<void>;
  onDelete: (t: TaskView) => void;
  onOpenRecord: () => void;
}) {
  const doneRef = useRef<HTMLButtonElement>(null);
  const snoozeRef = useRef<HTMLButtonElement>(null);
  const record = itemRecord(it);
  const t = it.type === "task" ? it.task : null;
  const s = it.type === "step" ? it.step : null;
  const subject = itemSubject(it);
  const [draft, setDraft] = useState(subject);
  const [note, setNote] = useState(t?.note ?? "");
  const saveSubject = () => {
    const v = draft.trim();
    if (!v || v === subject) {
      setDraft(subject);
      return;
    }
    if (t) {
      void onUpdate(t, { subject: v }).catch(() => setDraft(subject));
    } else if (s) {
      void onUpdateStep(s, { next_step: v }).catch(() => setDraft(subject));
    }
  };
  const day = itemDay(it);
  const overdue = !t?.done && !!day && day < today;

  return (
    <div className="crm-pane">
      <div className="crm-pane-kind ui-faint">
        <Icon name={t ? KIND_ICON[t.kind] : "deal"} size={14} />
        {t ? KIND_NAME[t.kind] : "Next step of a deal"}
        {t?.done && t.done_at && <span> · done {formatDate(localDay(new Date(t.done_at)), today)}</span>}
      </div>
      {canWrite ? (
        <input
          className="crm-pane-title ui-input-bare"
          aria-label="Subject"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onBlur={saveSubject}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              (e.target as HTMLInputElement).blur();
            } else if (e.key === "Escape") {
              setDraft(subject);
              (e.target as HTMLInputElement).blur();
            }
          }}
        />
      ) : (
        <h2 className="crm-pane-title">{subject}</h2>
      )}
      <div className="crm-pane-actions">
        {canWrite && (
          <Tooltip label={t?.done ? "Open again" : "Mark done"} shortcut="e">
            <button ref={doneRef} type="button" className={`ui-btn${t?.done ? "" : " ui-btn-primary"}`} onClick={() => onDone(doneRef)}>
              <Icon name={t?.done ? "undo" : "check"} size={14} />
              {t?.done ? "Open again" : "Done"}
            </button>
          </Tooltip>
        )}
        {canWrite && !t?.done && (
          <Tooltip label="Snooze" shortcut="s">
            <button ref={snoozeRef} type="button" className="ui-btn" onClick={() => onSnooze(snoozeRef)}>
              <Icon name="snooze" size={14} />
              Snooze
            </button>
          </Tooltip>
        )}
        {record && (
          <Tooltip label={`Open ${record.name}`} shortcut="enter">
            <button type="button" className="ui-btn ui-btn-ghost" onClick={onOpenRecord}>
              <Icon name="external" size={14} />
              Open {record.kind}
            </button>
          </Tooltip>
        )}
        <span className="ui-toolbar-gap" />
        {canWrite && t && <IconButton icon="trash" label="Delete the task" onClick={() => onDelete(t)} />}
      </div>
      <dl className="crm-facts">
        <dt>Due</dt>
        <dd>
          {canWrite && !t?.done ? (
            <DatePicker
              label="Due"
              value={day && !t?.snoozed_until ? day : (t?.due ?? s?.due ?? null)}
              today={today}
              danger={overdue}
              placeholder="No date"
              onChange={(d) => (t ? void onUpdate(t, { due: d ?? "", ...(d ? {} : { due_time: "" }) }).catch(() => undefined) : s && void onUpdateStep(s, { next_step_at: d ?? "" }).catch(() => undefined))}
            />
          ) : (
            <span className={overdue ? "ui-danger-text" : undefined}>{relativeDue(t?.due ?? s?.due, t?.due_time, today)}</span>
          )}
          {t && canWrite && !t.done && (
            <label className="crm-time">
              <Icon name="clock" size={14} />
              <span className="ui-visually-hidden">Time, {zoneName()}</span>
              <input
                className="ui-input-bare ui-tnum"
                type="time"
                defaultValue={t.due_time ?? ""}
                disabled={!t.due}
                onBlur={(e) => e.target.value !== (t.due_time ?? "") && void onUpdate(t, { due_time: e.target.value }).catch(() => undefined)}
              />
              {t.due_time && <span className="ui-faint">{zoneName()}</span>}
            </label>
          )}
        </dd>
        {t?.snoozed_until && !t.done && (
          <>
            <dt>Snoozed</dt>
            <dd>
              until {withZone(formatWhen(new Date(t.snoozed_until), new Date()))}
              {canWrite && (
                <button type="button" className="ui-link-btn crm-unsnooze" onClick={() => void onUpdate(t, { remind_at: "" }).catch(() => undefined)}>
                  Wake up now
                </button>
              )}
            </dd>
          </>
        )}
        {t && (
          <>
            <dt>Owner</dt>
            <dd>
              {canWrite ? (
                <Select label="Owner" value={t.owner || t.created_by || null} onChange={(v) => v && void onUpdate(t, { owner: v }).catch(() => undefined)} options={owners.map((o) => ({ value: o, label: o }))} />
              ) : (
                (t.owner ?? "—")
              )}
            </dd>
            <dt>Type</dt>
            <dd>
              {canWrite ? (
                <Select label="Type" value={t.kind} onChange={(v) => v && void onUpdate(t, { kind: v as ActivityKind }).catch(() => undefined)} options={ACTIVITY_KINDS.map((k) => ({ value: k, label: KIND_NAME[k] }))} />
              ) : (
                KIND_NAME[t.kind]
              )}
            </dd>
          </>
        )}
        {s && (
          <>
            <dt>Owner</dt>
            <dd>{s.owner ?? "—"}</dd>
          </>
        )}
        <dt>Linked to</dt>
        <dd className="ui-chips">
          {t?.deal_id && <RecordLink kind="deal" id={t.deal_id} name={t.deal_title || "Deal"} />}
          {t?.company_id && <RecordLink kind="company" id={t.company_id} name={t.company_name || "Company"} />}
          {t?.people.map((pp) => <RecordLink key={pp.id} kind="person" id={pp.id} name={pp.name} />)}
          {s && <RecordLink kind="deal" id={s.deal_id} name={s.deal_title} />}
          {s?.company_id && <RecordLink kind="company" id={s.company_id} name={s.company_name || "Company"} />}
          {!record && <span className="ui-faint">Nothing</span>}
        </dd>
      </dl>
      {t && (
        <label className="crm-field">
          <span className="crm-label">Note</span>
          {canWrite ? (
            <textarea
              className="ui-input crm-textarea"
              rows={Math.min(8, Math.max(2, note.split("\n").length))}
              value={note}
              placeholder="Add a note"
              onChange={(e) => setNote(e.target.value)}
              onBlur={() => note !== (t.note ?? "") && void onUpdate(t, { note }).catch(() => setNote(t.note ?? ""))}
            />
          ) : (
            <p className="crm-note">{t.note || "—"}</p>
          )}
        </label>
      )}
      {record && record.kind === "deal" && <DealSummary id={record.id} today={today} />}
      {record && <RecordActivity record={record} today={today} highlight={t?.id} />}
    </div>
  );
}

function RecordLink({ kind, id, name }: { kind: "deal" | "company" | "person"; id: string; name: string }) {
  const { navigate } = useSales();
  const href = kind === "deal" ? crmHref("deals", id) : kind === "company" ? companyHref(id) : personHref(id);
  return (
    <a
      href={href}
      className="ui-chip crm-chip-link"
      onClick={(e) => {
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) {
          return;
        }
        e.preventDefault();
        navigate(href);
      }}
    >
      <Icon name={kind} size={12} />
      <span className="ui-chip-label">{name}</span>
    </a>
  );
}

function DealSummary({ id, today }: { id: string; today: string }) {
  const [deal, setDeal] = useState<DealView | null>(null);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    crmApi
      .deal(id)
      .then((d) => live && setDeal(d))
      .catch((e) => live && setErr(errText(e)));
    return () => {
      live = false;
    };
  }, [id]);
  if (err) {
    return <p className="ui-faint">The deal could not be loaded. {err}</p>;
  }
  if (!deal) {
    return <Skeleton shape="text" count={2} />;
  }
  return (
    <section className="crm-deal-sum" aria-label="The deal">
      <div className="crm-label">Deal</div>
      <div className="crm-deal-sum-row">
        <span className="ui-strong">{deal.title}</span>
        <span className="ui-faint">
          {[deal.pipeline_name, deal.stage_name].filter(Boolean).join(" · ")}
          {deal.status !== "open" ? ` · ${deal.status}` : ""}
        </span>
      </div>
      <div className="crm-deal-sum-row ui-tnum">
        <span>{deal.amount_report ? formatMoney(deal.amount_report, deal.report_currency || "USD") : "No amount"}</span>
        {deal.expected_close && <span className={deal.past_expected_close ? "ui-danger-text" : "ui-faint"}>closes {formatDate(deal.expected_close, today)}</span>}
        {deal.next_step && <span className="ui-faint">next: {deal.next_step}</span>}
      </div>
    </section>
  );
}

/** plainLine: the first line of Markdown without its marks, for a title. */
export function plainLine(md: string): string {
  const line = md.split("\n").find((l) => l.trim()) ?? "";
  return line
    .replace(/^#+\s*/, "")
    .replace(/(\*\*|__|\*|_|`)(.+?)\1/g, "$2")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .trim();
}

/** toTimeline: a record's timeline entries as the kit's timeline items. */
export function toTimeline(entries: TimelineEntry[]): TimelineItem[] {
  const out: TimelineItem[] = [];
  for (const e of entries) {
    if (e.activity) {
      const a = e.activity;
      // An open activity without a time is dated by its day alone.
      const at = a.done ? (a.done_at ?? e.at) : a.due ? (a.due_time ? `${a.due}T${a.due_time}:00` : a.due) : e.at;
      out.push({ id: `a:${a.id}`, kind: a.kind === "call" ? "call" : a.kind === "meeting" || a.kind === "lunch" ? "meeting" : "task", at, title: a.subject, body: a.note, done: !!a.done, by: a.owner });
    } else if (e.note) {
      const first = plainLine(e.note.body);
      out.push({ id: `n:${e.note.id}`, kind: "note", at: e.note.at, title: first.length > 90 ? `${first.slice(0, 89)}…` : first, body: e.note.body, by: e.note.by, pinned: e.note.pinned });
    } else if (e.mail) {
      const last = e.mail.messages?.[e.mail.messages.length - 1];
      out.push({ id: `m:${e.mail.id}`, kind: "mail", at: e.at, title: e.mail.subject || "(no subject)", body: last?.body_text?.slice(0, 400), by: last?.from });
    } else if (e.file) {
      out.push({ id: `f:${e.file.id}`, kind: "system", at: e.file.at, title: `File: ${e.file.name}`, by: e.file.by });
    } else if (e.touch) {
      out.push({ id: `o:${e.touch.id}`, kind: "touch", at: e.touch.at, title: kindLabel(e.touch.kind), body: e.touch.note, by: userName(e.touch.by) });
    } else if (e.campaign) {
      out.push({ id: `c:${e.campaign.campaign_id ?? e.at}`, kind: "mail", at: e.at, title: `Campaign: ${e.campaign.subject ?? e.campaign.name ?? ""}` });
    }
  }
  return out;
}

function RecordActivity({ record, today, highlight }: { record: { kind: "deal" | "company" | "person"; id: string; name: string }; today: string; highlight?: string }) {
  const [items, setItems] = useState<TimelineItem[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [n, setN] = useState(0);
  useEffect(() => {
    let live = true;
    setItems(null);
    setErr(null);
    const ref = record.kind === "deal" ? { deal_id: record.id } : record.kind === "company" ? { company_id: record.id } : { person_id: record.id };
    crmApi
      .timeline(ref)
      .then((es) => live && setItems(toTimeline(es)))
      .catch((e) => live && setErr(errText(e)));
    return () => {
      live = false;
    };
  }, [record.kind, record.id, n, highlight]);
  return (
    <section className="crm-pane-timeline" aria-label={`Activity of ${record.name}`}>
      <div className="crm-label">Activity of {record.name}</div>
      {err ? (
        <ErrorState text={`The activity could not be loaded. ${err}`} onRetry={() => setN((x) => x + 1)} />
      ) : items === null ? (
        <Skeleton shape="text" count={4} />
      ) : items.length === 0 ? (
        <p className="ui-faint">Nothing has happened on this record yet.</p>
      ) : (
        <Timeline items={items} today={today} />
      )}
    </section>
  );
}


// ---------------------------------------------------------------------------
// The morning list of deals to plan: open deals nothing is planned on, and
// the ones left in their stage too long, each planned in one move.

function CareGroup({
  care,
  today,
  everyone,
  open,
  onToggle,
  canWrite,
  onOpenDeal,
  onPlanned,
}: {
  care: DealCareView[];
  today: string;
  everyone: boolean;
  open: boolean;
  onToggle: () => void;
  canWrite: boolean;
  onOpenDeal: (id: string) => void;
  onPlanned: () => void;
}) {
  const [plan, setPlan] = useState<DealCareView | null>(null);
  const anchor = useRef<HTMLElement | null>(null);
  const noStep = care.filter((c) => c.no_step).length;
  return (
    <section className="crm-group" aria-label="Deals to plan">
      <h3 className="crm-group-head">
        <button type="button" aria-expanded={open} onClick={onToggle} className={noStep ? "ui-warning-text" : undefined}>
          <Icon name={open ? "chevron-down" : "chevron-right"} size={14} />
          Deals to plan
          <span className="crm-group-count ui-tnum">{care.length}</span>
        </button>
      </h3>
      {open && (
        <div role="list">
          {care.map((c) => (
            <div key={c.deal_id} role="listitem" className="crm-care-row">
              <div>
                <button type="button" className="ui-link-btn" onClick={() => onOpenDeal(c.deal_id)}>
                  {c.deal_title}
                </button>
                <div className="crm-care-meta">
                  {c.company_name && c.company_name !== c.deal_title && <span>{c.company_name}</span>}
                  {c.stage_name && <span>{c.stage_name}</span>}
                  {c.amount ? <span className="ui-tnum">{formatMoney(c.amount, c.currency || "USD")}</span> : null}
                  {c.no_step && <span className="ui-warning-text">Nothing planned</span>}
                  {c.rotting && <span className="ui-danger-text">{c.days_in_stage} days in the stage</span>}
                  {everyone && c.owner && <span>{userName(c.owner)}</span>}
                </div>
              </div>
              {canWrite && (
                <button
                  type="button"
                  className="ui-btn ui-btn-small"
                  aria-label={`Plan the next step for ${c.deal_title}`}
                  onClick={(e) => {
                    anchor.current = e.currentTarget;
                    setPlan(c);
                  }}
                >
                  <Icon name="plus" size={14} /> Plan
                </button>
              )}
            </div>
          ))}
        </div>
      )}
      {plan && (
        <NextStepPopover
          open
          anchor={anchor}
          title={plan.deal_title}
          today={today}
          links={{ deal_id: plan.deal_id, company_id: plan.company_id, person_ids: plan.person_ids }}
          onClose={() => setPlan(null)}
          onSaved={onPlanned}
        />
      )}
    </section>
  );
}
