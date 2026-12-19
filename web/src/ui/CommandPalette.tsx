// The command palette (crm-ux.md 3.2): ⌘K or / opens it; screens add their
// commands with useCommands; records, actions, navigation and settings are
// matched per keystroke; nested steps show as a breadcrumb chip in the input
// and Backspace on an empty input goes back; Tab on a record lists its
// actions; ⌘↵ runs a record in "open in panel" mode.

import { createContext, useCallback, useContext, useEffect, useId, useMemo, useReducer, useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { Icon, type IconName } from "./icons";
import { Kbd, Portal } from "./Overlay";
import { flatten, KIND_WORD, merge, withAsk, PALETTE_START, paletteReducer, prefixKinds, rank, rankStep, RECORD_KINDS, remember, CommandRegistry, type Command, type RecentItem, type Ranked, type RemoteSource } from "./palette";
import { useShortcut } from "./Shortcuts";

interface PaletteApi {
  registry: CommandRegistry;
  open: (startWith?: Command) => void;
  close: () => void;
}

const Ctx = createContext<PaletteApi | null>(null);

export function usePalette(): PaletteApi | null {
  return useContext(Ctx);
}

/** useRemoteRecords sets the server search the palette asks per query. */
export function useRemoteRecords(src: RemoteSource) {
  const api = useContext(Ctx);
  const ref = useRef(src);
  ref.current = src;
  useEffect(() => {
    if (!api) {
      return;
    }
    api.registry.remote = { search: (...a) => ref.current.search(...a), revive: (r) => ref.current.revive(r) };
    return () => {
      api.registry.remote = null;
    };
  }, [api]);
}

/** useCommands adds a command source while the component is mounted; the
 *  source is called each time the palette ranks, so it reads fresh state. */
export function useCommands(source: () => Command[]) {
  const api = useContext(Ctx);
  const ref = useRef(source);
  ref.current = source;
  useEffect(() => {
    if (!api) {
      return;
    }
    return api.registry.add(() => ref.current());
  }, [api]);
}

const RECENT_KEY = "aemarket.palette.recent";
const USAGE_KEY = "aemarket.palette.usage";
const RECENT_ITEMS_KEY = "aemarket.palette.recentItems";
const SEARCH_MS = 120;

function load<T>(key: string, fallback: T): T {
  try {
    const v = window.localStorage.getItem(key);
    return v ? (JSON.parse(v) as T) : fallback;
  } catch {
    return fallback;
  }
}

function save(key: string, v: unknown) {
  try {
    window.localStorage.setItem(key, JSON.stringify(v));
  } catch {
    // storage may be full or disabled; the palette works without it
  }
}

export const KIND_ICON: Record<string, IconName> = { person: "person", company: "company", deal: "deal", form: "form", campaign: "send", playbook: "sequence", article: "text", nav: "arrow-right", view: "table", setting: "settings", command: "dot" };

export function CommandPaletteProvider({ children }: { children: ReactNode }) {
  const registry = useMemo(() => new CommandRegistry(), []);
  const [isOpen, setOpen] = useState(false);
  const [start, setStart] = useState<Command | undefined>(undefined);
  const open = useCallback((startWith?: Command) => {
    setStart(startWith);
    setOpen(true);
  }, []);
  const close = useCallback(() => setOpen(false), []);
  useShortcut("mod+k", () => (isOpen ? close() : open()), { label: "Open the command palette", group: "Global", allowInInput: true });
  useShortcut("/", () => open(), { label: "Search or run a command", group: "Global" });
  const api = useMemo(() => ({ registry, open, close }), [registry, open, close]);
  return (
    <Ctx.Provider value={api}>
      {children}
      {isOpen && <CommandPalette registry={registry} onClose={close} start={start} />}
    </Ctx.Provider>
  );
}

export function CommandPalette({ registry, onClose, start }: { registry: CommandRegistry; onClose: () => void; start?: Command }) {
  const [s, dispatch] = useReducer(paletteReducer, PALETTE_START);
  const [recent, setRecent] = useState<string[]>(() => (typeof window === "undefined" ? [] : load(RECENT_KEY, [])));
  const [usage, setUsage] = useState<Record<string, number>>(() => (typeof window === "undefined" ? {} : load(USAGE_KEY, {})));
  const input = useRef<HTMLInputElement>(null);
  const [items, setItems] = useState<Record<string, RecentItem>>(() => (typeof window === "undefined" ? {} : load(RECENT_ITEMS_KEY, {})));
  const [remote, setRemote] = useState<Command[]>([]);
  const [searching, setSearching] = useState(false);
  const listId = useId();
  const prevFocus = useRef<HTMLElement | null>(null);

  useEffect(() => {
    prevFocus.current = document.activeElement as HTMLElement | null;
    input.current?.focus();
    if (start?.steps) {
      dispatch({ type: "enter", cmd: start, items: start.steps() });
    }
    return () => prevFocus.current?.focus?.({ preventScroll: true });
  }, []);

  const step = s.stack[s.stack.length - 1];

  // Records from the server: deals, forms, campaigns and the rest, asked
  // a moment after the last keystroke.
  useEffect(() => {
    const src = registry.remote;
    const kinds = prefixKinds(s.query);
    const q = s.query.replace(/^\s*[>@#$]/, "").trim();
    if (step || !src || !q || (kinds !== null && kinds.length === 0)) {
      setRemote([]);
      setSearching(false);
      return;
    }
    const ctl = new AbortController();
    setSearching(true);
    const t = window.setTimeout(() => {
      src.search(q, kinds ?? [...RECORD_KINDS], ctl.signal).then(
        (r) => {
          if (!ctl.signal.aborted) {
            setRemote(r);
            setSearching(false);
          }
        },
        () => {
          if (!ctl.signal.aborted) {
            setRemote([]);
            setSearching(false);
          }
        },
      );
    }, SEARCH_MS);
    return () => {
      ctl.abort();
      window.clearTimeout(t);
    };
  }, [registry, s.query, step]);

  const ranked: Ranked[] = useMemo(() => {
    if (step) {
      return rankStep(step.cmd.label, step.items, s.query);
    }
    // Recent records not on this page come back from what Recent stored.
    const local = registry.all();
    const have = new Set(local.map((c) => c.id));
    const revived = recent
      .filter((id) => !have.has(id) && items[id])
      .map((id) => registry.remote?.revive(items[id]) ?? null)
      .filter((c): c is Command => !!c);
    return withAsk(rank(merge(merge(local, revived), remote), s.query, recent, usage), s.query, registry.ask);
  }, [registry, s.query, step, recent, usage, remote, items]);
  const flat = flatten(ranked);

  const choose = (c: Command, alt: boolean) => {
    if (c.steps) {
      dispatch({ type: "enter", cmd: c, items: c.steps() });
      return;
    }
    const nextRecent = c.kind && c.kind !== "command" ? remember(recent, c.id) : recent;
    const nextUsage = { ...usage, [c.id]: (usage[c.id] ?? 0) + 1 };
    setRecent(nextRecent);
    setUsage(nextUsage);
    save(RECENT_KEY, nextRecent);
    save(USAGE_KEY, nextUsage);
    if (c.kind && RECORD_KINDS.includes(c.kind)) {
      const keep: Record<string, RecentItem> = {};
      for (const id of nextRecent) {
        if (items[id]) {
          keep[id] = items[id];
        }
      }
      keep[c.id] = { id: c.id, kind: c.kind, label: c.label, detail: c.detail };
      setItems(keep);
      save(RECENT_ITEMS_KEY, keep);
    }
    onClose();
    c.run?.({ alt });
  };

  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    const cur = flat[s.active];
    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        dispatch({ type: "move", delta: 1, count: flat.length });
        return;
      case "ArrowUp":
        e.preventDefault();
        dispatch({ type: "move", delta: -1, count: flat.length });
        return;
      case "Enter":
        e.preventDefault();
        if (cur) {
          choose(cur, e.metaKey || e.ctrlKey);
        }
        return;
      case "Tab":
        e.preventDefault();
        if (cur?.actions) {
          dispatch({ type: "enter", cmd: cur, items: cur.actions() });
        }
        return;
      case "Backspace":
        if (s.query === "" && s.stack.length > 0) {
          e.preventDefault();
          dispatch({ type: "back" });
        }
        return;
      case "Escape":
        e.preventDefault();
        e.stopPropagation();
        onClose();
        return;
    }
  };

  useEffect(() => {
    document.getElementById(`${listId}-${s.active}`)?.scrollIntoView?.({ block: "nearest" });
  }, [s.active, listId]);

  let n = -1;
  return (
    <Portal>
      <div className="ui-scrim ui-palette-scrim" onPointerDown={(e) => e.target === e.currentTarget && onClose()}>
        <div className="ui-palette" role="dialog" aria-modal="true" aria-label="Command palette">
          <div className="ui-palette-input">
            <Icon name="search" />
            {s.stack.map((st) => (
              <span key={st.cmd.id} className="ui-chip ui-palette-crumb">
                {st.cmd.label}
                <Icon name="chevron-right" size={12} />
              </span>
            ))}
            <input
              ref={input}
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-activedescendant={flat[s.active] ? `${listId}-${s.active}` : undefined}
              aria-autocomplete="list"
              placeholder={step?.cmd.placeholder ?? "Search records or type a command"}
              value={s.query}
              onChange={(e) => dispatch({ type: "type", query: e.target.value })}
              onKeyDown={onKey}
            />
            <kbd className="ui-kbd">Esc</kbd>
          </div>
          <div id={listId} role="listbox" className="ui-palette-list" aria-label="Results">
            {flat.length === 0 && (
              <p className="ui-palette-empty" role="status">
                {searching ? "Searching…" : s.query.trim() ? `Nothing matches “${s.query}”. Try fewer letters or another name.` : registry.ask ? "Type a name, a deal, a form or a command, or ask a question ending with ?" : "Type a name, a deal, a form or a command."}
              </p>
            )}
            {ranked.map((g) => (
              <div key={g.group} role="group" aria-label={g.group}>
                <div className="ui-micro ui-palette-group">{g.group}</div>
                {g.items.map((c) => {
                  const i = ++n;
                  return (
                    <div
                      key={c.id}
                      id={`${listId}-${i}`}
                      role="option"
                      aria-selected={i === s.active}
                      className={`ui-palette-item${i === s.active ? " ui-palette-active" : ""}`}
                      onPointerMove={() => i !== s.active && dispatch({ type: "set", index: i })}
                      onClick={(e) => choose(c, e.metaKey || e.ctrlKey)}
                    >
                      <Icon name={c.icon ?? KIND_ICON[c.kind ?? "command"] ?? "dot"} />
                      <span className="ui-palette-label">{c.label}</span>
                      {c.kind && KIND_WORD[c.kind] && <span className="ui-palette-kind">{KIND_WORD[c.kind]}</span>}
                      {c.detail && <span className="ui-palette-detail">{c.detail}</span>}
                      {c.steps && <Icon name="chevron-right" size={14} className="ui-palette-more" />}
                      {c.shortcut && <Kbd keys={c.shortcut} />}
                    </div>
                  );
                })}
              </div>
            ))}
          </div>
          <div className="ui-palette-foot">
            <span>
              <kbd className="ui-kbd">↑</kbd>
              <kbd className="ui-kbd">↓</kbd> move
            </span>
            <span>
              <kbd className="ui-kbd">↵</kbd> open
            </span>
            <span>
              <Kbd keys="mod+enter" /> open in panel
            </span>
            <span>
              <kbd className="ui-kbd">Tab</kbd> act on record
            </span>
            {s.stack.length > 0 && (
              <span>
                <kbd className="ui-kbd">⌫</kbd> back
              </span>
            )}
          </div>
        </div>
      </div>
    </Portal>
  );
}
