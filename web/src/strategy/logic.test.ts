import { describe, expect, it } from "vitest";

import { changesOf, formOf, formatValue, parseNumber, skippedText, sparkValues, waterfall } from "./logic";
import { factsFixture } from "./fixture";

describe("the strategy's helpers", () => {
  it("read a value in its unit", () => {
    expect(formatValue(undefined, "usd")).toBe("—");
    expect(formatValue(1250000, "usd")).toBe("$1.25M");
    expect(formatValue(-80000, "usd")).toBe("-$80K");
    expect(formatValue(5000, "usd")).toBe("$5,000");
    expect(formatValue(0.9, "percent")).toMatch(/90/);
    expect(formatValue(3, "count")).toBe("3");
    expect(formatValue(12, "days")).toBe("12 days");
  });

  it("read typed numbers with spaces, commas and units", () => {
    expect(parseNumber("")).toBeNull();
    expect(parseNumber("1 250 000")).toBe(1250000);
    expect(parseNumber("1,250,000")).toBe(1250000);
    expect(parseNumber("$900000")).toBe(900000);
    expect(parseNumber("92,5")).toBe(92.5);
    expect(parseNumber("90%")).toBe(90);
    expect(parseNumber("a lot")).toBeNaN();
  });

  it("say what the left-out deals lack", () => {
    expect(skippedText(undefined)).toBe("");
    expect(skippedText({ amount: 2, source: 0, type: 1, partner: 0 })).toBe("Left out: 1 deal without a deal type, 2 deals without an amount.");
  });

  it("stack the bridge into a waterfall that ends at the sum", () => {
    const bars = waterfall([
      { id: "start", title: "Start", kind: "start", planned: 1000 },
      { id: "loss", title: "Loss", kind: "loss", planned: -100 },
      { id: "gain", title: "Gain", kind: "gain", planned: 600 },
    ], 1200);
    expect(bars.map((b) => [b.from, b.to])).toEqual([[0, 1000], [1000, 900], [900, 1500], [0, 1500]]);
    expect(bars[3].fact).toBe(1200);
  });

  it("carry the last value through months without one", () => {
    expect(sparkValues({ series: [{ month: "a", value: null }, { month: "b", value: 2 }, { month: "c", value: null }, { month: "d", value: 5 }] })).toEqual([2, 2, 5]);
  });

  it("send only what the month's form changed, percentages as fractions", () => {
    const v = factsFixture();
    const f = formOf(v);
    expect(f.metrics.arr.value).toBe("1250000");
    expect(changesOf(v, f).input).toEqual({});
    f.metrics.grr.value = "92";
    f.metrics.arr.value = "";
    f.milestones["engineering.alpha.install"] = { done: true, date: "2027-05-10", evidence: "", note: "" };
    f.milestones.newsletter = { done: false, date: "", evidence: "", note: "" };
    expect(changesOf(v, f).input).toEqual({
      metrics: { grr: { value: 0.92 }, arr: null },
      milestones: { "engineering.alpha.install": { done: true, date: "2027-05-10" }, newsletter: null },
    });
    f.metrics.grr.value = "ninety";
    expect(changesOf(v, f).bad).toEqual(["grr"]);
  });
});
