import { describe, expect, it } from "vitest";

import { withAsk, type Ranked } from "../palette";
import type { Conversation, Prefs } from "./api";
import {
  EMPTY_CHAT,
  failLast,
  formatValue,
  fromConversation,
  internalHref,
  landingTarget,
  markdown,
  moveItem,
  myRoute,
  myTab,
  onEvent,
  orderFields,
  parseSSE,
  pendingCount,
  personalSections,
  startQuestion,
  type ShellSectionLike,
} from "./logic";

const PREFS: Prefs = { hidden: [], pinned: [], screens: {} };

describe("the event stream", () => {
  it("splits complete events and keeps the unfinished rest", () => {
    const { events, rest } = parseSSE('event: text\ndata: {"delta":"Hel"}\n\nevent: text\ndata: {"delta":"lo"}\n\nevent: do');
    expect(events).toEqual([
      { event: "text", data: { delta: "Hel" } },
      { event: "text", data: { delta: "lo" } },
    ]);
    expect(rest).toBe("event: do");
  });

  it("skips a broken event and keeps going", () => {
    const { events } = parseSSE("event: text\ndata: {oops\n\nevent: done\ndata: {}\n\n");
    expect(events).toEqual([{ event: "done", data: {} }]);
  });

  it("folds the events of an answer into the chat", () => {
    let c = startQuestion(EMPTY_CHAT, "Forecast by owner");
    c = onEvent(c, { event: "conversation", data: { id: "abc12345", title: "Forecast by owner" } });
    c = onEvent(c, { event: "tool", data: { id: "t1", name: "crm_deals", label: "Reading the deals", status: "running" } });
    c = onEvent(c, { event: "text", data: { delta: "Tim " } });
    c = onEvent(c, { event: "tool", data: { id: "t1", name: "crm_deals", label: "Reading the deals", status: "done" } });
    c = onEvent(c, { event: "text", data: { delta: "has 3." } });
    c = onEvent(c, { event: "proposal", data: { id: "p1", kind: "dashboard", summary: "Create", payload: {}, status: "pending", at: "" } });
    expect(pendingCount(c)).toBe(1);
    c = onEvent(c, { event: "done", data: { conversation: "abc12345" } });
    expect(c.conversation).toBe("abc12345");
    const a = c.items[1];
    expect(a.kind === "answer" && a.text).toBe("Tim has 3.");
    expect(a.kind === "answer" && a.tools).toEqual([{ id: "t1", label: "Reading the deals", status: "done" }]);
    expect(a.kind === "answer" && a.streaming).toBe(false);
    // a finished answer is not marked failed afterwards
    expect(failLast(c, "x")).toEqual(c);
  });

  it("rebuilds a stored conversation without the screen note", () => {
    const conv: Conversation = {
      id: "abc12345",
      title: "Make a dashboard",
      created: "",
      updated: "",
      turns: [
        { role: "user", blocks: [{ type: "text", text: "Make a dashboard" }, { type: "text", text: "(The user asked this on the screen /crm/deals.)" }] },
        { role: "assistant", blocks: [{ type: "thinking" }, { type: "tool_use", id: "t1", name: "propose_dashboard" }] },
        { role: "user", blocks: [{ type: "tool_result", id: "t1", text: '{"proposal_id":"0a1b","summary":"x"}' }] },
        { role: "assistant", blocks: [{ type: "text", text: "Apply it." }] },
      ],
      proposals: [{ id: "0a1b", kind: "dashboard", summary: "Create the dashboard", payload: {}, status: "applied", at: "" }],
    };
    const c = fromConversation(conv);
    expect(c.items).toHaveLength(2);
    expect(c.items[0]).toEqual({ kind: "user", text: "Make a dashboard" });
    const a = c.items[1];
    expect(a.kind === "answer" && a.text).toBe("Apply it.");
    expect(a.kind === "answer" && a.tools[0].status).toBe("done");
    expect(a.kind === "answer" && a.proposals[0].status).toBe("applied");
  });
});

describe("answers as Markdown", () => {
  it("keeps links inside the product and drops the rest to text", () => {
    expect(internalHref("/crm/deals/d1")).toBe("/crm/deals/d1");
    expect(internalHref("https://evil.example")).toBeNull();
    expect(internalHref("//evil.example")).toBeNull();
    expect(internalHref("javascript:alert(1)")).toBeNull();
    const [p] = markdown("See [the deal](/crm/deals/d1) and [this](https://evil.example).");
    expect(p).toEqual({
      type: "p",
      parts: [
        { t: "text", text: "See " },
        { t: "link", text: "the deal", href: "/crm/deals/d1" },
        { t: "text", text: " and " },
        { t: "text", text: "this" },
        { t: "text", text: "." },
      ],
    });
  });

  it("reads tables, lists, headings and code", () => {
    const md = markdown("## Pipeline\n\n| Owner | Open |\n|---|--:|\n| tim | **3** |\n\n- one\n- two\n\n1. first\n\n```\nraw\n```");
    expect(md.map((b) => b.type)).toEqual(["h", "table", "ul", "ol", "code"]);
    const t = md[1];
    expect(t.type === "table" && t.align).toEqual(["left", "right"]);
    expect(t.type === "table" && t.rows[0][1]).toEqual([{ t: "b", parts: [{ t: "text", text: "3" }] }]);
  });
});

