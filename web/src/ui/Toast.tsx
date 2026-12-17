// Toasts with undo (crm-ux.md 13.3, 13.4): bottom centre, newest on top, up
// to three shown, eight seconds each, paused while hovered; ⌘Z undoes the
// most recent change of the session, with or without its toast.

import { createContext, useCallback, useContext, useEffect, useMemo, useReducer, useRef, type ReactNode } from "react";

import { Icon } from "./icons";
import { Kbd } from "./Overlay";
import { useShortcut } from "./Shortcuts";
import { EMPTY_QUEUE, toastReducer, UndoStack, visibleToasts, type ToastQueue, type ToastSpec } from "./undo";

export interface ToastApi {
  /** toast shows a message; returns its id. */
  toast: (spec: ToastSpec) => number;
  dismiss: (id: number) => void;
  /** change records an undoable change; with a label it also shows the
   *  "… · Undo" toast (single field edits pass toast: false). */
  change: (label: string, undo: () => void | Promise<void>, opts?: { toast?: boolean; ms?: number }) => void;
  /** undo runs the most recent change. */
  undo: () => void;
}

const noop: ToastApi = { toast: () => 0, dismiss: () => {}, change: () => {}, undo: () => {} };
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

  const runUndo = useCallback(
    (id?: number) => {
      const e = stack.current.take(id);
      if (!e) {
        toast({ text: "There is nothing to undo.", ms: 3000 });
        return;
      }
      Promise.resolve()
        .then(() => e.undo())
        .then(
          () => toast({ text: `Undone: ${e.label}`, ms: 3000 }),
          (err: unknown) => toast({ text: `The change could not be undone: ${err instanceof Error ? err.message : String(err)}`, tone: "error" }),
        );
    },
    [toast],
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

  const api = useMemo<ToastApi>(() => ({ toast, dismiss, change, undo: () => runUndo() }), [toast, dismiss, change, runUndo]);
  return (
    <Ctx.Provider value={api}>
      {children}
      <ToastStack queue={queue} onDismiss={dismiss} onUndo={(id) => runUndo(id)} onPause={(p) => dispatch({ type: p ? "pause" : "resume" })} />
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
