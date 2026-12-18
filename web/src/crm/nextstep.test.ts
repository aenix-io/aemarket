import { describe, expect, it } from "vitest";

import { dayChoices, nextMonday, nextWorkday, stepActivity, stepError, validTime } from "./nextstep";

describe("next step days", () => {
  it("skips the weekend for tomorrow", () => {
    expect(nextWorkday("2026-12-17")).toBe("2026-12-18"); // Thursday → Friday
    expect(nextWorkday("2026-12-18")).toBe("2026-12-21"); // Friday → Monday
    expect(nextWorkday("2026-12-19")).toBe("2026-12-21"); // Saturday → Monday
  });
  it("takes next week's Monday", () => {
    expect(nextMonday("2026-12-18")).toBe("2026-12-21");
    expect(nextMonday("2026-12-21")).toBe("2026-12-28");
    expect(nextMonday("2026-12-20")).toBe("2026-12-21"); // Sunday
  });
  it("offers five different days, counting working days on a Friday", () => {
    const c = dayChoices("2026-12-18");
    expect(c.map((x) => x.day)).toEqual(["2026-12-18", "2026-12-21", "2026-12-23", "2026-12-25", "2027-01-01"]);
    expect(c[1].label).toBe("Monday");
    expect(dayChoices("2026-12-17")[1].label).toBe("Tomorrow");
  });
});

describe("next step activity", () => {
  it("checks the day and the time", () => {
    expect(stepError({ kind: "call", subject: "", day: "", time: "" })).toMatch(/day/);
    expect(stepError({ kind: "call", subject: "", day: "2026-12-18", time: "25:00" })).toMatch(/HH:MM/);
    expect(stepError({ kind: "call", subject: "", day: "2026-12-18", time: "09:30" })).toBe("");
    expect(validTime("")).toBe(true);
    expect(validTime("9:30")).toBe(false);
  });
  it("names an empty subject after its kind and links the deal", () => {
    expect(stepActivity({ kind: "call", subject: "  ", day: "2026-12-21", time: "10:00" }, { deal_id: "d1", company_id: "c1", person_ids: [] })).toEqual({
      kind: "call",
      subject: "Call",
      due: "2026-12-21",
      due_time: "10:00",
      deal_id: "d1",
      company_id: "c1",
    });
    expect(stepActivity({ kind: "task", subject: "Send the offer", day: "2026-12-21", time: "" }, { deal_id: "d1", person_ids: ["p1"] })).toEqual({
      kind: "task",
      subject: "Send the offer",
      due: "2026-12-21",
      deal_id: "d1",
      person_ids: ["p1"],
    });
  });
});
