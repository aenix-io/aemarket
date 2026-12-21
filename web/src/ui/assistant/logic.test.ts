import { describe, expect, it } from "vitest";

import type { Prefs } from "./api";
import {
  badgeCount,
  claudeCodeCommand,
  connectorName,
  formatValue,
  internalHref,
  landingTarget,
  mcpURL,
  moveItem,
  myRoute,
  myTab,
  orderFields,
  personalSections,
  proposalIcon,
  type ShellSectionLike,
} from "./logic";

const PREFS: Prefs = { hidden: [], pinned: [], screens: {} };

describe("connecting a Claude", () => {
  it("takes the server's MCP address, else this page's", () => {
    expect(mcpURL("https://market.example/mcp", "http://127.0.0.1:8080")).toBe("https://market.example/mcp");
    expect(mcpURL(undefined, "http://127.0.0.1:8080/")).toBe("http://127.0.0.1:8080/mcp");
    expect(mcpURL("javascript:alert(1)", "https://a.example")).toBe("https://a.example/mcp");
  });

  it("writes the Claude Code command with a safe connector name", () => {
    expect(connectorName("aemarket")).toBe("aemarket");
    expect(connectorName("Æ fin; rm -rf")).toBe("fin-rm-rf");
    expect(claudeCodeCommand("aefin", "https://fin.example/mcp")).toBe("claude mcp add --transport http aefin https://fin.example/mcp");
  });
});

describe("proposals", () => {
  it("picks an icon by kind and counts the badge", () => {
    expect(proposalIcon("dashboard")).toBe("chart");
    expect(proposalIcon("rule")).toBe("bell");
    expect(proposalIcon("delete_rule")).toBe("trash");
    expect(proposalIcon("action:create_task")).toBe("task");
    expect(proposalIcon("prefs")).toBe("settings");
    expect(badgeCount(2, 3)).toBe(5);
    expect(badgeCount(-1, 0)).toBe(0);
  });


  it("keeps links inside the product", () => {
    expect(internalHref("/crm/deals/d1")).toBe("/crm/deals/d1");
    expect(internalHref("//evil.example")).toBeNull();
    expect(internalHref("https://evil.example")).toBeNull();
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
    expect(my.tabs.map((t) => t.id)).toEqual(["dashboard:mine", "dashboards", "settings", "claude"]);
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
    expect(myRoute("/my/claude")).toEqual({ page: "claude" });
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
