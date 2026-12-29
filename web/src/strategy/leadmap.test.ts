import { describe, expect, it } from "vitest";

import { leadQueryString } from "./api";
import { leadMapFixture } from "./fixture";
import { activeFilters, cellIds, channelColour, flowLayout, groupFilter, heat, timelineLayout, withFilter } from "./leadmap";

describe("the lead map's helpers", () => {
  it("write the filters as the route reads them", () => {
    expect(leadQueryString({ unit: "deals" })).toBe("");
    const q = withFilter(withFilter({ unit: "companies", from: "2026-01-01" }, "cohorts", "expo-eu"), "levels", "2");
    expect(leadQueryString(q)).toBe("?from=2026-01-01&unit=companies&cohorts=expo-eu&levels=2");
    expect(activeFilters(q)).toBe(3);
    expect(withFilter(q, "cohorts", null).cohorts).toBeUndefined();
    expect(groupFilter({ unit: "deals" }, "months", "2026-02")).toEqual({ unit: "deals", from: "2026-02-01", to: "2026-02-28" });
    expect(groupFilter({ unit: "deals" }, "months", "none")).toEqual({ unit: "deals" });
  });

  it("give the unmarked channel grey and the others the palette in order", () => {
    const m = leadMapFixture();
    expect(channelColour(m, "unknown")).toBe("var(--opt-gray)");
    expect(channelColour(m, "events")).toBe("var(--opt-blue)");
    expect(channelColour(m, "partners")).toBe("var(--opt-teal)");
  });

  it("open a company cell with the deals of those companies", () => {
    const m = leadMapFixture();
    expect(cellIds(m, { count: 1, company_ids: ["acme"] })).toEqual({ ids: ["a1"], companyIds: ["acme"] });
    expect(cellIds(m, { count: 2, deal_ids: ["l1", "l2"] })).toEqual({ ids: ["l1", "l2"] });
    expect(heat(0, 10)).toBe(0);
    expect(heat(10, 10)).toBe(1);
  });

  it("lay out the flow with every band between its nodes, as wide as its count", () => {
    const lay = flowLayout(leadMapFixture(), 900, 300);
    const cols = [0, 1, 2].map((c) => lay.nodes.filter((n) => n.col === c).map((n) => n.id));
    expect(cols).toEqual([["events", "partners", "unknown"], ["expo-eu", "ws", "none"], ["0", "1", "2"]]);
    expect(lay.bands).toHaveLength(9);
    for (const b of lay.bands) {
      expect(b.y0).toBeGreaterThanOrEqual(b.from.y);
      expect(b.y0).toBeLessThanOrEqual(b.from.y + b.from.h + 0.001);
      expect(b.y1).toBeLessThanOrEqual(b.to.y + b.to.h + 0.001);
    }
    const one = lay.bands.find((b) => b.link.count === 1)!;
    const two = lay.bands.find((b) => b.link.count === 2)!;
    expect(two.w).toBeCloseTo(one.w * 2);
    for (const n of lay.nodes) {
      expect(n.y + n.h).toBeLessThanOrEqual(300);
    }
  });

  it("lay out the weeks under the events, with spans that do not overlap in a row", () => {
    const lay = timelineLayout(leadMapFixture(), 900);
    expect(lay.bars).toHaveLength(3);
    expect(lay.bars[1].parts.map((p) => p.channel)).toEqual(["events", "partners"]);
    expect(lay.bars[0].x).toBeLessThan(lay.bars[1].x);
    const [eu, ws] = lay.spans;
    expect(eu.x1).toBeLessThan(ws.x0);
    expect(lay.months.length).toBeGreaterThan(6);
    expect(lay.max).toBe(2);
  });
});
