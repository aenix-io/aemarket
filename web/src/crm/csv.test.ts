import { describe, expect, it } from "vitest";

import { csvCell, csvName, toCsv } from "./csv";
import { fxMissingText, fxText, periodRange, ratesText } from "./dashboard";
import { fxTableOf } from "../screens/Settings";

describe("CSV", () => {
  it("quotes what needs quoting and keeps numbers to cents", () => {
    expect(csvCell("Acme, Inc.")).toBe('"Acme, Inc."');
    expect(csvCell('He said "no"')).toBe('"He said ""no"""');
    expect(csvCell(1234.5678)).toBe("1234.57");
    expect(csvCell(null)).toBe("");
    expect(csvCell("=SUM(A1)")).toBe("'=SUM(A1)");
    expect(toCsv([["Stage", "Deals"], ["Demo", 3]])).toBe("Stage,Deals\r\nDemo,3\r\n");
  });

  it("names the file after the block and the period", () => {
    expect(csvName("Open pipeline by stage", "2026-07-01", "2026-12-17")).toBe("open-pipeline-by-stage_2026-07-01_2026-12-17.csv");
    expect(csvName("Lost: No budget")).toBe("lost-no-budget.csv");
  });
});

describe("rates", () => {
  it("says which rate converted a deal and since when", () => {
    expect(fxText({ currency: "EUR", report: "USD", rate: 1.08, set_on: "2026-12-02", fixed: true }, "won")).toBe(
      "Converted to USD at 1.08, the rate fixed when the deal was won on 2 December 2026.",
    );
    expect(fxText({ currency: "EUR", report: "USD", rate: 1.25, set_on: "2026-04-09" }, "open")).toBe("Converted to USD at 1.25, the rate set in Settings on 9 April 2026.");
    expect(fxText({ currency: "USD", report: "USD", rate: 1 })).toBeNull();
    expect(fxText({ currency: "GBP", report: "USD", rate: 1, missing: true })).toContain("counts at par in USD");
  });

  it("lists the dashboard's rates and the currencies without one", () => {
    expect(ratesText([{ currency: "EUR", rate: 1.08, set_on: "2026-04-09", table_deals: 2, fixed_deals: 1 }], "USD")).toBe(
      "Open deals are converted to USD at the rates of the settings: EUR at 1.08, set on 9 April 2026. One closed deal is converted at the rate fixed when it closed.",
    );
    expect(ratesText([], "USD")).toBeNull();
    expect(fxMissingText({ currency: "GBP", deals: 1 }, "USD")).toBe("1 deal in GBP has no rate, so its amount counts at par with USD.");
  });

  it("checks the table before it is saved: an empty rate removes, a rate is above 0", () => {
    expect(fxTableOf([{ code: "eur", rate: "1.08" }, { code: "GBP", rate: "" }])).toEqual({ table: { EUR: 1.08 }, errors: {} });
    expect(fxTableOf([{ code: "CHF", rate: "0" }]).errors[0]).toContain("above 0");
    expect(fxTableOf([{ code: "CHF", rate: "-1" }]).errors[0]).toContain("above 0");
    expect(fxTableOf([{ code: "EU", rate: "1" }]).errors[0]).toContain("three-letter");
    expect(fxTableOf([{ code: "EUR", rate: "1" }, { code: "eur", rate: "2" }]).errors[1]).toContain("twice");
  });
});

describe("weeks", () => {
  it("starts this week on the workspace's week start", () => {
    expect(periodRange("this_week", "2026-12-17")).toEqual({ from: "2026-12-14", to: "2026-12-17" });
    expect(periodRange("this_week", "2026-12-17", undefined, "sunday")).toEqual({ from: "2026-12-13", to: "2026-12-17" });
    expect(periodRange("this_week", "2026-12-13", undefined, "sunday")).toEqual({ from: "2026-12-13", to: "2026-12-13" });
  });
});
