import { afterEach, describe, expect, it } from "vitest";

import {
  configureFormat,
  count,
  csvSeparator,
  dayOf,
  displayUrl,
  formatAgo,
  formatClock,
  formatConverted,
  formatDateTime,
  formatDay,
  formatDayLong,
  formatDayRange,
  formatDue,
  formatMoney,
  formatMoneyCompact,
  formatMonth,
  formatNumber,
  formatNumberCompact,
  formatPartialDay,
  formatPercent,
  formatRelativeDay,
  formatTime,
  formatWhen,
  fromZoneInput,
  toZoneInput,
  noun,
  pluralOf,
  withZone,
  zoneName,
} from "./format";
import { parseAmount } from "./money";

const TODAY = "2026-12-17";
const NBSP = "\u00a0";

afterEach(() => configureFormat({ locale: "en-GB", timeZone: "UTC" }));

describe("calendar days", () => {
  it("writes a day without the year in today's year and with it otherwise", () => {
    configureFormat({ locale: "en-GB", timeZone: "Europe/Prague" });
    expect(formatDay("2026-12-18", TODAY)).toBe("18 Dec");
    expect(formatDay("2027-01-04", TODAY)).toBe("4 Jan 2027");
    expect(formatDay("2026-12-18", TODAY, { year: true })).toBe("18 Dec 2026");
    expect(formatDayLong("2027-01-15")).toBe("Friday, 15 January 2027");
  });

  it("follows the workspace's locale, not the browser's", () => {
    configureFormat({ locale: "en-US" });
    expect(formatDay("2026-12-18", TODAY)).toBe("Dec 18");
    configureFormat({ locale: "de-DE" });
    expect(formatDay("2026-12-18", TODAY)).toBe("18. Dez.");
  });

  it("says nearby days in words, the same words on every screen", () => {
    expect(formatRelativeDay("2026-12-17", TODAY)).toBe("today");
    expect(formatRelativeDay("2026-12-18", TODAY)).toBe("tomorrow");
    expect(formatRelativeDay("2026-12-16", TODAY)).toBe("yesterday");
    expect(formatRelativeDay("2026-12-20", TODAY)).toBe("in 3 days");
    expect(formatRelativeDay("2026-12-14", TODAY)).toBe("3 days ago");
    expect(formatRelativeDay("2026-12-30", TODAY)).toBe("30 Dec");
  });

  it("never shows a bare ISO date for ranges, months and partial dates", () => {
    expect(formatDayRange("2027-04-27", "2027-04-28", TODAY)).toMatch(/^27\s?–\s?28 Apr 2027$/);
    expect(formatDayRange("2026-12-20", undefined, TODAY)).toBe("20 Dec");
    expect(formatMonth("2026-12")).toBe("Dec 2026");
    expect(formatMonth("2027-01", true)).toBe("January 2027");
    expect(formatPartialDay("2026-12")).toBe("December 2026");
    expect(formatPartialDay("2027")).toBe("2027");
  });
});

