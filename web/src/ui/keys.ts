// The keyboard shortcut registry (crm-ux.md sections 3.3 and 14): key combos
// like "mod+k", "shift+x", "?" and two-step chords like "g t" with a one
// second timeout. Single keys are ignored while focus is in a text field.
// Pure apart from the clock, which is passed in, so tests drive it directly.

export interface Combo {
  key: string;
  mod: boolean;
  shift: boolean;
  alt: boolean;
}

/** A shortcut's keys: one combo or a chord of two ("g t"). */
export type Keys = Combo[];

export interface KeyLike {
  key: string;
  metaKey: boolean;
  ctrlKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
}

export const CHORD_MS = 1000;

const NAMED: Record<string, string> = {
  esc: "escape",
  return: "enter",
  space: " ",
  up: "arrowup",
  down: "arrowdown",
  left: "arrowleft",
  right: "arrowright",
  del: "delete",
};

/** parseKeys reads "mod+shift+k" or a chord "g t" (combos separated by a space). */
export function parseKeys(spec: string): Keys {
  return spec
    .trim()
    .split(/\s+/)
    .map((part) => {
      const bits = part.toLowerCase().split("+");
      // "mod++" or "+" stand for the plus key itself
      let key = bits[bits.length - 1];
      if (key === "" && bits.length >= 2) {
        key = "+";
      }
      const mods = new Set(bits.slice(0, -1));
      return { key: NAMED[key] ?? key, mod: mods.has("mod"), shift: mods.has("shift"), alt: mods.has("alt") };
    });
}

/** Keys whose character already implies Shift: "?" is Shift+/ on most layouts,
 *  so a combo "?" must match whether or not Shift is reported. */
const SHIFTED = new Set(["?", "!", "@", "#", "$", "%", "^", "&", "*", "(", ")", "_", "+", "{", "}", "|", ":", '"', "<", ">", "~"]);

/** matchCombo: whether a key event is this combo. mod means ⌘ on a Mac and
 *  Ctrl elsewhere; the other modifier must be up. */
export function matchCombo(c: Combo, e: KeyLike, mac: boolean): boolean {
  const key = e.key.toLowerCase();
  if (key !== c.key) {
    return false;
  }
  const mod = mac ? e.metaKey : e.ctrlKey;
  const other = mac ? e.ctrlKey : e.metaKey;
  if (mod !== c.mod || other || e.altKey !== c.alt) {
    return false;
  }
  if (SHIFTED.has(c.key)) {
    return true;
  }
  return e.shiftKey === c.shift;
}

/** isMac: the platform convention for mod (⌘ or Ctrl). */
export function isMac(platform: string | undefined): boolean {
  return /mac|iphone|ipad/i.test(platform ?? "");
}

const GLYPH: Record<string, string> = {
  escape: "Esc",
  enter: "↵",
  " ": "Space",
  arrowup: "↑",
  arrowdown: "↓",
  arrowleft: "←",
  arrowright: "→",
  backspace: "⌫",
  delete: "Del",
  tab: "Tab",
};

/** formatKeys renders a spec for tooltips and the sheet: ⌘K on a Mac,
 *  Ctrl K elsewhere; a chord shows both steps ("G then T" as ["G", "T"]). */
export function formatKeys(spec: string, mac: boolean): string[] {
  return parseKeys(spec).map((c) => {
    const parts: string[] = [];
    if (c.mod) {
      parts.push(mac ? "⌘" : "Ctrl");
    }
    if (c.alt) {
      parts.push(mac ? "⌥" : "Alt");
    }
    if (c.shift) {
      parts.push(mac ? "⇧" : "Shift");
    }
    const k = GLYPH[c.key] ?? (c.key.length === 1 ? c.key.toUpperCase() : c.key);
    parts.push(k);
    return mac ? parts.join("") : parts.join(" ");
  });
}

/** isTextTarget: an element where typed characters belong to the field. */
export function isTextTarget(el: { tagName?: string; isContentEditable?: boolean; getAttribute?: (n: string) => string | null } | null): boolean {
  if (!el || !el.tagName) {
    return false;
  }
  const tag = el.tagName.toUpperCase();
  if (tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable) {
    return true;
  }
  if (tag === "INPUT") {
    const type = (el.getAttribute?.("type") ?? "text").toLowerCase();
    return !["checkbox", "radio", "button", "submit", "reset", "range", "color"].includes(type);
  }
  return false;
}

export interface Shortcut {
  id: string;
  keys: string;
  /** label: what it does, shown in the sheet and the palette. */
  label: string;
  /** group: the heading in the sheet (Global, Lists and boards, Record…). */
  group: string;
  run: (e: KeyLike) => void;
  /** allowInInput: fire even while typing (⌘K, Esc). Default: only for
   *  combos with mod, and for Escape. */
  allowInInput?: boolean;
  /** when: the shortcut applies only while this returns true. */
  when?: () => boolean;
  /** hidden: works but is not listed in the sheet. */
  hidden?: boolean;
  /** doc: listed in the sheet only; the component that registers it handles
   *  the key itself (focus-scoped keys of a table or a board). */
  doc?: boolean;
}

