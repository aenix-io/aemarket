// The vectors shared with pkg/content (checks_vectors_test.go): the composer
// counts and checks what the backend does.

import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

import {
  blueskyFacets,
  characters,
  count,
  escapeLinkedIn,
  graphemes,
  lengthChecks,
  mastodonLength,
  seeMore,
  splitParagraphs,
  urls,
  utf8Length,
  xCost,
  xLength,
  type CheckAccount,
  type Facet,
} from "./checks";

interface VecText {
  text?: string;
  repeat?: string;
  times?: number;
  suffix?: string;
}

interface Vectors {
  counters: (VecText & {
    x?: number;
    mastodon?: number;
    graphemes?: number;
    characters?: number;
    bytes?: number;
    urls?: string[];
    linkedin_escaped?: string;
    see_more?: { shown: string; cut: boolean };
    see_more_len?: number;
    see_more_cut?: boolean;
    facets?: Facet[];
    split?: string[];
  })[];
  variants: {
    name: string;
    destination: string;
    parts: VecText[];
    fields?: Record<string, string>;
    first_comment?: string;
    account?: CheckAccount;
    codes: string[];
    x_cost?: number;
  }[];
}

const vectors: Vectors = JSON.parse(readFileSync(new URL("../../../pkg/content/testdata/check_vectors.json", import.meta.url), "utf8"));

const str = (t: VecText) => (t.repeat ? t.repeat.repeat(t.times ?? 0) + (t.suffix ?? "") : (t.text ?? ""));

describe("counter vectors", () => {
  for (const c of vectors.counters) {
    const s = str(c);
    it(s.slice(0, 30), () => {
      if (c.x !== undefined) expect(xLength(s)).toBe(c.x);
      if (c.mastodon !== undefined) expect(mastodonLength(s)).toBe(c.mastodon);
      if (c.graphemes !== undefined) expect(graphemes(s)).toBe(c.graphemes);
      if (c.characters !== undefined) expect(characters(s)).toBe(c.characters);
      if (c.bytes !== undefined) expect(utf8Length(s)).toBe(c.bytes);
      if (c.urls) expect(urls(s)).toEqual(c.urls);
      if (c.linkedin_escaped !== undefined) expect(escapeLinkedIn(s)).toBe(c.linkedin_escaped);
      if (c.see_more) expect(seeMore(s)).toEqual(c.see_more);
      if (c.see_more_len !== undefined) {
        const m = seeMore(s);
        expect([characters(m.shown), m.cut]).toEqual([c.see_more_len, c.see_more_cut]);
      }
      if (c.facets) expect(blueskyFacets(s)).toEqual(c.facets);
      if (c.split) expect(splitParagraphs(s)).toEqual(c.split);
    });
  }
});

describe("variant vectors", () => {
  for (const c of vectors.variants) {
    it(c.name, () => {
      const v = { destination: c.destination, parts: c.parts.map((p) => ({ text: str(p) })), fields: c.fields, first_comment: c.first_comment };
      const codes = lengthChecks(v, c.account).map((x) => x.code).sort();
      expect(codes).toEqual([...c.codes].sort());
      if (c.x_cost !== undefined) expect(xCost(v)).toBeCloseTo(c.x_cost, 9);
    });
  }
});

describe("count", () => {
  it("counts in each destination's unit", () => {
    expect(count("x", "a https://example.com", { premium: true })).toEqual({ n: 25, limit: 25000, unit: "weighted" });
    expect(count("mastodon", "abc", { max_characters: 1000 }).limit).toBe(1000);
    expect(count("bluesky", "👍🏽").n).toBe(1);
    expect(count("habr", "x").limit).toBe(0);
  });
});