describe("instants", () => {
  it("converts a UTC timestamp to the workspace's zone (R9-1)", () => {
    configureFormat({ locale: "en-GB", timeZone: "Europe/Prague" });
    expect(formatTime("2026-12-15T15:53:22Z")).toBe("16:53");
    expect(formatDateTime("2026-12-15T15:53:22Z", TODAY)).toBe("15 Dec, 16:53");
  });

  it("reads a time without a zone as already in the workspace's zone", () => {
    configureFormat({ locale: "en-GB", timeZone: "America/New_York" });
    expect(dayOf("2026-12-18T09:00:00")).toBe("2026-12-18");
    expect(formatTime("2026-12-18T09:00")).toBe("09:00");
    expect(formatTime("2026-12-18")).toBe("");
    expect(formatDateTime("2026-12-18", TODAY)).toBe("18 Dec");
    expect(formatWhen("2026-12-17", TODAY)).toBe("today");
    expect(formatDue("2026-12-18", "08:30", TODAY)).toBe("tomorrow 08:30");
    expect(formatDue("2026-12-30", undefined, TODAY)).toBe("30 Dec");
  });

  it("groups by the workspace's day, not the UTC one", () => {
    configureFormat({ locale: "en-GB", timeZone: "Europe/Prague" });
    expect(dayOf("2026-12-14T23:30:00Z")).toBe("2026-12-15");
    expect(dayOf("2026-07-14T22:30:00Z")).toBe("2026-07-15");
    expect(dayOf("2026-12-14")).toBe("2026-12-14");
  });

  it("uses the locale's clock", () => {
    configureFormat({ locale: "en-US", timeZone: "Europe/Prague" });
    expect(formatTime("2026-12-15T15:53:22Z")).toMatch(/^4:53\sPM$/);
    expect(formatClock("09:00")).toMatch(/^9:00\sAM$/);
    configureFormat({ locale: "en-GB", timeZone: "Europe/Prague" });
    expect(formatClock("09:00")).toBe("09:00");
  });

  it("says when relative to now", () => {
    configureFormat({ locale: "en-GB", timeZone: "Europe/Prague" });
    const now = new Date("2026-12-17T12:00:00Z");
    expect(formatAgo("2026-12-17T11:59:40Z", now, TODAY)).toBe("just now");
    expect(formatAgo("2026-12-17T11:00:00Z", now, TODAY)).toBe("1 hour ago");
    expect(formatAgo("2026-12-17T11:55:00Z", now, TODAY)).toBe("5 minutes ago");
    expect(formatAgo("2026-12-17T09:00:00Z", now, TODAY)).toBe("3 hours ago");
    expect(formatAgo("2026-12-14T09:00:00Z", now, TODAY)).toBe("3 days ago");
    expect(formatWhen("2026-12-17T09:00:00Z", TODAY)).toBe("10:00");
    expect(formatWhen("2026-12-16T09:00:00Z", TODAY)).toBe("yesterday 10:00");
  });

  it("reads and writes a datetime-local input in the workspace's zone", () => {
    configureFormat({ locale: "en-GB", timeZone: "Europe/Prague" });
    expect(fromZoneInput("2026-12-18T09:00")).toBe("2026-12-18T08:00:00.000Z");
    expect(fromZoneInput("2026-07-18T09:00")).toBe("2026-07-18T07:00:00.000Z");
    expect(toZoneInput("2026-12-18T08:00:00Z")).toBe("2026-12-18T09:00");
    configureFormat({ timeZone: "America/New_York" });
    expect(fromZoneInput("2026-12-18T09:00")).toBe("2026-12-18T14:00:00.000Z");
    expect(fromZoneInput("not a time")).toBe("");
  });

  it("names the zone where a time could be read in another one (R9-20)", () => {
    configureFormat({ locale: "en-GB", timeZone: "Europe/Prague" });
    expect(zoneName()).toBe("Prague time");
    expect(withZone("09:00")).toBe("09:00 Prague time");
    configureFormat({ timeZone: "America/New_York" });
    expect(zoneName()).toBe("New York time");
    configureFormat({ timeZone: "UTC" });
    expect(zoneName()).toBe("UTC");
  });

  it("falls back to en-GB for a tag the browser cannot format", () => {
    configureFormat({ locale: "zz-not a locale", timeZone: "Mars/Olympus" });
    expect(formatDay("2026-12-18", TODAY)).toBe("18 Dec");
  });
});

