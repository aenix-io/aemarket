// The pure parts of the publishing screens.

import { describe, expect, it } from "vitest";

import { chunkCount, contentRange, nextChunk, uploadFile } from "./api";
import { slotsFirst } from "./Posts";
import { descriptionWithChapters } from "./Preview";
import { parseMarkdown, safeHref } from "./Markdown";
import {
  accountState,
  chapterProblems,
  chapterSeconds,
  cropBox,
  dayLabel,
  dropId,
  filterVariants,
  firstLine,
  groupQueue,
  handoffLink,
  monthWeeks,
  rescheduleTo,
  slotsOn,
  splitAt,
  splitParagraphs,
  tagsLength,
  weekDays,
  weekStart,
} from "./logic";
import { countPart, seeMore } from "./measure";
import { defaultAccount } from "./PublishPanel";
import { sortSlots } from "./Channels";
import { videoState, uploadKey } from "./Videos";
import type { AccountView, VariantView } from "./types";

const TODAY = "2026-12-17"; // a Thursday

function v(over: Partial<VariantView>): VariantView {
  return { id: "v", destination: "x", parts: [{ text: "hello" }], status: "draft", idempotency_key: "k", created_at: "2026-12-10T10:00:00Z", checks: [], ...over };
}

describe("the queue", () => {
  it("puts what needs the owner first, then today and upcoming, the unscheduled, then the past newest first", () => {
    const g = groupQueue(
      [
        v({ id: "past", status: "published", result: { published_at: "2026-12-15T09:00:00Z" } }),
        v({ id: "older", status: "published", result: { published_at: "2026-12-12T09:00:00Z" } }),
        v({ id: "fail", status: "failed", scheduled_at: "2026-12-16T09:00:00Z" }),
        v({ id: "tomorrow", status: "scheduled", scheduled_at: "2026-12-18T09:00:00Z", day: "2026-12-18" }),
        v({ id: "today2", status: "scheduled", scheduled_at: "2026-12-17T15:00:00Z", day: TODAY }),
        v({ id: "today1", status: "scheduled", scheduled_at: "2026-12-17T08:00:00Z", day: TODAY }),
        v({ id: "draft" }),
        v({ id: "hand", status: "handed_off" }),
      ],
      TODAY,
    );
    expect(g.map((x) => x.label)).toEqual(["Needs you", "Today", "Tomorrow", "Not scheduled", "Tuesday, 15 Dec", "Saturday, 12 Dec"]);
    expect(g[0].variants.map((x) => x.id).sort()).toEqual(["fail", "hand"]);
    expect(g[1].variants.map((x) => x.id)).toEqual(["today1", "today2"]);
  });

  it("names days relative to today", () => {
    expect(dayLabel(TODAY, TODAY)).toBe("Today");
    expect(dayLabel("2026-12-16", TODAY)).toBe("Yesterday");
    expect(dayLabel("2027-01-04", TODAY)).toBe("Monday, 4 Jan 2027");
  });

  it("filters by destination, account, status, article and text", () => {
    const vs = [v({ id: "a", destination: "x", account_id: "1" }), v({ id: "b", destination: "bluesky", article_id: "art", parts: [{ text: "Kubernetes news" }] })];
    expect(filterVariants(vs, { destination: "bluesky" }).map((x) => x.id)).toEqual(["b"]);
    expect(filterVariants(vs, { account: "1" }).map((x) => x.id)).toEqual(["a"]);
    expect(filterVariants(vs, { article: "art", q: "kubern" }).map((x) => x.id)).toEqual(["b"]);
    expect(filterVariants(vs, { status: "failed" })).toEqual([]);
  });

  it("shows the title or the first line, cut", () => {
    expect(firstLine(v({ parts: [{ text: "\n  First line\nsecond" }] }))).toBe("First line");
    expect(firstLine(v({ title: "A title" }))).toBe("A title");
    expect(firstLine(v({ parts: [{ text: "x".repeat(200) }] }), 10)).toBe(`${"x".repeat(9)}…`);
  });
});

