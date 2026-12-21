import { describe, expect, it } from "vitest";

import { boardOf, bucketLabel, chunks, lastLabel, compareRange, delta, monthLabels, moneyFormat, pct, periodRange, rangeLabel, sourceLabel, spanDays, weekLabel } from "./dashboard";

const TODAY = "2026-12-17";

describe("periods", () => {
  it("covers this week from Monday, this month, quarter and year up to today", () => {
    expect(periodRange("this_week", TODAY)).toEqual({ from: "2026-12-14", to: TODAY });
    expect(periodRange("this_month", TODAY)).toEqual({ from: "2026-12-01", to: TODAY });
    expect(periodRange("this_quarter", TODAY)).toEqual({ from: "2026-10-01", to: TODAY });
    expect(periodRange("this_year", TODAY)).toEqual({ from: "2026-01-01", to: TODAY });
  });

  it("covers the last days, the last month and the last quarter whole", () => {
    expect(periodRange("last_30", TODAY)).toEqual({ from: "2026-11-18", to: TODAY });
    expect(spanDays(periodRange("last_30", TODAY))).toBe(30);
    expect(periodRange("last_month", TODAY)).toEqual({ from: "2026-11-01", to: "2026-11-30" });
    expect(periodRange("last_quarter", TODAY)).toEqual({ from: "2026-07-01", to: "2026-09-30" });
  });

  it("keeps a custom range in order", () => {
    expect(periodRange("custom", TODAY, { from: "2026-05-01", to: "2026-03-01" })).toEqual({ from: "2026-03-01", to: "2026-05-01" });
  });
});

describe("comparison", () => {
  it("compares a run of days with as many days just before it", () => {
    expect(compareRange({ from: "2026-11-18", to: TODAY }, "previous", "last_30")).toEqual({ from: "2026-10-19", to: "2026-11-17" });
  });

  it("compares a month or quarter so far with the same days of the one before", () => {
    expect(compareRange({ from: "2026-12-01", to: TODAY }, "previous", "this_month")).toEqual({ from: "2026-11-01", to: "2026-11-17" });
    expect(compareRange({ from: "2026-10-01", to: TODAY }, "previous", "this_quarter")).toEqual({ from: "2026-07-01", to: "2026-09-17" });
    expect(compareRange({ from: "2026-11-01", to: "2026-11-30" }, "previous", "last_month")).toEqual({ from: "2026-10-01", to: "2026-10-31" });
  });

  it("compares with the same days a year earlier, or not at all", () => {
    expect(compareRange({ from: "2026-12-01", to: TODAY }, "year")).toEqual({ from: "2025-12-01", to: "2025-12-17" });
    expect(compareRange({ from: "2026-12-01", to: TODAY }, "none")).toBeNull();
  });
});

describe("delta", () => {
  it("gives percent for amounts and counts, with a tone that follows the metric", () => {
    expect(delta(150, 100, "amount")).toEqual({ text: "▲ 50%", tone: "good" });
    expect(delta(150, 100, "amount", false)).toEqual({ text: "▲ 50%", tone: "bad" });
    expect(delta(80, 100, "count")).toEqual({ text: "▼ 20%", tone: "bad" });
    expect(delta(5, 0, "count")).toEqual({ text: "▲ up from 0", tone: "good" });
    expect(delta(0, 0, "count")).toEqual({ text: "No change", tone: "flat" });
  });

  it("gives points for rates and days for cycles", () => {
    expect(delta(0.35, 0.3, "rate")).toEqual({ text: "▲ 5 pts", tone: "good" });
    expect(delta(40, 30, "days", false)).toEqual({ text: "▲ 10 days", tone: "bad" });
  });

  it("gives nothing without a comparison", () => {
    expect(delta(1, null, "amount")).toBeNull();
    expect(delta(undefined, 1, "amount")).toBeNull();
  });
});

describe("labels", () => {
  it("names months with the year only when they cross one", () => {
    expect(monthLabels(["2026-11", "2026-12"])).toEqual(["Nov", "Dec"]);
    expect(monthLabels(["2026-12", "2027-01"])).toEqual(["Dec 2026", "Jan 2027"]);
  });

  it("names forecast buckets, weeks and ranges", () => {
    expect(bucketLabel("undated")).toBe("No date");
    expect(bucketLabel("overdue")).toBe("Overdue");
    expect(weekLabel("2026-04-13")).toBe("13 Apr");
    expect(rangeLabel({ from: "2026-07-01", to: TODAY })).toBe("1 Jul – 17 Dec 2026");
    expect(rangeLabel({ from: "2025-12-01", to: "2026-01-31" })).toBe("1 Dec 2025 – 31 Jan 2026");
  });

  it("formats money, rates and sources", () => {
    expect(moneyFormat("EUR").compact(1_250_000)).toBe("€1.3m");
    expect(moneyFormat("USD").exact(1234.4)).toBe("$1,234");
    expect(pct(0.4567)).toBe("46%");
    expect(pct(null)).toBe("—");
    expect(sourceLabel("inbound")).toBe("Inbound");
    expect(sourceLabel("web_form")).toBe("Web form");
  });

  it("splits long id lists into chunks", () => {
    expect(chunks([1, 2, 3, 4, 5], 2)).toEqual([[1, 2], [3, 4], [5]]);
  });
});

describe("boards", () => {
  it("opens the board a link names, and an old board's new home", () => {
    expect(boardOf(undefined)).toBe("overview");
    expect(boardOf("pipeline")).toBe("pipeline");
    expect(boardOf("forecast")).toBe("pipeline");
    expect(boardOf("bookings")).toBe("results");
    expect(boardOf("conversion")).toBe("results");
    expect(boardOf("sources")).toBe("inbound");
    expect(boardOf("forms")).toBe("inbound");
    expect(boardOf("hygiene")).toBe("quality");
    expect(boardOf("nonsense")).toBe("overview");
  });
});

describe("last activity", () => {
  it("says how long ago and what it was", () => {
    expect(lastLabel(null)).toBe("nothing recorded");
    expect(lastLabel(0, "call")).toBe("call today");
    expect(lastLabel(1)).toBe("yesterday");
    expect(lastLabel(12, "email")).toBe("email 12 days ago");
  });
});
