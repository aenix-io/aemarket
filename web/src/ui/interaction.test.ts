import { describe, expect, it, vi } from "vitest";

import { DragSession, hitTest, insertionIndex, moveBetween, reorder, scrollSpeed, type DropTarget } from "./drag";
import { formatKeys, isTextTarget, matchCombo, parseKeys, ShortcutRegistry, type KeyLike } from "./keys";
import { place, step, trapNext, typeahead } from "./overlay";
import { EMPTY_QUEUE, toastReducer, UndoStack, visibleToasts } from "./undo";

const key = (k: string, mods: Partial<KeyLike> = {}): KeyLike => ({ key: k, metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, ...mods });

// A vertical list of three 40-px rows at x 0..200, y 0..120.
const rows = (n = 3) => Array.from({ length: n }, (_, i) => ({ x: 0, y: i * 40, w: 200, h: 40 }));

describe("drag and drop", () => {
  it("finds the insertion slot by the items' middles", () => {
    expect(insertionIndex(rows(), { x: 10, y: 5 }, "y")).toBe(0);
    expect(insertionIndex(rows(), { x: 10, y: 25 }, "y")).toBe(1);
    expect(insertionIndex(rows(), { x: 10, y: 200 }, "y")).toBe(3);
  });

  it("hit-tests the target under the pointer", () => {
    const targets: DropTarget[] = [
      { id: "a", rect: { x: 0, y: 0, w: 200, h: 120 }, items: rows(), axis: "y" },
      { id: "b", rect: { x: 220, y: 0, w: 200, h: 120 }, items: [], axis: "y" },
    ];
    expect(hitTest(targets, { x: 10, y: 50 })).toEqual({ target: "a", index: 1 });
    expect(hitTest(targets, { x: 300, y: 50 })).toEqual({ target: "b", index: 0 });
    expect(hitTest(targets, { x: 210, y: 50 })).toBeNull();
  });

  it("reorders a list by a simulated pointer drag", () => {
    // the dragged row (b, index 1) is left out of the measured items
    let list = ["a", "b", "c"];
    const targets = (): DropTarget[] => [{ id: "list", rect: { x: 0, y: 0, w: 200, h: 120 }, items: rows(2), axis: "y" }];
    const s = new DragSession("b", targets);
    expect(s.down({ x: 20, y: 60, t: 0 }).kind).toBe("none");
    expect(s.move({ x: 21, y: 61, t: 10 }).kind).toBe("none"); // under the 4-px threshold
    expect(s.move({ x: 20, y: 70, t: 20 }).kind).toBe("start");
    const moved = s.move({ x: 20, y: 75, t: 30 });
    expect(moved).toEqual({ kind: "move", hit: { target: "list", index: 2 } });
    const drop = s.up({ x: 20, y: 75, t: 40 });
    expect(drop).toEqual({ kind: "drop", hit: { target: "list", index: 2 } });
    if (drop.kind === "drop" && drop.hit) {
      list = reorder(list, list.indexOf("b"), drop.hit.index);
    }
    expect(list).toEqual(["a", "c", "b"]);
  });

  it("treats a press without movement as a click and Esc as a cancel", () => {
    const s = new DragSession("x", () => []);
    s.down({ x: 0, y: 0, t: 0 });
    expect(s.up({ x: 1, y: 1, t: 50 }).kind).toBe("click");
    s.down({ x: 0, y: 0, t: 0 });
    s.move({ x: 10, y: 0, t: 5 });
    expect(s.cancel().kind).toBe("cancel");
    expect(s.phase).toBe("idle");
  });

  it("needs a long press on touch, so a swipe still scrolls", () => {
    const swipe = new DragSession("x", () => []);
    swipe.down({ x: 0, y: 0, t: 0, pointerType: "touch" });
    expect(swipe.move({ x: 0, y: 30, t: 50 }).kind).toBe("cancel");
    const press = new DragSession("x", () => []);
    press.down({ x: 0, y: 0, t: 0, pointerType: "touch" });
    expect(press.hold(100).kind).toBe("none");
    expect(press.hold(260).kind).toBe("start");
  });

  it("auto-scrolls near the edges only", () => {
    const box = { x: 0, y: 0, w: 400, h: 400 };
    expect(scrollSpeed(box, { x: 200, y: 200 })).toEqual({ x: 0, y: 0 });
    expect(scrollSpeed(box, { x: 200, y: 395 }).y).toBeGreaterThan(0);
    expect(scrollSpeed(box, { x: 5, y: 200 }).x).toBeLessThan(0);
  });

  it("moves an element between lists", () => {
    expect(moveBetween({ a: [1, 2], b: [3] }, { list: "a", index: 0 }, { list: "b", index: 1 })).toEqual({ a: [2], b: [3, 1] });
    expect(moveBetween({ a: [1, 2, 3] }, { list: "a", index: 0 }, { list: "a", index: 2 })).toEqual({ a: [2, 3, 1] });
  });
});

