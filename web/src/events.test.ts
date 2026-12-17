import { describe, expect, it } from "vitest";

import { attendees, byMonth, cfpLeft, eventDates, eventsOf, filterEvents, splitEvents } from "./events";
import { TODAY, v4State } from "./fixture";
import { filterSignals } from "./tables";

const s = v4State();

describe("the events helpers", () => {
  it("split the upcoming, earliest first, from the past, latest first", () => {
    const { upcoming, past } = splitEvents(s.events, TODAY);
    expect(upcoming.map((e) => e.id)).toEqual(["e2", "e3", "e1"]);
    expect(past.map((e) => e.id)).toEqual(["e0"]);
  });

  it("keep an event under way among the upcoming", () => {
    expect(splitEvents([{ id: "x", name: "X", date: "2026-11-30", end_date: "2026-12-02" }], TODAY).upcoming).toHaveLength(1);
  });

  it("filter by kind (unset is ours), role and region", () => {
    expect(filterEvents(s.events, { kind: "ours" }).map((e) => e.id)).toEqual(["e3"]);
    expect(filterEvents(s.events, { role: "speaking" }).map((e) => e.id)).toEqual(["e1"]);
    expect(filterEvents(s.events, { region: "na" }).map((e) => e.id)).toEqual(["e0"]);
    expect(filterEvents(s.events, {})).toHaveLength(4);
  });

  it("group by the month they start in", () => {
    expect(byMonth(splitEvents(s.events, TODAY).upcoming).map((g) => [g.month, g.events.length])).toEqual([
      ["2026-12", 2],
      ["2027-01", 1],
    ]);
  });

  it("union the event's own lists with the presences that name it", () => {
    const e1 = s.events.find((e) => e.id === "e1")!;
    expect(attendees(e1, s.signals)).toEqual({ companies: [{ id: "c4", presence: undefined }], people: [{ id: "p1", presence: "speaking" }] });
    const e2 = s.events.find((e) => e.id === "e2")!;
    expect(attendees(e2, s.signals).companies).toEqual([{ id: "c2", presence: "exhibiting" }]);
  });

  it("keep the most visible presence of someone named twice", () => {
    const e = { id: "e", name: "E", date: "2027-01-01" };
    const sig = (id: string, presence: "attending" | "speaking") => ({ id, at: TODAY, category: "event" as const, title: "", event_id: "e", person_id: "p1", presence });
    expect(attendees(e, [sig("a", "attending"), sig("b", "speaking")]).people).toEqual([{ id: "p1", presence: "speaking" }]);
  });

  it("find the events of a company, its people's included, and of a person", () => {
    expect(eventsOf(s.events, s.signals, { companyId: "c1", personIds: ["p1", "p2"] }).map((x) => [x.event.id, x.presence])).toEqual([
      ["e3", undefined],
      ["e1", "speaking"],
    ]);
    expect(eventsOf(s.events, s.signals, { companyId: "c2", personIds: [] }).map((x) => [x.event.id, x.presence])).toEqual([["e2", "exhibiting"]]);
    expect(eventsOf(s.events, s.signals, { personIds: ["p2"] }).map((x) => x.event.id)).toEqual(["e3"]);
  });

  it("count the days to a call for papers and write the dates", () => {
    const e1 = s.events.find((e) => e.id === "e1")!;
    expect(cfpLeft(e1, TODAY)).toBe(14);
    expect(cfpLeft(s.events[1], TODAY)).toBeUndefined();
    expect(eventDates(e1)).toMatch(/^10\s?–\s?12 Jan 2027$/);
    expect(eventDates(s.events[1])).toBe("10 Dec 2026");
  });

  it("let Signals keep the presences at events only", () => {
    expect(filterSignals(s.signals, { events: "1" }, TODAY).map((x) => x.id)).toEqual(["s4", "s3"]);
  });
});
