// The keyboard layer: one ShortcutRegistry per app, a window key listener,
// useShortcut for screens and components, and the "?" sheet that lists every
// registered shortcut by group (crm-ux.md 3.3).

import { createContext, useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";

import { isTextTarget, ShortcutRegistry, type KeyLike, type Shortcut } from "./keys";
import { Kbd, Modal, platformMac } from "./Overlay";

const Ctx = createContext<ShortcutRegistry | null>(null);

/** useShortcutRegistry: the app's registry (a detached one outside a provider,
 *  so components render in tests and on the demo page alone). */
export function useShortcutRegistry(): ShortcutRegistry {
  const reg = useContext(Ctx);
  const fallback = useRef<ShortcutRegistry | null>(null);
  if (reg) {
    return reg;
  }
  fallback.current ??= new ShortcutRegistry(false);
  return fallback.current;
}

export interface ShortcutOptions {
  label: string;
  group?: string;
  id?: string;
  allowInInput?: boolean;
  when?: () => boolean;
  hidden?: boolean;
  /** enabled: register only while true (default true). */
  enabled?: boolean;
}

/** useShortcut registers keys for the lifetime of the component; the handler
 *  may change between renders without re-registering. */
export function useShortcut(keys: string, run: (e: KeyLike) => void, opts: ShortcutOptions) {
  const reg = useShortcutRegistry();
  const runRef = useRef(run);
  runRef.current = run;
  const whenRef = useRef(opts.when);
  whenRef.current = opts.when;
  const enabled = opts.enabled ?? true;
  useEffect(() => {
    if (!enabled) {
      return;
    }
    return reg.register({
      id: opts.id ?? `${opts.group ?? "Global"}:${keys}`,
      keys,
      label: opts.label,
      group: opts.group ?? "Global",
      allowInInput: opts.allowInInput,
      hidden: opts.hidden,
      when: whenRef.current ? () => whenRef.current?.() ?? true : undefined,
      run: (e) => runRef.current(e),
    });
  }, [reg, keys, opts.label, opts.group, opts.id, opts.allowInInput, opts.hidden, enabled]);
}

/** useShortcutDocs lists keys a component handles itself (focus-scoped
 *  keys of a grid or a board) in the "?" sheet while it is mounted. */
export function useShortcutDocs(group: string, docs: readonly { keys: string; label: string }[]) {
  const reg = useShortcutRegistry();
  const sig = docs.map((d) => `${d.keys}=${d.label}`).join("|");
  useEffect(() => {
    const offs = docs.map((d) => reg.register({ id: `${group}:${d.keys}`, keys: d.keys, label: d.label, group, doc: true, run: () => {} }));
    return () => offs.forEach((off) => off());
  }, [reg, group, sig]);
}

/** SINGLE_KEYS_KEY: localStorage, "0" when single-key shortcuts are off. */
export const SINGLE_KEYS_KEY = "aemarket.shortcuts.single";

function readSingleKeys(): boolean {
  try {
    return window.localStorage.getItem(SINGLE_KEYS_KEY) !== "0";
  } catch {
    return true;
  }
}

/** useSingleKeys: whether shortcuts without a modifier are on, and the
 *  switch (remembered in localStorage). */
export function useSingleKeys(): [boolean, (on: boolean) => void] {
  const reg = useShortcutRegistry();
  const on = useSyncExternalStore(
    (fn) => reg.subscribe(fn),
    () => reg.singleKeys(),
    () => reg.singleKeys(),
  );
  const set = (v: boolean) => {
    reg.setSingleKeys(v);
    try {
      window.localStorage.setItem(SINGLE_KEYS_KEY, v ? "1" : "0");
    } catch {
      // remembered when storage allows
    }
  };
  return [on, set];
}

interface SheetApi {
  openSheet: () => void;
}

const SheetCtx = createContext<SheetApi>({ openSheet: () => {} });

/** useShortcutSheet opens the "?" sheet (for menus and help links). */
export function useShortcutSheet(): SheetApi {
  return useContext(SheetCtx);
}

/** ShortcutProvider owns the registry and the window listener, and renders
 *  the "?" sheet. */
export function ShortcutProvider({ children }: { children: ReactNode }) {
  const reg = useMemo(() => {
    const r = new ShortcutRegistry(platformMac());
    if (typeof window !== "undefined") {
      r.setSingleKeys(readSingleKeys());
    }
    return r;
  }, []);
  const [sheet, setSheet] = useState(false);
  const sheetApi = useMemo(() => ({ openSheet: () => setSheet(true) }), []);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing) {
        return;
      }
      if (reg.handle(e, isTextTarget(document.activeElement))) {
        e.preventDefault();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [reg]);
  useEffect(
    () =>
      reg.register({
        id: "global:sheet",
        keys: "?",
        label: "Show keyboard shortcuts",
        group: "Global",
        run: () => setSheet((s) => !s),
      }),
    [reg],
  );
  return (
    <Ctx.Provider value={reg}>
      <SheetCtx.Provider value={sheetApi}>
        {children}
        <ShortcutSheet open={sheet} onClose={() => setSheet(false)} registry={reg} />
      </SheetCtx.Provider>
    </Ctx.Provider>
  );
}

/** ShortcutSheet lists the registry by group, two columns. */
export function ShortcutSheet({ open, onClose, registry }: { open: boolean; onClose: () => void; registry: ShortcutRegistry }) {
  useSyncExternalStore(
    (fn) => registry.subscribe(fn),
    () => registry.version(),
    () => registry.version(),
  );
  const groups = registry.list();
  return (
    <Modal open={open} onClose={onClose} title="Keyboard shortcuts" width={720}>
      <SingleKeysSwitch />
      <ShortcutList groups={groups} />
    </Modal>
  );
}

/** SingleKeysSwitch turns the shortcuts without a modifier on or off. */
export function SingleKeysSwitch() {
  const [on, set] = useSingleKeys();
  return (
    <label className="ui-sheet-switch">
      <input type="checkbox" checked={on} onChange={(e) => set(e.target.checked)} />
      Single-key shortcuts (letters, ?, [ and G chords)
    </label>
  );
}

export function ShortcutList({ groups }: { groups: { group: string; items: Shortcut[] }[] }) {
  return (
    <div className="ui-sheet">
      {groups.map((g) => (
        <section key={g.group} className="ui-sheet-group" aria-label={g.group}>
          <h3 className="ui-micro">{g.group}</h3>
          <dl>
            {g.items.map((s) => (
              <div key={s.id} className="ui-sheet-row">
                <dt>{s.label}</dt>
                <dd>
                  <Kbd keys={s.keys} />
                </dd>
              </div>
            ))}
          </dl>
        </section>
      ))}
    </div>
  );
}