describe("keyboard shortcuts", () => {
  it("parses combos and chords and formats them per platform", () => {
    expect(parseKeys("g t")).toHaveLength(2);
    expect(parseKeys("mod+k")[0].mod).toBe(true);
    expect(matchCombo(parseKeys("mod+k")[0], key("k", { metaKey: true }), true)).toBe(true);
    expect(matchCombo(parseKeys("mod+k")[0], key("k", { ctrlKey: true }), false)).toBe(true);
    expect(matchCombo(parseKeys("mod+k")[0], key("k", { ctrlKey: true }), true)).toBe(false);
    expect(formatKeys("mod+k", true).join("")).toContain("⌘");
    expect(formatKeys("mod+k", false).join(" ")).toContain("Ctrl");
  });

  it("runs the latest matching shortcut and ignores single keys in text fields", () => {
    const reg = new ShortcutRegistry(true);
    const a = vi.fn();
    const b = vi.fn();
    reg.register({ id: "a", keys: "j", label: "A", group: "G", run: a });
    const off = reg.register({ id: "b", keys: "j", label: "B", group: "G", run: b });
    expect(reg.handle(key("j"), false)).toBe(true);
    expect(b).toHaveBeenCalledTimes(1);
    expect(a).not.toHaveBeenCalled();
    off();
    reg.handle(key("j"), false);
    expect(a).toHaveBeenCalledTimes(1);
    expect(reg.handle(key("j"), true)).toBe(false);
  });

  it("waits for the second key of a chord within a second", () => {
    let now = 0;
    const reg = new ShortcutRegistry(true, () => now);
    const go = vi.fn();
    reg.register({ id: "gt", keys: "g t", label: "Go to tasks", group: "Go to", run: go });
    expect(reg.handle(key("g"), false)).toBe(true);
    expect(reg.pendingChord()).not.toBeNull();
    reg.handle(key("t"), false);
    expect(go).toHaveBeenCalledTimes(1);
    reg.handle(key("g"), false);
    now = 1500;
    reg.handle(key("t"), false);
    expect(go).toHaveBeenCalledTimes(1);
  });

  it("lists documented shortcuts in the sheet without running them", () => {
    const reg = new ShortcutRegistry(false);
    const run = vi.fn();
    reg.register({ id: "j", keys: "j", label: "Next row", group: "Lists", run, doc: true });
    reg.register({ id: "h", keys: "x", label: "Hidden", group: "Lists", run, hidden: true });
    expect(reg.handle(key("j"), false)).toBe(false);
    expect(reg.list()).toEqual([{ group: "Lists", items: [expect.objectContaining({ id: "j" })] }]);
  });

  it("recognises text fields", () => {
    expect(isTextTarget({ tagName: "INPUT" })).toBe(true);
    expect(isTextTarget({ tagName: "DIV", isContentEditable: true })).toBe(true);
    expect(isTextTarget({ tagName: "BUTTON" })).toBe(false);
  });
});

describe("floating layers", () => {
  it("flips a popover above its anchor when there is no room below", () => {
    const below = place({ x: 10, y: 10, w: 100, h: 20 }, { w: 200, h: 100 }, { w: 800, h: 600 });
    expect(below.side).toBe("bottom");
    const above = place({ x: 10, y: 560, w: 100, h: 20 }, { w: 200, h: 100 }, { w: 800, h: 600 });
    expect(above.side).toBe("top");
    expect(above.y + 100).toBeLessThanOrEqual(560);
  });

  it("moves through menu items, skipping disabled ones and wrapping", () => {
    const disabled = (i: number) => i === 1;
    expect(step(3, 0, 1, disabled)).toBe(2);
    expect(step(3, 2, 1, disabled)).toBe(0);
    expect(typeahead(["Edit", "Duplicate", "Delete"], "de", 0)).toBe(2);
    expect(trapNext(3, 2, false)).toBe(0);
    expect(trapNext(3, 0, true)).toBe(2);
  });
});

describe("undo and toasts", () => {
  it("keeps the last twenty changes and takes them back newest first", () => {
    const u = new UndoStack();
    for (let i = 0; i < 25; i++) {
      u.push(`c${i}`, () => undefined);
    }
    expect(u.size()).toBe(20);
    expect(u.take()?.label).toBe("c24");
  });

  it("shows three toasts, pauses on hover and expires the rest", () => {
    let q = EMPTY_QUEUE;
    for (let i = 1; i <= 4; i++) {
      q = toastReducer(q, { type: "add", id: i, spec: { text: `t${i}` } });
    }
    expect(visibleToasts(q).shown.map((t) => t.id)).toEqual([4, 3, 2]);
    expect(visibleToasts(q).more).toBe(1);
    q = toastReducer(q, { type: "pause" });
    q = toastReducer(q, { type: "tick", ms: 9000 });
    expect(q.items).toHaveLength(4);
    q = toastReducer(q, { type: "resume" });
    q = toastReducer(q, { type: "add", id: 5, spec: { text: "sticky", ms: 0 } });
    q = toastReducer(q, { type: "tick", ms: 9000 });
    expect(q.items.map((t) => t.id)).toEqual([5]);
  });
});
