// Toasts with undo (crm-ux.md 13.3, 13.4): bottom centre, newest on top, up
// to three shown, eight seconds each, paused while hovered; ⌘Z undoes the
// most recent change of the session, with or without its toast.

import { createContext, useCallback, useContext, useEffect, useMemo, useReducer, useRef, useState, type ReactNode } from "react";

import { Icon } from "./icons";
import { Kbd } from "./Overlay";
import { useShortcut } from "./Shortcuts";
import { dueDeletes, EMPTY_QUEUE, toastReducer, UndoStack, visibleToasts, type PendingDelete, type ToastQueue, type ToastSpec } from "./undo";

export interface ToastApi {
  /** toast shows a message; returns its id. */
  toast: (spec: ToastSpec) => number;
  dismiss: (id: number) => void;
  /** change records an undoable change; with a label it also shows the
   *  "… · Undo" toast (single field edits pass toast: false). */
  change: (label: string, undo: () => void | Promise<void>, opts?: { toast?: boolean; ms?: number }) => void;
  /** undo runs the most recent change. */
  undo: () => void;
  /** remove is the soft delete every screen uses (crm-ux.md 13.4): hide
   *  takes the item off the screen at once, the toast offers Undo, and
   *  commit (the DELETE) runs only when the toast is gone, or as the page
   *  closes. Undo or ⌘Z before that calls restore and nothing is deleted. */
  remove: (spec: RemoveSpec) => void;
}

export interface RemoveSpec {
  /** name: what is deleted, as the toast names it ("Q1 newsletter"). */
  name: string;
  hide: () => void;
  restore: () => void;
  commit: () => Promise<unknown>;
  /** key: lists that load again meanwhile leave this item out (usePendingDeletes). */
  key?: string;
  ms?: number;
  /** serverUndo: after the DELETE has gone out, Undo (the toast's or ⌘Z)
   *  puts the record back with this, from the server Trash, and then
   *  calls restore. Records the server keeps no Trash for leave it out. */
  serverUndo?: () => Promise<void>;
}

const noop: ToastApi = { toast: () => 0, dismiss: () => {}, change: () => {}, undo: () => {}, remove: () => {} };
const PendingCtx = createContext<ReadonlySet<string>>(new Set());

/** usePendingDeletes: the keys of soft deletes still inside their undo
 *  window; a list that loads again filters them out. */
export function usePendingDeletes(): ReadonlySet<string> {
  return useContext(PendingCtx);
}
const Ctx = createContext<ToastApi>(noop);

export function useToast(): ToastApi {
  return useContext(Ctx);
}

/** useUndo: the change/undo half of the toast API. */
export function useUndo(): Pick<ToastApi, "change" | "undo"> {
  const { change, undo } = useContext(Ctx);
  return { change, undo };
}

const TICK = 250;

