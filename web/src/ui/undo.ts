// The session's undo stack (crm-ux.md 13.4): the last 20 changes as inverse
// operations; ⌘Z runs the most recent one even after its toast is gone. The
// toast queue: newest on top, at most three shown, each with its own timer
// that pauses while the pointer is over the stack. Pure.

export const UNDO_LIMIT = 20;
export const TOAST_MS = 8000;
export const TOAST_VISIBLE = 3;

export interface UndoEntry {
  id: number;
  label: string;
  undo: () => void | Promise<void>;
  /** done: the toast after a successful undo; default "Undone: <label>". */
  done?: string;
}

export class UndoStack {
  private items: UndoEntry[] = [];
  private seq = 0;

  push(label: string, undo: () => void | Promise<void>, done?: string): UndoEntry {
    const e = { id: ++this.seq, label, undo, done };
    this.items = [...this.items, e].slice(-UNDO_LIMIT);
    return e;
  }

  /** take removes and returns the most recent entry, or a given one by id. */
  take(id?: number): UndoEntry | undefined {
    const i = id === undefined ? this.items.length - 1 : this.items.findIndex((e) => e.id === id);
    if (i < 0) {
      return undefined;
    }
    const [e] = this.items.splice(i, 1);
    return e;
  }

  /** drop forgets an entry that can no longer be undone. */
  drop(id: number) {
    this.items = this.items.filter((e) => e.id !== id);
  }

  /** retarget gives an entry a new undo, keeping its place: a soft
   *  delete whose DELETE went out is undone through the server Trash. */
  retarget(id: number, undo: () => void | Promise<void>) {
    this.items = this.items.map((e) => (e.id === id ? { ...e, undo } : e));
  }

  size(): number {
    return this.items.length;
  }
}

export type Tone = "info" | "success" | "error" | "reminder";

export interface ToastAction {
  label: string;
  run: () => void;
}

export interface ToastSpec {
  text: string;
  tone?: Tone;
  actions?: ToastAction[];
  /** undoId: the undo entry this toast offers (shows "Undo ⌘Z"). */
  undoId?: number;
  /** ms: lifetime; 0 keeps it until acted on (reminders). */
  ms?: number;
}

export interface ToastItem extends ToastSpec {
  id: number;
  /** left: milliseconds remaining; Infinity for sticky toasts. */
  left: number;
}

export interface ToastQueue {
  items: ToastItem[];
  paused: boolean;
}

export const EMPTY_QUEUE: ToastQueue = { items: [], paused: false };

export type ToastEvent =
  | { type: "add"; id: number; spec: ToastSpec }
  | { type: "dismiss"; id: number }
  | { type: "tick"; ms: number }
  | { type: "pause" }
  | { type: "resume" };

/** toastReducer: newest first; time runs only while not paused. */
export function toastReducer(q: ToastQueue, e: ToastEvent): ToastQueue {
  switch (e.type) {
    case "add": {
      const ms = e.spec.ms ?? (e.spec.tone === "error" ? 10000 : TOAST_MS);
      return { ...q, items: [{ ...e.spec, id: e.id, left: ms === 0 ? Infinity : ms }, ...q.items] };
    }
    case "dismiss":
      return { ...q, items: q.items.filter((t) => t.id !== e.id) };
    case "tick":
      if (q.paused) {
        return q;
      }
      return { ...q, items: q.items.map((t) => ({ ...t, left: t.left - e.ms })).filter((t) => t.left > 0) };
    case "pause":
      return { ...q, paused: true };
    case "resume":
      return { ...q, paused: false };
  }
}

/** visibleToasts: the three newest; the rest are summarised as "+N more". */
export function visibleToasts(q: ToastQueue): { shown: ToastItem[]; more: number } {
  return { shown: q.items.slice(0, TOAST_VISIBLE), more: Math.max(0, q.items.length - TOAST_VISIBLE) };
}

/** PendingDelete: a soft delete waiting for its undo window to close. */
export interface PendingDelete {
  /** key: what lists filter out meanwhile ("campaign:<id>"). */
  key?: string;
  toastId: number;
  undoId: number;
  commit: () => Promise<unknown>;
  restore: () => void;
  label: string;
  /** serverUndo: puts the record back from the server Trash after the
   *  commit; without it the entry can no longer be undone then. */
  serverUndo?: () => Promise<void>;
}

/** dueDeletes: the pending deletes whose toast has left the queue (it ran
 *  out or was dismissed), which now commit. */
export function dueDeletes(pending: readonly PendingDelete[], q: ToastQueue): PendingDelete[] {
  const live = new Set(q.items.map((t) => t.id));
  return pending.filter((p) => !live.has(p.toastId));
}
