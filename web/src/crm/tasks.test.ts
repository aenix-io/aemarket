import { describe, expect, it } from "vitest";

import type { NextStepView, TaskView } from "./api";
import { bucketOf, defaultOpen, endOfWeek, groupInbox, itemRecord, needsOutcome, nextKey, outcomeNote, relativeDue, snoozeChoices, snoozePatch, stepItem, taskItem } from "./tasks";

const TODAY = "2026-12-02"; // a Wednesday

function task(over: Partial<TaskView> & { id: string }): TaskView {
  return { kind: "task", subject: `Task ${over.id}`, people: [], overdue: false, ...over };
}

function step(over: Partial<NextStepView> & { deal_id: string }): NextStepView {
  return { deal_title: `Deal ${over.deal_id}`, subject: "Send the proposal", overdue: false, ...over };
}

describe("due buckets", () => {
  it("ends the week on Sunday", () => {
    expect(endOfWeek(TODAY)).toBe("2026-12-06");
    expect(endOfWeek("2026-12-06")).toBe("2026-12-06");
  });

  it("sorts a day into overdue, today, tomorrow, this week, later or no date", () => {
    expect(bucketOf("2026-12-01", TODAY)).toBe("overdue");
    expect(bucketOf(TODAY, TODAY)).toBe("today");
    expect(bucketOf("2026-12-03", TODAY)).toBe("tomorrow");
    expect(bucketOf("2026-12-06", TODAY)).toBe("week");
    expect(bucketOf("2026-12-07", TODAY)).toBe("later");
    expect(bucketOf(undefined, TODAY)).toBe("none");
  });
});

describe("the inbox groups", () => {
  const items = [
    taskItem(task({ id: "a", show_on: "2026-11-30", overdue: true })),
    taskItem(task({ id: "b", show_on: TODAY, kind: "call" })),
    taskItem(task({ id: "c" })),
    stepItem(step({ deal_id: "d1", due: "2026-12-04" })),
  ];

  it("lists the due buckets in order and leaves out empty ones", () => {
    const groups = groupInbox(items, TODAY, "due");
    expect(groups.map((g) => g.id)).toEqual(["overdue", "today", "week", "none"]);
    expect(groups.find((g) => g.id === "week")?.items.map((i) => i.key)).toEqual(["s:d1"]);
  });

  it("opens Overdue and Today first, or the first group when both are empty", () => {
    expect([...defaultOpen(groupInbox(items, TODAY, "due"))].sort()).toEqual(["overdue", "today"]);
    expect([...defaultOpen(groupInbox(items.slice(2), TODAY, "due"))]).toEqual(["week"]);
  });

  it("groups by type", () => {
    const ids = groupInbox(items, TODAY, "kind").map((g) => g.id);
    expect(ids).toContain("call");
    expect(ids).toContain("task");
  });

  it("finds the record a task opens: the deal first, then the company, then a person", () => {
    expect(itemRecord(taskItem(task({ id: "x", deal_id: "d", deal_title: "Pilot", company_id: "c", company_name: "Acme" })))).toEqual({ kind: "deal", id: "d", name: "Pilot" });
    expect(itemRecord(taskItem(task({ id: "x", company_id: "c", company_name: "Acme" })))).toEqual({ kind: "company", id: "c", name: "Acme" });
    expect(itemRecord(taskItem(task({ id: "x", people: [{ id: "p", name: "Anna Berg" }] })))).toEqual({ kind: "person", id: "p", name: "Anna Berg" });
    expect(itemRecord(taskItem(task({ id: "x" })))).toBeNull();
  });

  it("moves the selection to the next row, or the one before at the end", () => {
    expect(nextKey(["a", "b", "c"], "b")).toBe("c");
    expect(nextKey(["a", "b", "c"], "c")).toBe("b");
    expect(nextKey(["a"], "a")).toBeNull();
  });
});

describe("snooze", () => {
  it("offers later today, tomorrow, Monday, next week and a month, each with the moment it lands on", () => {
    const now = new Date(2026, 11, 2, 10, 7); // Wed 2 Dec, 10:07 local
    const c = snoozeChoices(now);
    expect(c.map((x) => x.id)).toEqual(["later", "tomorrow", "monday", "week", "month"]);
    expect(c[0].when).toBe("Today 13:15");
    expect(c[1].when).toBe("Tomorrow 09:00");
    expect(c[2].when).toBe("Mon 7 Dec, 09:00");
    expect(c[3].when).toBe("Wed 9 Dec, 09:00");
    expect(c[4].when).toBe("Sat, 2 Jan 2027, 09:00");
  });

  it("drops later today in the evening and keeps one choice per moment", () => {
    const sunday = new Date(2026, 11, 6, 19, 0);
    const c = snoozeChoices(sunday);
    expect(c.map((x) => x.id)).toEqual(["tomorrow", "week", "month"]);
  });

  it("moves the reminder of a task, and its due day only when asked or when it has none", () => {
    const at = new Date(2026, 11, 7, 9, 0);
    const t = taskItem(task({ id: "a", due: TODAY }));
    expect(snoozePatch(t, at, false)).toEqual({ remind_at: at.toISOString() });
    expect(snoozePatch(t, at, true)).toEqual({ remind_at: at.toISOString(), due: "2026-12-07" });
    expect(snoozePatch(taskItem(task({ id: "b" })), at, false).due).toBe("2026-12-07");
  });

  it("moves the day of a deal's next step", () => {
    expect(snoozePatch(stepItem(step({ deal_id: "d" })), new Date(2026, 11, 7, 9), false)).toEqual({ next_step_at: "2026-12-07" });
  });
});

describe("outcomes and dates", () => {
  it("asks for an outcome only after calls, meetings and lunches", () => {
    expect(needsOutcome("call")).toBe(true);
    expect(needsOutcome("meeting")).toBe(true);
    expect(needsOutcome("lunch")).toBe(true);
    expect(needsOutcome("task")).toBe(false);
    expect(needsOutcome("email")).toBe(false);
  });

  it("writes the outcome line", () => {
    expect(outcomeNote("Connected", " Agreed on a demo. ")).toBe("Outcome: Connected. Agreed on a demo.");
    expect(outcomeNote("No answer", "")).toBe("Outcome: No answer.");
    expect(outcomeNote("", "Just a note")).toBe("Just a note");
  });

  it("says when a task is due in words", () => {
    expect(relativeDue(TODAY, "15:00", TODAY)).toBe("Today 15:00");
    expect(relativeDue("2026-12-03", undefined, TODAY)).toBe("Tomorrow");
    expect(relativeDue("2026-12-01", undefined, TODAY)).toBe("Yesterday");
    expect(relativeDue("2026-11-28", undefined, TODAY)).toBe("4 days ago");
    expect(relativeDue("2026-12-07", undefined, TODAY)).toBe("Mon 7 Dec");
    expect(relativeDue("2027-01-04", undefined, TODAY)).toBe("Mon, 4 Jan 2027");
    expect(relativeDue(undefined, undefined, TODAY)).toBe("No date");
  });
});