export function ToastProvider({ children }: { children: ReactNode }) {
  const [queue, dispatch] = useReducer(toastReducer, EMPTY_QUEUE);
  const stack = useRef(new UndoStack());
  const seq = useRef(0);

  useEffect(() => {
    if (queue.items.length === 0) {
      return;
    }
    const t = window.setInterval(() => dispatch({ type: "tick", ms: TICK }), TICK);
    return () => window.clearInterval(t);
  }, [queue.items.length > 0]);

  const toast = useCallback((spec: ToastSpec) => {
    const id = ++seq.current;
    dispatch({ type: "add", id, spec });
    return id;
  }, []);
  const dismiss = useCallback((id: number) => dispatch({ type: "dismiss", id }), []);

  // Soft deletes: each waits for its toast to leave the queue.
  const pending = useRef<PendingDelete[]>([]);
  const [pendingKeys, setPendingKeys] = useState<ReadonlySet<string>>(new Set());
  const syncKeys = useCallback(() => setPendingKeys(new Set(pending.current.map((p) => p.key).filter((k): k is string => !!k))), []);

  const runUndo = useCallback(
    (id?: number) => {
      const e = stack.current.take(id);
      if (!e) {
        toast({ text: "There is nothing to undo.", ms: 3000 });
        return;
      }
      // a soft delete is cancelled at once, before its toast leaves
      const p = pending.current.find((x) => x.undoId === e.id);
      if (p) {
        pending.current = pending.current.filter((x) => x !== p);
        syncKeys();
        dispatch({ type: "dismiss", id: p.toastId });
      }
      Promise.resolve()
        .then(() => e.undo())
        .then(
          () => toast({ text: e.done ?? `Undone: ${e.label}`, ms: 3000 }),
          (err: unknown) => toast({ text: `The change could not be undone: ${err instanceof Error ? err.message : String(err)}`, tone: "error" }),
        );
    },
    [toast, syncKeys],
  );

  const change = useCallback(
    (label: string, undo: () => void | Promise<void>, opts?: { toast?: boolean; ms?: number }) => {
      const e = stack.current.push(label, undo);
      if (opts?.toast !== false) {
        toast({ text: label, undoId: e.id, ms: opts?.ms });
      }
    },
    [toast],
  );

  useShortcut("mod+z", () => runUndo(), { label: "Undo the last change", group: "Global", allowInInput: false });

  const commit = useCallback(
    (p: PendingDelete) => {
      pending.current = pending.current.filter((x) => x !== p);
      syncKeys();
      const done = p.commit();
      if (p.serverUndo) {
        // the Undo stays: it now waits for the DELETE and restores the
        // record from the server Trash
        const serverUndo = p.serverUndo;
        stack.current.retarget(p.undoId, async () => {
          await done;
          await serverUndo();
          p.restore();
        });
      } else {
        stack.current.drop(p.undoId);
      }
      done.catch((err: unknown) => {
        stack.current.drop(p.undoId);
        p.restore();
        toast({ text: `${p.label} could not be deleted: ${err instanceof Error ? err.message : String(err)}`, tone: "error" });
      });
    },
    [syncKeys, toast],
  );
  useEffect(() => {
    for (const p of dueDeletes(pending.current, queue)) {
      commit(p);
    }
  }, [queue, commit]);
  useEffect(() => {
    const flush = () => {
      for (const p of [...pending.current]) {
        commit(p);
      }
    };
    window.addEventListener("pagehide", flush);
    return () => window.removeEventListener("pagehide", flush);
  }, [commit]);
  const remove = useCallback(
    (spec: RemoveSpec) => {
      spec.hide();
      const e = stack.current.push(`${spec.name} deleted`, () => spec.restore(), `${spec.name} restored`);
      const toastId = toast({ text: `${spec.name} deleted`, undoId: e.id, ms: spec.ms });
      const entry: PendingDelete = { key: spec.key, toastId, undoId: e.id, commit: spec.commit, restore: spec.restore, label: spec.name, serverUndo: spec.serverUndo };
      pending.current = [...pending.current, entry];
      syncKeys();
    },
    [toast, syncKeys],
  );

  const api = useMemo<ToastApi>(() => ({ toast, dismiss, change, undo: () => runUndo(), remove }), [toast, dismiss, change, runUndo, remove]);
  return (
    <Ctx.Provider value={api}>
      <PendingCtx.Provider value={pendingKeys}>
        {children}
        <ToastStack queue={queue} onDismiss={dismiss} onUndo={(id) => runUndo(id)} onPause={(p) => dispatch({ type: p ? "pause" : "resume" })} />
      </PendingCtx.Provider>
    </Ctx.Provider>
  );
}

export function ToastStack({ queue, onDismiss, onUndo, onPause }: { queue: ToastQueue; onDismiss: (id: number) => void; onUndo: (undoId: number) => void; onPause: (paused: boolean) => void }) {
  const { shown, more } = visibleToasts(queue);
  return (
    <div className="ui-toasts" aria-live="polite" aria-relevant="additions" onPointerEnter={() => onPause(true)} onPointerLeave={() => onPause(false)} onFocus={() => onPause(true)} onBlur={() => onPause(false)}>
      {shown.map((t) => (
        <div key={t.id} className={`ui-toast ui-toast-${t.tone ?? "info"}`} role={t.tone === "error" ? "alert" : "status"}>
          {t.tone === "error" && <Icon name="alert" className="ui-toast-icon" />}
          {t.tone === "success" && <Icon name="check" className="ui-toast-icon" />}
          {t.tone === "reminder" && <Icon name="bell" className="ui-toast-icon" />}
          <span className="ui-toast-text">{t.text}</span>
          {t.undoId !== undefined && (
            <button
              type="button"
              className="ui-toast-action"
              onClick={() => {
                onUndo(t.undoId as number);
                onDismiss(t.id);
              }}
            >
              Undo <Kbd keys="mod+z" />
            </button>
          )}
          {t.actions?.map((a) => (
            <button
              key={a.label}
              type="button"
              className="ui-toast-action"
              onClick={() => {
                a.run();
                onDismiss(t.id);
              }}
            >
              {a.label}
            </button>
          ))}
          <button type="button" className="ui-icon-btn ui-toast-close" aria-label="Dismiss" onClick={() => onDismiss(t.id)}>
            <Icon name="x" size={14} />
          </button>
        </div>
      ))}
      {more > 0 && <div className="ui-toast ui-toast-more">+{more} more</div>}
    </div>
  );
}