describe("the calendar", () => {
  it("starts weeks on Monday and covers the month", () => {
    expect(weekStart(TODAY)).toBe("2026-12-14");
    expect(weekDays(TODAY)).toEqual(["2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18", "2026-12-19", "2026-12-20"]);
    const m = monthWeeks(TODAY);
    expect(m[0][0]).toBe("2026-11-30");
    expect(m[m.length - 1][6]).toBe("2027-01-03");
    expect(m).toHaveLength(5);
  });

  it("lists the posting slots of a weekday by time", () => {
    const slots = [
      { account_id: "a", destination: "x" as const, weekday: 4, time: "15:00" },
      { account_id: "b", destination: "bluesky" as const, weekday: 4, time: "09:00" },
      { account_id: "c", destination: "x" as const, weekday: 4, time: "09:00" },
      { account_id: "d", destination: "x" as const, weekday: 1, time: "09:00" },
    ];
    expect(slotsOn(TODAY, slots)).toEqual([
      { time: "09:00", accounts: ["b", "c"] },
      { time: "15:00", accounts: ["a"] },
    ]);
  });

  it("reschedules to a slot's time, or keeps the time of day on a day", () => {
    const slot = rescheduleTo(dropId("2026-12-18", "15:30"), undefined)!;
    const d = new Date(slot);
    expect([d.getFullYear(), d.getMonth() + 1, d.getDate(), d.getHours(), d.getMinutes()]).toEqual([2026, 12, 18, 15, 30]);
    const cur = new Date(2026, 11, 17, 11, 45).toISOString();
    const day = new Date(rescheduleTo(dropId("2026-12-20"), cur)!);
    expect([day.getDate(), day.getHours(), day.getMinutes()]).toEqual([20, 11, 45]);
    const none = new Date(rescheduleTo(dropId("2026-12-20"), undefined)!);
    expect(none.getHours()).toBe(9);
    expect(rescheduleTo("lane:x", undefined)).toBeNull();
  });

  it("lets a slot win over the day it sits in", () => {
    const ts = slotsFirst([{ id: "day:2026-12-17" }, { id: "slot:2026-12-17:09:00" }]);
    expect(ts[0].id).toBe("slot:2026-12-17:09:00");
  });
});

describe("threads", () => {
  it("splits by paragraph and at a --- line", () => {
    expect(splitParagraphs("one\n\ntwo\n---\nthree")).toEqual(["one", "two", "three"]);
    expect(splitAt("hello world", 5)).toEqual(["hello", "world"]);
  });

  it("counts in each network's unit", () => {
    expect(countPart("x", "see https://example.com/a/very/long/path")).toMatchObject({ n: 4 + 23, limit: 280 });
    expect(countPart("x", "a", { premium: true })?.limit).toBe(25000);
    expect(countPart("mastodon", "hi", { max_characters: 1000 })).toMatchObject({ n: 2, limit: 1000 });
    expect(countPart("bluesky", "👍🏽ok")).toMatchObject({ n: 3, limit: 300 });
    expect(countPart("telegram", "x", undefined, { mode: "photo" })?.limit).toBe(1024);
    expect(countPart("devto", "anything")).toBeNull();
  });

  it("cuts a LinkedIn post at see more", () => {
    expect(seeMore("short").cut).toBe(false);
    expect(seeMore("a\nb\nc\nd").cut).toBe(true);
    expect(seeMore("x".repeat(300)).shown.length).toBe(210);
  });
});

describe("videos", () => {
  it("reads chapter starts", () => {
    expect(chapterSeconds("00:00")).toBe(0);
    expect(chapterSeconds("1:05")).toBe(65);
    expect(chapterSeconds("1:02:05")).toBe(3725);
    expect(chapterSeconds("1:75")).toBeNull();
  });

  it("checks chapters as YouTube does", () => {
    expect(chapterProblems([])).toEqual([]);
    const ok = [
      { at: "00:00", title: "Intro" },
      { at: "00:30", title: "Demo" },
      { at: "02:00", title: "End" },
    ];
    expect(chapterProblems(ok, 300)).toEqual([]);
    expect(chapterProblems([{ at: "00:05", title: "A" }, ...ok.slice(1)])).toContain("The first chapter must start at 00:00.");
    expect(chapterProblems(ok.slice(0, 2)).join(" ")).toContain("at least three");
    expect(chapterProblems([ok[0], { at: "00:05", title: "B" }, ok[2]]).join(" ")).toContain("shorter than 10 seconds");
    expect(chapterProblems([ok[0], ok[2], ok[1]]).join(" ")).toContain("put them in order");
    expect(chapterProblems(ok, 125).join(" ")).toContain("last chapter");
  });

  it("counts tags as YouTube does", () => {
    expect(tagsLength(["k8s", "cloud native"])).toBe(3 + 12 + 2 + 1);
  });

  it("writes the chapters under the description", () => {
    const lines = descriptionWithChapters({ description: "About", chapters: [{ at: "00:00", title: "Intro" }, { at: "1:05", title: "Demo" }] });
    expect(lines.map((l) => l.chapter)).toEqual([undefined, undefined, 0, 65]);
  });

  it("says where a video is", () => {
    expect(videoState({}).label).toBe("Uploaded");
    expect(videoState({ result: { video_id: "x", processing: "processing" } }).label).toBe("Processing on YouTube");
    expect(videoState({ result: { video_id: "x", processing: "succeeded" } }).label).toBe("Published");
    expect(videoState({ result: { processing: "failed" } }).tone).toBe("danger");
    expect(uploadKey({ name: "a.mp4", size: 3, lastModified: 7 })).toBe("aemarket.upload:a.mp4:3:7");
  });
});

