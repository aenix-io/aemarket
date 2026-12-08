import { describe, expect, it } from "vitest";

import {
  SNOOZE_LENGTHS,
  commentRow,
  exclusionLabel,
  linkedInHandle,
  linkedInPost,
  postOwnerGuess,
  postProblem,
  prepTarget,
  preparedCounts,
  preparedFor,
  preparedLine,
  snoozeLine,
} from "./prep";
import type { ActionGroup, ActionItem, Person } from "./types";

const item = (over: Partial<ActionItem>): ActionItem => ({ category: "dream100", reasons: [], warmth: 0, interest: 0, ...over });
const today = "2026-12-01";

const groups: ActionGroup[] = [
  { kind: "connect", title: "Connect", items: [item({ person_id: "a", prepared: { for: "tym83", date: today } }), item({ person_id: "b" })] },
  { kind: "start", title: "Start warming", items: [item({ person_id: "c", prepared: { for: "ann", date: today } })] },
  { kind: "update", title: "Update data", items: [item({ company_id: "x", prepared: { for: "tym83", date: today } })] },
];

describe("the prepared view", () => {
  it("keeps every group in order with only the rows prepared for one person", () => {
    const mine = preparedFor(groups, "tym83");
    expect(mine.map((g) => g.kind)).toEqual(["connect", "start", "update"]);
    expect(mine.map((g) => g.items.length)).toEqual([1, 0, 1]);
    expect(preparedFor(groups, "nobody").every((g) => g.items.length === 0)).toBe(true);
  });

  it("counts the rows prepared for each person, most first, and says it in one line", () => {
    const counts = preparedCounts(groups);
    expect(counts).toEqual([
      { who: "tym83", n: 2 },
      { who: "ann", n: 1 },
    ]);
    expect(preparedLine(counts)).toBe("2 prepared for tym83, 1 prepared for ann today");
    expect(preparedLine([])).toBe("");
  });

  it("marks the person of a row, else its company, else nothing", () => {
    expect(prepTarget(item({ person_id: "a", company_id: "x" }))).toEqual({ kind: "person", id: "a" });
    expect(prepTarget(item({ company_id: "x" }))).toEqual({ kind: "company", id: "x" });
    expect(prepTarget(item({ event_id: "e" }))).toBeNull();
  });
});

describe("the post to comment on", () => {
  it("is shown on a person's rows that ask for a comment", () => {
    expect(commentRow("start", item({ person_id: "a" }))).toBe(true);
    expect(commentRow("engage", item({ person_id: "a" }))).toBe(true);
    expect(commentRow("ping", item({ person_id: "a", touch: "comment_post" }))).toBe(true);
    expect(commentRow("ping", item({ person_id: "a", touch: "message" }))).toBe(false);
    expect(commentRow("news", item({ company_id: "x", touch: "comment_company_post" }))).toBe(false);
  });

  it("takes an http address and one short line", () => {
    expect(postProblem("https://www.linkedin.com/posts/x", "On GPUs")).toBe("");
    expect(postProblem("linkedin.com/posts/x", "")).toContain("https://");
    expect(postProblem("ftp://x.io/1", "")).toContain("https://");
    expect(postProblem("https://x.io/1", "two\nlines")).toBe("About is one line");
    expect(postProblem("https://x.io/1", "é".repeat(201))).toContain("200");
    expect(postProblem("https://x.io/1", "é".repeat(200))).toBe("");
  });
});

it("names the reasons for excluding", () => {
  expect(exclusionLabel("broken_account")).toBe("Broken account");
  expect(exclusionLabel("mystery")).toBe("mystery");
});

describe("snoozing and LinkedIn posts", () => {
  it("says a snooze in a line, the date short within the year", () => {
    const p = { snoozed_now: true, snoozed: { until: "2026-12-22", reason: "quiet_linkedin" as const, by: "leonella" } };
    expect(snoozeLine(p, "2026-12-08")).toBe("Snoozed until 22 Dec · Quiet on LinkedIn · by leonella");
    expect(snoozeLine({ ...p, snoozed: { ...p.snoozed, until: "2027-01-05" } }, "2026-12-08")).toBe("Snoozed until 5 Jan 2027 · Quiet on LinkedIn · by leonella");
    expect(snoozeLine({ ...p, snoozed_now: false }, "2026-12-08")).toBe("");
    expect(SNOOZE_LENGTHS[0].days).toBe(14);
  });

  it("reads a LinkedIn post's address and guesses whose it is", () => {
    expect(linkedInPost("https://www.linkedin.com/posts/bobbykgeorge_sovereign-ai-activity-1")).toEqual({ handle: "bobbykgeorge" });
    expect(linkedInPost("https://www.linkedin.com/feed/update/urn:li:activity:7/")).toEqual({ handle: "" });
    expect(linkedInPost("https://www.linkedin.com/in/anna")).toBeNull();
    expect(linkedInPost("https://example.com/posts/anna_x")).toBeNull();
    expect(linkedInHandle("linkedin.com/in/BobbyKGeorge/")).toBe("bobbykgeorge");
    const people = [
      { id: "a", linkedin: "https://www.linkedin.com/in/anna" },
      { id: "b", linkedin: "https://www.linkedin.com/in/bobbykgeorge" },
    ] as Person[];
    expect(postOwnerGuess(people, "https://www.linkedin.com/posts/bobbykgeorge_x")).toBe("b");
    expect(postOwnerGuess(people, "https://www.linkedin.com/feed/update/urn:li:activity:7/")).toBe("");
  });
});