interface Entry {
  sc: Shortcut;
  keys: Keys;
  seq: number;
}

/** ShortcutRegistry dispatches key events to the most recently registered
 *  matching shortcut, so a focused list overrides the global map. */
export class ShortcutRegistry {
  private entries: Entry[] = [];
  private seq = 0;
  private pending: { combo: Combo; at: number } | null = null;
  private listeners = new Set<() => void>();
  private singles = true;

  constructor(
    private mac: boolean,
    private now: () => number = () => Date.now(),
  ) {}

  register(sc: Shortcut): () => void {
    const entry = { sc, keys: parseKeys(sc.keys), seq: ++this.seq };
    this.entries.push(entry);
    this.emit();
    return () => {
      this.entries = this.entries.filter((e) => e !== entry);
      this.emit();
    };
  }

  /** setSingleKeys turns the shortcuts without a modifier (single letters,
   *  "?", "[" and the "G" chords) on or off (WCAG 2.1.4); ⌘ combos and
   *  Escape keep working. */
  setSingleKeys(on: boolean) {
    if (this.singles !== on) {
      this.singles = on;
      this.pending = null;
      this.emit();
    }
  }

  singleKeys(): boolean {
    return this.singles;
  }

  subscribe(fn: () => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private ver = 0;

  /** version changes on every register and unregister (for useSyncExternalStore). */
  version(): number {
    return this.ver;
  }

  private emit() {
    this.ver++;
    for (const fn of this.listeners) {
      fn();
    }
  }

  /** pendingChord: the first step of a chord waiting for its second key. */
  pendingChord(): Combo | null {
    if (this.pending && this.now() - this.pending.at > CHORD_MS) {
      this.pending = null;
    }
    return this.pending?.combo ?? null;
  }

  /** handle runs the shortcut for an event; it returns true when the event
   *  was consumed (the caller then prevents the default). */
  handle(e: KeyLike, inText: boolean): boolean {
    if (["shift", "control", "alt", "meta"].includes(e.key.toLowerCase())) {
      return false;
    }
    const usable = (en: Entry) => {
      if (en.sc.doc) {
        return false;
      }
      if (en.sc.when && !en.sc.when()) {
        return false;
      }
      if (!this.singles && isSingleKey(en.keys)) {
        return false;
      }
      if (!inText) {
        return true;
      }
      if (en.sc.allowInInput !== undefined) {
        return en.sc.allowInInput;
      }
      const first = en.keys[0];
      return en.keys.length === 1 && (first.mod || first.key === "escape");
    };
    const ordered = [...this.entries].sort((a, b) => b.seq - a.seq).filter(usable);
    const prefix = this.pendingChord();
    if (prefix) {
      this.pending = null;
      const hit = ordered.find((en) => en.keys.length === 2 && sameCombo(en.keys[0], prefix) && matchCombo(en.keys[1], e, this.mac));
      if (hit) {
        hit.sc.run(e);
        return true;
      }
    }
    const single = ordered.find((en) => en.keys.length === 1 && matchCombo(en.keys[0], e, this.mac));
    const starts = ordered.find((en) => en.keys.length === 2 && matchCombo(en.keys[0], e, this.mac));
    // A chord prefix waits for its second key only when no single shortcut
    // uses the same combo; otherwise the single runs at once.
    if (starts && !inText && !single) {
      this.pending = { combo: starts.keys[0], at: this.now() };
      return true;
    }
    if (single) {
      single.sc.run(e);
      return true;
    }
    return false;
  }

  /** list: the visible shortcuts grouped for the sheet, in registration order,
   *  one entry per id (a later registration of the same id replaces it). */
  list(): { group: string; items: Shortcut[] }[] {
    const byId = new Map<string, Shortcut>();
    for (const en of this.entries) {
      if (!en.sc.hidden) {
        byId.set(en.sc.id, en.sc);
      }
    }
    const groups = new Map<string, Shortcut[]>();
    for (const sc of byId.values()) {
      groups.set(sc.group, [...(groups.get(sc.group) ?? []), sc]);
    }
    return [...groups.entries()].map(([group, items]) => ({ group, items }));
  }
}

/** isSingleKey: a shortcut typed without a modifier, which speech input
 *  can trigger by accident: a letter, a sign or a chord of them. Escape,
 *  Enter and the arrows are not characters and stay on. */
export function isSingleKey(keys: Keys): boolean {
  const k = keys[0];
  if (!k || k.mod || k.alt) {
    return false;
  }
  return keys.length > 1 || k.key.length === 1;
}

function sameCombo(a: Combo, b: Combo): boolean {
  return a.key === b.key && a.alt === b.alt && a.shift === b.shift && a.mod === b.mod;
}