describe("uploads", () => {
  it("chunks a file and writes the ranges", () => {
    expect(nextChunk(0, 20, 8)).toEqual({ start: 0, end: 8 });
    expect(nextChunk(16, 20, 8)).toEqual({ start: 16, end: 20 });
    expect(nextChunk(20, 20, 8)).toBeNull();
    expect(contentRange(16, 20, 20)).toBe("bytes 16-19/20");
    expect(chunkCount(20, 8)).toBe(3);
    expect(chunkCount(0, 8)).toBe(1);
  });

  it("resumes from the offset the server has", async () => {
    const calls: string[] = [];
    const fetchImpl = (async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push(`${method} ${url} ${(init?.headers as Record<string, string> | undefined)?.["Content-Range"] ?? ""}`.trim());
      const json = (b: unknown) => new Response(JSON.stringify(b), { status: 200, headers: { "Content-Type": "application/json" } });
      if (method === "GET") {
        return json({ id: "u1", offset: 8, size: 20 });
      }
      if (method === "PUT") {
        const range = (init!.headers as Record<string, string>)["Content-Range"];
        const end = Number(/-(\d+)\//.exec(range)![1]) + 1;
        return json({ offset: end });
      }
      return json({ sha: "a".repeat(64), name: "f.bin", type: "application/octet-stream", size: 20 });
    }) as typeof fetch;
    const progress: number[] = [];
    const m = await uploadFile(new Blob([new Uint8Array(20)]), { resumeId: "u1", chunk: 8, fetchImpl, onProgress: (n) => progress.push(n) });
    expect(m.size).toBe(20);
    expect(calls).toEqual(["GET /api/content/uploads/u1", "PUT /api/content/uploads/u1 bytes 8-15/20", "PUT /api/content/uploads/u1 bytes 16-19/20", "POST /api/content/uploads/u1/finish"]);
    expect(progress).toEqual([8, 16, 20]);
  });
});

describe("media and links", () => {
  it("crops an image centred in the frame", () => {
    expect(cropBox(1000, 1000, 2)).toEqual({ x: 0, y: 0.25, w: 1, h: 0.5 });
    expect(cropBox(2000, 1000, 1)).toEqual({ x: 0.25, y: 0, w: 0.5, h: 1 });
    expect(cropBox(0, 0, 1)).toEqual({ x: 0, y: 0, w: 1, h: 1 });
  });

  it("builds the prefilled submit links", () => {
    expect(handoffLink("hn", { url: "https://a.io/x", title: "A post" }, "")).toBe("https://news.ycombinator.com/submitlink?u=https%3A%2F%2Fa.io%2Fx&t=A%20post");
    expect(handoffLink("reddit", { subreddit: "r/kubernetes", title: "T", url: "https://a.io" }, "")).toBe("https://www.reddit.com/r/kubernetes/submit?url=https%3A%2F%2Fa.io&title=T");
    expect(handoffLink("reddit", { subreddit: "k8s", title: "T" }, "body")).toContain("type=TEXT");
  });

  it("parses Markdown blocks and keeps links safe", () => {
    const b = parseMarkdown("---\ntitle: x\n---\n# Head\n\nPara one\nline two\n\n- a\n- b\n\n![alt](img/01.png)\n\n```go\ncode\n```");
    expect(b.map((x) => x.kind)).toEqual(["h", "p", "ul", "img", "code"]);
    expect(b[1].text).toBe("Para one line two");
    expect(safeHref("javascript:alert(1)")).toBe("#");
    expect(safeHref("https://x.io")).toBe("https://x.io");
  });
});

describe("accounts", () => {
  const a = (over: Partial<AccountView>): AccountView => ({ id: "a", destination: "x", name: "A", connected_by: "t", connected_at: "", state: "ok", state_now: "ok", ...over });

  it("labels the state now", () => {
    expect(accountState(a({ state_now: "expiring", expires_in_days: 1 })).label).toBe("Expires in 1 day");
    expect(accountState(a({ state_now: "expired" })).tone).toBe("danger");
  });

  it("picks the only usable account of a destination", () => {
    expect(defaultAccount("x", [a({ id: "1" })])).toBe("1");
    expect(defaultAccount("x", [a({ id: "1" }), a({ id: "2" })])).toBeNull();
    expect(defaultAccount("x", [a({ id: "1", state_now: "expired" })])).toBeNull();
  });

  it("sorts posting times Monday first", () => {
    expect(sortSlots([{ weekday: 0, time: "09:00" }, { weekday: 1, time: "10:00" }, { weekday: 1, time: "08:00" }])).toEqual([
      { weekday: 1, time: "08:00" },
      { weekday: 1, time: "10:00" },
      { weekday: 0, time: "09:00" },
    ]);
  });
});
