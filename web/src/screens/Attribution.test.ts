import { describe, expect, it } from "vitest";

import { periodRange, touchWords } from "./Attribution";

describe("attribution", () => {
  it("reads the periods ending today", () => {
    expect(periodRange("30", "2026-12-18")).toEqual(["2026-11-19", "2026-12-18"]);
    expect(periodRange("90", "2026-03-01")).toEqual(["2025-12-02", "2026-03-01"]);
    expect(periodRange("quarter", "2026-12-18")).toEqual(["2026-10-01", "2026-12-18"]);
    expect(periodRange("year", "2026-12-18")).toEqual(["2026-01-01", "2026-12-18"]);
  });
  it("names a touch by its channel and what of it", () => {
    expect(touchWords({ channel: "Outreach sequences", detail: "Multithread" })).toBe("Outreach sequences: Multithread");
    expect(touchWords({ channel: "Not attributed" })).toBe("Not attributed");
  });
});