describe("the palette's Ask row", () => {
  const ask = () => undefined;
  const found: Ranked[] = [{ group: "Deals", items: [{ id: "d", label: "Acme" }] }];
  it("comes first for a question and last for a name", () => {
    expect(withAsk(found, "who went cold this month?", ask)[0].group).toBe("Assistant");
    expect(withAsk(found, "?pipeline", ask)[0].items[0].label).toBe("Ask AI: pipeline");
    expect(withAsk(found, "acme", ask)[1].group).toBe("Assistant");
    expect(withAsk([], "acme", ask)[0].group).toBe("Assistant");
  });
  it("is absent without the assistant, for an empty query and for a record prefix", () => {
    expect(withAsk(found, "acme?", null)).toBe(found);
    expect(withAsk(found, "  ", ask)).toBe(found);
    expect(withAsk(found, "@acme", ask)).toBe(found);
  });
});

describe("preferences", () => {
  const sections: ShellSectionLike[] = [
    { id: "dream100", label: "Dream 100", href: "/", tabs: [] },
    { id: "crm", label: "CRM", href: "/crm/deals", tabs: [] },
    { id: "content", label: "Content", href: "/content", tabs: [] },
    { id: "settings", label: "Settings", href: "/settings", tabs: [], bottom: true },
  ];
  const make = (s: ShellSectionLike) => s;

  it("hides, pins and adds My space with the pinned dashboards", () => {
    const prefs: Prefs = { ...PREFS, hidden: ["content", "settings"], pinned: ["crm", "dashboard:mine"] };
    const out = personalSections(sections, prefs, [{ id: "mine", name: "Mine", pinned: true, filters: [], widgets: [] }], "dream100", make);
    expect(out.map((s) => s.id)).toEqual(["crm", "dream100", "my", "settings"]);
    const my = out[2];
    expect(my.tabs.map((t) => t.id)).toEqual(["dashboard:mine", "dashboards", "settings"]);
    expect(my.tabs[0].href).toBe("/my/dashboards/mine");
  });

  it("never hides the open section", () => {
    const out = personalSections(sections, { ...PREFS, hidden: ["content"] }, [], "content", make);
    expect(out.some((s) => s.id === "content")).toBe(true);
  });

  it("reads the /my pages", () => {
    expect(myRoute("/my/dashboards")).toEqual({ page: "dashboards" });
    expect(myRoute("/my/dashboards/a%20b")).toEqual({ page: "dashboard", id: "a b" });
    expect(myRoute("/my/settings")).toEqual({ page: "settings" });
    expect(myRoute("/crm/deals")).toBeNull();
    expect(myTab("/my/dashboards/x")).toBe("dashboard:x");
  });

  it("lands on the start page only from home", () => {
    const p = { ...PREFS, landing: "/crm/deals" };
    expect(landingTarget(p, "/")).toBe("/crm/deals");
    expect(landingTarget(p, "/crm/tasks")).toBeNull();
    expect(landingTarget({ ...PREFS, landing: "https://x.example" }, "/")).toBeNull();
    expect(landingTarget(PREFS, "/")).toBeNull();
  });

  it("orders fields and moves items", () => {
    expect(orderFields(["a", "b", "c", "d"], (x) => x, ["c", "a"])).toEqual(["c", "a", "b", "d"]);
    expect(orderFields(["a", "b"], (x) => x, [])).toEqual(["a", "b"]);
    expect(moveItem(["a", "b", "c"], "b", -1)).toEqual(["b", "a", "c"]);
    expect(moveItem(["a", "b", "c"], "c", 1)).toEqual(["a", "b", "c"]);
  });
});

describe("widget values", () => {
  it("formats by kind", () => {
    expect(formatValue(1234567.8, "money")).toBe("1,234,568");
    expect(formatValue(0.25, "percent")).toBe("25%");
    expect(formatValue(12.4, "days")).toBe("12 d");
    expect(formatValue(null)).toBe("—");
    expect(formatValue("Acme", "text")).toBe("Acme");
    expect(formatValue(["a", "b"])).toBe("a, b");
    expect(formatValue("42")).toBe("42");
  });
});
