// Smoke tests of the publishing screens, drawn on the server from small
// made-up data: the queue, the calendar, the previews of every destination,
// the checks list and each screen's first paint with the requests pending.

import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import { AppProviders } from "../ui";
import ChannelsScreen from "./Channels";
import { Checks } from "./Composer";
import { CalendarView, Queue } from "./Posts";
import PostsScreen from "./Posts";
import { Preview } from "./Preview";
import { PublishPanel } from "./PublishPanel";
import VideosScreen from "./Videos";
import type { AccountView, Destination, VariantView } from "./types";

const TODAY = "2026-12-02";
const noop = () => undefined;

function wrap(node: React.ReactElement, admin = true): string {
  const ctx = salesCtx(salesState({ can_admin: admin }), { view: "content", content: "posts", query: {} });
  return renderToStaticMarkup(
    <AppProviders>
      <SalesProvider value={ctx}>{node}</SalesProvider>
    </AppProviders>,
  );
}

function v(over: Partial<VariantView>): VariantView {
  return { id: "v1", destination: "x", parts: [{ text: "Hello" }], status: "draft", idempotency_key: "k", created_at: "2026-12-01T10:00:00Z", checks: [], ...over };
}

const ACCT: AccountView = { id: "a1", destination: "x", name: "Ænix", handle: "aenix_io", connected_by: "tym83", connected_at: "2026-12-01T10:00:00Z", state: "ok", state_now: "expired" };

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn(() => new Promise(() => undefined)));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("the queue", () => {
  const variants = [
    v({ id: "f", status: "failed", account_id: "a1", result: { error: "X refused a duplicate post" } }),
    v({ id: "h", destination: "hn", status: "handed_off", result: { handoff: "https://news.ycombinator.com/submitlink?u=x" } }),
    v({ id: "s", destination: "bluesky", status: "scheduled", scheduled_at: "2026-12-02T15:00:00Z", day: TODAY, parts: [{ text: "Cozystack 1.9 is out" }] }),
  ];
  const html = wrap(
    <Queue
      variants={variants}
      today={TODAY}
      dests={new Map([["hn", { id: "hn", label: "Hacker News", group: "by_hand", connector: "handoff", auth: "none", owner_action: "" }]])}
      accounts={new Map([["a1", ACCT]])}
      canWrite
      canAdmin
      empty={false}
      onOpen={noop}
      onNew={noop}
      onChanged={noop}
    />,
  );

  it("shows what needs the owner first with the error and the way out", () => {
    expect(html.indexOf("Needs you")).toBeLessThan(html.indexOf("Today"));
    expect(html).toContain("X refused a duplicate post");
    expect(html).toContain("Reconnect Ænix");
    expect(html).toContain("Mark as published");
    expect(html).toContain("Open the prefilled form");
  });

  it("lists the scheduled post under its day", () => {
    expect(html).toContain("Cozystack 1.9 is out");
    expect(html).toContain("Scheduled");
  });

  it("says what to do when there is nothing yet", () => {
    const empty = wrap(<Queue variants={[]} today={TODAY} dests={new Map()} accounts={new Map()} canWrite canAdmin empty onOpen={noop} onNew={noop} onChanged={noop} />);
    expect(empty).toContain("Open an article and press Publish");
    expect(empty).toContain("New post");
  });
});

describe("the calendar", () => {
  it("draws the week with the posting slots and the posts", () => {
    const html = wrap(
      <CalendarView
        mode="week"
        weeks={[["2026-11-30", "2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06"]]}
        anchor={TODAY}
        today={TODAY}
        variants={[v({ id: "s", status: "scheduled", scheduled_at: "2026-12-02T15:00:00Z", day: TODAY, parts: [{ text: "Launch thread" }] })]}
        slots={[{ account_id: "a1", destination: "x", weekday: 3, time: "09:00" }]}
        accounts={new Map([["a1", ACCT]])}
        canWrite
        onNav={noop}
        onOpen={noop}
        onMove={noop}
      />,
    );
    expect(html).toContain("Launch thread");
    expect(html).toContain('data-drop-id="slot:2026-12-02:09:00"');
    expect(html).toContain('data-drop-id="day:2026-12-06"');
    expect(html).toContain("cp-cal-today");
  });
});

describe("the previews", () => {
  const cases: [Destination, string][] = [
    ["linkedin_page", "LinkedIn preview"],
    ["x", "X preview"],
    ["bluesky", "Bluesky preview"],
    ["mastodon", "Mastodon preview"],
    ["telegram", "Telegram preview"],
    ["facebook_page", "Facebook preview"],
    ["youtube", "YouTube preview"],
    ["devto", "Blog preview"],
    ["hn", "Submit preview"],
  ];
  for (const [d, label] of cases) {
    it(`draws ${d}`, () => {
      const html = wrap(
        <Preview
          variant={{ destination: d, parts: [{ text: "Line one\nhttps://cozystack.io" }], fields: { title: "Title", url: "https://cozystack.io" } }}
          video={d === "youtube" ? { id: "vd", file: { sha: "a".repeat(64), type: "video/mp4" }, title: "Demo", for_kids: false, synthetic: false, shorts: false, created_at: "", chapters: [{ at: "00:00", title: "Intro" }] } : undefined}
        />,
      );
      expect(html).toContain(label);
    });
  }

  it("cuts a long LinkedIn post at see more", () => {
    const html = wrap(<Preview variant={{ destination: "linkedin_profile", parts: [{ text: "a\nb\nc\nd\ne" }] }} />);
    expect(html).toContain("…see more");
  });

  it("counts every post of an X thread and shows the reply", () => {
    const html = wrap(<Preview variant={{ destination: "x", parts: [{ text: "one" }, { text: "two" }], first_comment: "the link" }} />);
    expect(html).toContain("3/280");
    expect(html).toContain("the link");
  });

  it("hides a Mastodon post behind its content warning", () => {
    const html = wrap(<Preview variant={{ destination: "mastodon", parts: [{ text: "secret" }], fields: { spoiler_text: "Spoilers" } }} />);
    expect(html).toContain("Spoilers");
    expect(html).not.toContain("secret");
  });
});

describe("the checks", () => {
  it("lists errors before warnings with the part", () => {
    const html = wrap(<Checks checks={[{ level: "warning", code: "w", message: "A warning" }, { level: "error", code: "e", message: "An error", part: 2 }]} />);
    expect(html.indexOf("An error")).toBeLessThan(html.indexOf("A warning"));
    expect(html).toContain("Post 2");
  });

  it("says when nothing is wrong", () => {
    expect(wrap(<Checks checks={[]} />)).toContain("No problems found");
  });
});

describe("each screen's first paint", () => {
  it("draws Posts, Videos, Channels and the panel while loading", () => {
    const route = { view: "content" as const, content: "posts" as const, query: {} };
    expect(() => wrap(<PostsScreen route={route} />)).not.toThrow();
    expect(() => wrap(<PostsScreen route={route} id="new" />)).not.toThrow();
    expect(() => wrap(<VideosScreen route={route} />)).not.toThrow();
    expect(wrap(<VideosScreen route={route} id="new" />)).toContain("New video");
    expect(() => wrap(<ChannelsScreen route={route} />)).not.toThrow();
    expect(() => wrap(<PublishPanel articleId="a" lang="en" original="x" sourceHash="h" onClose={noop} />)).not.toThrow();
  });

  it("keeps Channels to admins", () => {
    const route = { view: "content" as const, content: "channels" as const, query: {} };
    expect(wrap(<ChannelsScreen route={route} />, false)).toContain("Only admins connect channels");
  });
});
