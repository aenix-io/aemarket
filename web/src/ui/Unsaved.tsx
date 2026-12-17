// The guard for edits behind an explicit Save button (crm-ux.md 13): a
// screen with unsaved changes registers them with useUnsavedChanges; the
// app asks confirmLeave() before it navigates, which shows a dialog with
// Save, Discard and Stay, and the browser asks on reload or close.

import { count } from "./format";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";

import { Modal } from "./Overlay";

export interface UnsavedEntry {
  /** label: what has changes ("Pipeline Old leads"). */
  label: string;
  /** save stores the changes; false or a throw keeps the user on the page. */
  save?: () => Promise<boolean | void> | boolean | void;
  /** discard drops the changes (optional; leaving drops them anyway). */
  discard?: () => void;
}

interface GuardApi {
  set: (id: number, e: UnsavedEntry | null) => void;
  confirmLeave: () => Promise<boolean>;
  dirty: () => boolean;
}

const Ctx = createContext<GuardApi | null>(null);

/** UnsavedRegistry keeps the dirty entries in registration order. Pure. */
export class UnsavedRegistry {
  private items = new Map<number, UnsavedEntry>();

  set(id: number, e: UnsavedEntry | null) {
    if (e) {
      this.items.set(id, e);
    } else {
      this.items.delete(id);
    }
  }

  list(): UnsavedEntry[] {
    return [...this.items.values()];
  }

  dirty(): boolean {
    return this.items.size > 0;
  }
}

/** leaveText: the dialog's sentence for the dirty entries. */
export function leaveText(entries: readonly UnsavedEntry[]): string {
  if (entries.length === 1) {
    return `${entries[0].label} has changes that are not saved.`;
  }
  return `${count(entries.length, "place")} on this page have changes that are not saved: ${entries.map((e) => e.label).join(", ")}.`;
}

let seq = 0;

/** useUnsavedChanges registers this screen's unsaved edits while dirty. */
export function useUnsavedChanges(dirty: boolean, entry: UnsavedEntry) {
  const api = useContext(Ctx);
  const id = useRef(0);
  if (id.current === 0) {
    id.current = ++seq;
  }
  const ref = useRef(entry);
  ref.current = entry;
  useEffect(() => {
    if (!api) {
      return;
    }
    api.set(id.current, dirty ? { label: entry.label, save: () => ref.current.save?.(), discard: () => ref.current.discard?.() } : null);
    return () => api.set(id.current, null);
  }, [api, dirty, entry.label]);
}

/** useLeaveGuard: confirmLeave resolves true when the app may navigate. */
export function useLeaveGuard(): { confirmLeave: () => Promise<boolean>; dirty: () => boolean } {
  const api = useContext(Ctx);
  return useMemo(() => ({ confirmLeave: api?.confirmLeave ?? (() => Promise.resolve(true)), dirty: api?.dirty ?? (() => false) }), [api]);
}

export function UnsavedProvider({ children }: { children: ReactNode }) {
  const reg = useMemo(() => new UnsavedRegistry(), []);
  const [ask, setAsk] = useState<{ entries: UnsavedEntry[]; resolve: (ok: boolean) => void } | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const onUnload = (e: BeforeUnloadEvent) => {
      if (reg.dirty()) {
        e.preventDefault();
        e.returnValue = "";
      }
    };
    window.addEventListener("beforeunload", onUnload);
    return () => window.removeEventListener("beforeunload", onUnload);
  }, [reg]);

  const confirmLeave = useCallback(() => {
    if (!reg.dirty()) {
      return Promise.resolve(true);
    }
    setError("");
    return new Promise<boolean>((resolve) => setAsk({ entries: reg.list(), resolve }));
  }, [reg]);

  const api = useMemo<GuardApi>(() => ({ set: (id, e) => reg.set(id, e), confirmLeave, dirty: () => reg.dirty() }), [reg, confirmLeave]);

  const finish = (ok: boolean) => {
    ask?.resolve(ok);
    setAsk(null);
  };
  const save = async () => {
    if (!ask) {
      return;
    }
    setSaving(true);
    try {
      for (const e of ask.entries) {
        if ((await e.save?.()) === false) {
          setError(`${e.label} was not saved. Fix it on the page or discard the changes.`);
          return;
        }
      }
      finish(true);
    } catch (err) {
      setError(`The changes were not saved: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setSaving(false);
    }
  };
  const canSave = !!ask?.entries.every((e) => e.save);

  return (
    <Ctx.Provider value={api}>
      {children}
      <Modal
        open={!!ask}
        onClose={() => finish(false)}
        title="Leave without saving?"
        describedBy="ui-unsaved-text"
        footer={
          <>
            <button type="button" className="ui-btn" onClick={() => finish(false)} data-autofocus>
              Stay
            </button>
            <button
              type="button"
              className="ui-btn ui-btn-danger"
              onClick={() => {
                ask?.entries.forEach((e) => e.discard?.());
                finish(true);
              }}
            >
              Discard
            </button>
            {canSave && (
              <button type="button" className="ui-btn ui-btn-primary" onClick={() => void save()} disabled={saving}>
                {saving ? "Saving…" : "Save"}
              </button>
            )}
          </>
        }
      >
        <p id="ui-unsaved-text">{ask ? leaveText(ask.entries) : ""}</p>
        {error && (
          <p className="ui-field-error" role="alert">
            {error}
          </p>
        )}
      </Modal>
    </Ctx.Provider>
  );
}
