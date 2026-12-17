// Pure rules behind the UX and accessibility fixes: header tabs that fold
// into More, single-key shortcuts that can be turned off, deletes that
// commit when their toast leaves, the unsaved-changes dialog, the palette's
// server results and Create step, and the account menu.

import { describe, expect, it, vi } from "vitest";

import { createStep, recordHref } from "../crm/commands";
import { accountItems } from "../ui/AccountMenu";
import { fitTabs } from "../ui/AppShell";
import { isSingleKey, parseKeys, ShortcutRegistry, type KeyLike } from "../ui/keys";
import { merge, prefixKinds, rank, type Command } from "../ui/palette";
import { rowHelp } from "../ui/RecordFields";
import { leaveText, UnsavedRegistry } from "../ui/Unsaved";
import { dueDeletes, UndoStack, type PendingDelete, type ToastQueue } from "../ui/undo";

const key = (k: string, over: Partial<KeyLike> = {}): KeyLike => ({ key: k, metaKey: false, ctrlKey: false, shiftKey: false, altKey: false, ...over });

describe("fitTabs", () => {
  it("shows every tab when they fit", () => {
    expect(fitTabs([50, 50, 50], 200, 40, 1)).toEqual({ shown: [0, 1, 2], hidden: [] });
  });

  it("moves the tabs that do not fit into More and keeps the active one", () => {
    // 200 px, More takes 40: room for two 50 px tabs plus the active one
    expect(fitTabs([50, 50, 50, 50, 50], 200, 40, 4)).toEqual({ shown: [0, 1, 4], hidden: [2, 3] });
  });

  it("keeps the active tab even when nothing else fits", () => {
    expect(fitTabs([120, 120, 120], 100, 40, 2)).toEqual({ shown: [2], hidden: [0, 1] });
  });
});

describe("single-key shortcuts", () => {
  it("counts letters, signs and chords as single keys, not modifiers or Escape", () => {
    expect(isSingleKey(parseKeys("c"))).toBe(true);
    expect(isSingleKey(parseKeys("?"))).toBe(true);
    expect(isSingleKey(parseKeys("g d"))).toBe(true);
    expect(isSingleKey(parseKeys("mod+k"))).toBe(false);
    expect(isSingleKey(parseKeys("alt+up"))).toBe(false);
    expect(isSingleKey(parseKeys("escape"))).toBe(false);
  });

  it("ignores single keys while they are off and keeps ⌘K working", () => {
    const reg = new ShortcutRegistry(true);
    const c = vi.fn();
    const k = vi.fn();
    reg.register({ id: "c", keys: "c", label: "Create", group: "G", run: c });
    reg.register({ id: "k", keys: "mod+k", label: "Palette", group: "G", run: k });
    reg.setSingleKeys(false);
    expect(reg.singleKeys()).toBe(false);
    expect(reg.handle(key("c"), false)).toBe(false);
    expect(reg.handle(key("k", { metaKey: true }), false)).toBe(true);
    expect(c).not.toHaveBeenCalled();
    expect(k).toHaveBeenCalledTimes(1);
    reg.setSingleKeys(true);
    expect(reg.handle(key("c"), false)).toBe(true);
    expect(c).toHaveBeenCalledTimes(1);
  });
});

describe("soft deletes", () => {
  const pd = (toastId: number): PendingDelete => ({ toastId, undoId: toastId, commit: async () => undefined, restore: () => undefined, label: `x${toastId}` });

  it("commits the deletes whose toast has left the queue", () => {
    const q = { items: [{ id: 2 }], paused: false } as unknown as ToastQueue;
    expect(dueDeletes([pd(1), pd(2)], q).map((p) => p.toastId)).toEqual([1]);
  });

  it("forgets an undo entry once its delete has been committed", () => {
    const s = new UndoStack();
    const a = s.push("a", () => undefined);
    s.push("b", () => undefined);
    s.drop(a.id);
    expect(s.size()).toBe(1);
    expect(s.take()?.label).toBe("b");
  });
});

describe("unsaved changes", () => {
  it("names one place, or counts several", () => {
    const r = new UnsavedRegistry();
    expect(r.dirty()).toBe(false);
    r.set(1, { label: "The pipeline" });
    expect(r.dirty()).toBe(true);
    expect(leaveText(r.list())).toBe("The pipeline has changes that are not saved.");
    r.set(2, { label: "Products" });
    expect(leaveText(r.list())).toBe("2 places on this page have changes that are not saved: The pipeline, Products.");
    r.set(1, null);
    r.set(2, null);
    expect(r.dirty()).toBe(false);
  });
});

describe("the palette", () => {
  it("limits the search by the prefix", () => {
    expect(prefixKinds("$cig")).toEqual(["deal"]);
    expect(prefixKinds("@ann")).toEqual(["person"]);
    expect(prefixKinds(">new")).toEqual([]);
    expect(prefixKinds("cig")).toBeNull();
  });

  it("lists a record once when it is found locally and on the server", () => {
    const local: Command[] = [{ id: "company:1", label: "Acme", kind: "company" }];
    const remote: Command[] = [
      { id: "company:1", label: "Acme (server)", kind: "company", found: true },
      { id: "deal:9", label: "Acme PoC", kind: "deal", found: true },
    ];
    expect(merge(local, remote).map((c) => c.label)).toEqual(["Acme", "Acme PoC"]);
  });

  it("keeps a server hit the local match does not see (accents, email)", () => {
    const all: Command[] = [{ id: "person:1", label: "Jürgen Müller", kind: "person", found: true }];
    expect(rank(all, "muller", []).flatMap((g) => g.items).map((c) => c.id)).toEqual(["person:1"]);
  });

  it("puts the open record's create commands first in the Create step", () => {
    const all: Command[] = [
      { id: "new-deal", label: "New deal", create: true },
      { id: "not-create", label: "Go to deals" },
      { id: "deal:1:note", label: "Log note", create: true, context: true },
    ];
    const items = createStep(all).steps!();
    expect(items.map((c) => c.id)).toEqual(["deal:1:note", "new-deal"]);
    expect(items.every((c) => !c.context)).toBe(true);
  });

  it("opens a found record on its page or in the panel", () => {
    expect(recordHref("deal", "d1")).toBe("/crm/deals/d1");
    expect(recordHref("deal", "d1", true)).toBe("/crm/deals?deal=d1");
    expect(recordHref("form", "f1")).toContain("f1");
  });
});

describe("the account menu", () => {
  it("offers the theme, the single-key switch, the sheet and sign out", () => {
    const onTheme = vi.fn();
    const setSingle = vi.fn();
    const items = accountItems({ login: "alice", theme: "system", onTheme, signOut: () => undefined }, true, setSingle, () => undefined);
    expect(items.map((i) => i.id)).toEqual(["who", "sep-who", "theme", "single-keys", "sheet", "sep-out", "signout"]);
    items.find((i) => i.id === "theme")!.items!.find((i) => i.id === "theme-dark")!.run!();
    expect(onTheme).toHaveBeenCalledWith("dark");
    items.find((i) => i.id === "single-keys")!.run!();
    expect(setSingle).toHaveBeenCalledWith(false);
  });
});

describe("field rows", () => {
  it("tell a screen reader how to edit and move them", () => {
    expect(rowHelp(true, true)).toBe("Enter edits the value. Shift F10 opens the field menu, Alt with an arrow moves the field.");
    expect(rowHelp(false, false, "Set by the stage.")).toBe("Set by the stage.");
    expect(rowHelp(false, false)).toBeUndefined();
  });
});
