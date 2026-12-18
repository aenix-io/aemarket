import { describe, expect, it } from "vitest";

import { changeCount, foldDiff, textDiff, wordDiff } from "./diff";

describe("wordDiff", () => {
  it("marks only the changed words and keeps the spaces", () => {
    expect(wordDiff("the quick brown fox", "the slow brown fox")).toEqual([
      { op: "same", text: "the " },
      { op: "del", text: "quick" },
      { op: "add", text: "slow" },
      { op: "same", text: " brown fox" },
    ]);
  });
});

describe("textDiff", () => {
  it("is empty of changes for the same text", () => {
    expect(changeCount(textDiff("a\nb", "a\nb"))).toBe(0);
  });
  it("pairs a rewritten line and keeps added and removed ones apart", () => {
    const d = textDiff("title\n\nold line\nkept\ngone", "title\n\nnew line\nkept\nadded one\nadded two");
    expect(d.map((l) => l.kind)).toEqual(["same", "same", "change", "same", "change", "add"]);
    expect(changeCount(d)).toBe(3);
  });
  it("aligns a long text with one change cheaply", () => {
    const before = Array.from({ length: 3000 }, (_, i) => `line ${i}`).join("\n");
    const after = before.replace("line 1500", "line fifteen hundred");
    const d = textDiff(before, after);
    expect(changeCount(d)).toBe(1);
  });
});

describe("foldDiff", () => {
  it("keeps context around changes and folds the rest", () => {
    const before = Array.from({ length: 20 }, (_, i) => `l${i}`).join("\n");
    const after = before.replace("l10", "L10");
    const f = foldDiff(textDiff(before, after), 2);
    expect(f.map((b) => b.kind)).toEqual(["skip", "lines", "skip"]);
    expect(f[0]).toEqual({ kind: "skip", count: 8 });
    expect(f[1].kind === "lines" && f[1].from).toBe(9);
  });
});