describe("numbers and money", () => {
  it("groups the same way everywhere (R9-4)", () => {
    expect(formatNumber(1600)).toBe("1,600");
    expect(formatNumber(3761)).toBe("3,761");
    expect(formatNumber(1.236, 2)).toBe("1.24");
    expect(formatMoney(60000, "USD")).toBe("$60,000");
    expect(formatMoney(93733.2, "USD")).toBe("$93,733");
    expect(formatMoney(-45000, "EUR")).toBe("−€45,000");
    expect(formatMoney(null, "EUR")).toBe("—");
    expect(formatMoney(1014000000, "USD")).toBe("$1,014,000,000");
  });

  it("compacts totals without printing 1000k", () => {
    expect(formatMoneyCompact(5_400_000, "USD")).toBe("$5.4m");
    expect(formatMoneyCompact(948_000, "USD")).toBe("$948k");
    expect(formatMoneyCompact(136_600, "USD")).toBe("$137k");
    expect(formatMoneyCompact(999_600, "EUR")).toBe("€1m");
    expect(formatMoneyCompact(950, "EUR")).toBe("€950");
    expect(formatNumberCompact(9_999)).toBe("9,999");
    expect(formatNumberCompact(25_000)).toBe("25k");
  });

  it("follows the locale for grouping and the decimal mark", () => {
    configureFormat({ locale: "en-US" });
    expect(formatMoneyCompact(1_500_000, "USD")).toBe("$1.5M");
    configureFormat({ locale: "de-DE" });
    expect(formatNumber(1600)).toBe("1.600");
    expect(formatMoney(157800, "EUR")).toBe(`157.800${NBSP}€`);
  });

  it("writes an unknown currency code in front of the number", () => {
    expect(formatMoney(5000, "XYZ1")).toBe("XYZ1 5,000");
  });

  it("writes percentages whole", () => {
    expect(formatPercent(0.929)).toBe("93%");
    expect(formatPercent(undefined)).toBe("—");
  });

  it("says that a converted amount is converted (R9-4)", () => {
    expect(formatConverted(93733.2, "USD", 0.594, "2026-12-03", TODAY)).toBe("≈ $93,733 at 0.594, the rate of 3 Dec 2026");
    expect(formatConverted(93733.2, "USD", 0.594)).toBe("≈ $93,733 at 0.594");
    expect(formatConverted(100, "USD", 1)).toBe("≈ $100");
  });

  it("reads a typed amount in a decimal-comma locale", () => {
    configureFormat({ locale: "de-DE" });
    expect(parseAmount("1.600")).toBe(1600);
    expect(parseAmount("1.600,50")).toBe(1600.5);
    expect(parseAmount("24k")).toBe(24000);
    configureFormat({ locale: "en-GB" });
    expect(parseAmount("1,600.50")).toBe(1600.5);
  });
});

describe("counted nouns (R9-19)", () => {
  it("agrees the noun with the number", () => {
    expect(count(1, "person")).toBe("1 person");
    expect(count(3, "person")).toBe("3 people");
    expect(count(1600, "company")).toBe("1,600 companies");
    expect(count(1, "deal")).toBe("1 deal");
    expect(count(0, "email")).toBe("0 emails");
    expect(count(2, "match", "matches")).toBe("2 matches");
    expect(noun(1, "is", "are")).toBe("is");
    expect(noun(2, "is", "are")).toBe("are");
    expect(pluralOf("box")).toBe("boxes");
    expect(pluralOf("reply")).toBe("replies");
    expect(pluralOf("day")).toBe("days");
  });
});

describe("addresses (R9-11)", () => {
  it("decodes percent-encoded letters for display", () => {
    expect(displayUrl("https://www.linkedin.com/in/%D0%BC%D0%B8%D1%85%D0%B0%D0%B8%D0%BB-808298159/")).toBe("linkedin.com/in/михаил-808298159");
    expect(displayUrl("https://example.com/a%2")).toBe("example.com/a%2");
  });
});

describe("CSV separator (R9-7)", () => {
  it("is a semicolon where the decimal mark is a comma", () => {
    expect(csvSeparator("en-GB")).toBe(",");
    expect(csvSeparator("en-US")).toBe(",");
    expect(csvSeparator("de-DE")).toBe(";");
    expect(csvSeparator("ru-RU")).toBe(";");
  });
});
