// @vitest-environment jsdom
//
// The assistant in the shell against a stubbed server: the Assistant button
// in the top bar with what waits, the inbox of proposals the user's Claude
// made (applied and undone, discarded with a reason), Connect your Claude,
// My dashboards with widgets and My settings with the change log.

import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AppProviders, AppShell } from "../AppShell";
import type { Proposal, Space, Status, WidgetData } from "./api";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });

const STATUS: Status = {
  product: "aemarket",
  title: "aemarket",
  admin: false,
  mcp_url: "https://market.example/mcp",
  pending: 1,
  prompts: [{ name: "dashboard", title: "Build me a dashboard", description: "Build a personal dashboard." }],
  catalog: {
    sections: [{ id: "crm", label: "CRM" }],
    landings: [{ id: "/crm/deals", label: "CRM › Deals" }],
    screens: [{ id: "deals", label: "CRM › Deals", filters: [{ id: "view", label: "View opened by default", values: [{ id: "deals.mine", label: "My deals" }] }] }],
    events: [{ id: "deal.moved", label: "A deal moves", fields: [] }],
  },
  can_write: true,
};

const DASH = { id: "mine", name: "My open deals", pinned: true, filters: [], widgets: [{ id: "k", kind: "kpi" as const, title: "Open deals", source: { tool: "crm_deals" } }] };
const SPACE: Space = {
  dashboards: [DASH],
  prefs: { hidden: [], pinned: ["dashboard:mine"], screens: {} },
  rules: [{ id: "big", name: "Big deal moves", event: "deal.moved", conditions: [{ field: "amount_report", op: "gt", value: 50000 }] }],
  changes: [{ id: "c1", at: "2026-12-19T10:00:00Z", summary: "Create the dashboard “My open deals”", kind: "dashboard", target: "mine", undone: false, by_assistant: true, undoable: true }],
};
const DATA: WidgetData[] = [
  { id: "k", kind: "kpi", title: "Open deals", value: 7, link: "/crm/deals?view=deals.mine", total: 7 },
  { id: "b", kind: "chart", chart: "bar", title: "By stage", points: [{ key: "Proposal", value: 3 }, { key: "Qualified", value: 4 }], total: 7 },
  { id: "t", kind: "table", title: "Deals", columns: [{ field: "title" }], rows: [{ cells: { title: "Acme" }, link: "/crm/deals/d1" }], total: 1 },
];

const PROPOSAL: Proposal = {
  id: "p1",
  kind: "dashboard",
  summary: "Create the dashboard “My open deals” with 2 widgets",
  reason: "You open the Deals list filtered to your deals every morning.",
  details: ["Open deals (kpi)", "Deals (table)"],
  payload: {},
  status: "pending",
  at: "2026-12-22T09:00:00Z",
};

type Call = { method: string; url: string; body?: unknown };

function serve(status: Status, extra: (c: Call) => Response | undefined = () => undefined) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const c: Call = { method: init?.method ?? "GET", url, body: init?.body ? JSON.parse(String(init.body)) : undefined };
      calls.push(c);
      const x = extra(c);
      if (x) return x;
      if (url.endsWith("/status")) return json(status);
      if (url.endsWith("/space")) return json(SPACE);
      if (url.endsWith("/alerts")) return json({ alerts: [], unread: 2 });
      if (url.endsWith("/proposals?status=pending")) return json({ proposals: [PROPOSAL] });
      if (url.endsWith("/dashboards/mine/data")) return json({ widgets: DATA });
      return new Response("{}", { status: 404 });
    }),
  );
  return calls;
}

let root: Root | null = null;
afterEach(() => {
  act(() => root?.unmount());
  root = null;
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
  window.history.replaceState(null, "", "/");
});

async function mountShell(path = "/") {
  window.history.replaceState(null, "", path);
  const el = document.createElement("div");
  document.body.appendChild(el);
  root = createRoot(el);
  const nav = (to: string) => window.history.pushState(null, "", to);
  await act(async () => {
    root!.render(
      <AppProviders>
        <AppShell brand={<span>aemarket</span>} sections={[{ id: "crm", label: "CRM", icon: "deal", href: "/crm/deals", tabs: [] }]} activeSection="crm" activeTab={null} navigate={nav}>
          <p>The product's screen</p>
        </AppShell>
      </AppProviders>,
    );
  });
  await settle();
}

async function settle() {
  for (let i = 0; i < 20; i++) {
    await act(async () => {
      await new Promise((r) => setTimeout(r, 0));
    });
  }
}

// until waits for a selector: the panel is loaded lazily, and a slow
// runner needs more than a fixed number of turns.
async function until(selector: string) {
  for (let i = 0; i < 100 && !document.querySelector(selector); i++) {
    await act(async () => {
      await new Promise((r) => setTimeout(r, 20));
    });
  }
  await settle();
}

const button = (name: string) => Array.from(document.querySelectorAll("button")).find((b) => (b.getAttribute("aria-label") ?? b.textContent ?? "").trim().startsWith(name)) as HTMLButtonElement | undefined;

describe("the assistant in the shell", () => {
  it("shows the Assistant button with what waits, and My space in the sidebar", async () => {
    serve(STATUS);
    await mountShell();
    const btn = document.querySelector(".ui-topbar .ui-ask-button");
    expect(btn?.textContent).toContain("Assistant");
    const badge = btn?.querySelector(".ui-ask-badge");
    expect(badge?.textContent).toBe("3");
    expect(badge?.getAttribute("aria-label")).toBe("1 proposals waiting, 2 unread alerts");
    expect(document.querySelector(".ui-nav")?.textContent).toContain("My space");
  });

  it("hides the button when the product has no assistant", async () => {
    serve(STATUS, (c) => (c.url.endsWith("/status") ? new Response("{}", { status: 404 }) : undefined));
    await mountShell();
    expect(document.querySelector(".ui-ask-button")).toBeNull();
    expect(document.body.textContent).toContain("The product's screen");
  });

  it("applies a proposal from the user's Claude and undoes it", async () => {
    const calls = serve(STATUS, (c) => {
      if (c.url.endsWith("/proposals/p1/apply")) return json({ proposal: { ...PROPOSAL, status: "applied", change_id: "c1" }, change: { id: "c1" } });
      if (c.url.endsWith("/changes/c1/undo")) return json({ ...SPACE, dashboards: [] });
      return undefined;
    });
    await mountShell("/crm/deals");
    await act(async () => (document.querySelector(".ui-ask-button") as HTMLButtonElement).click());
    await until(".ai-prop");
    const card = document.querySelector(".ai-prop")!;
    expect(card.textContent).toContain("Create the dashboard");
    expect(card.querySelector(".ai-prop-reason")?.textContent).toContain("every morning");
    expect(card.querySelectorAll(".ai-prop-details li")).toHaveLength(2);
    await act(async () => button("Apply")!.click());
    await settle();
    expect(calls.some((c) => c.method === "POST" && c.url.endsWith("/api/assistant/proposals/p1/apply"))).toBe(true);
    expect(calls.filter((c) => c.url.endsWith("/space")).length).toBeGreaterThan(1);
    expect(document.querySelector(".ai-prop-applied")).not.toBeNull();
    expect(document.querySelector(".ai-tab")?.querySelector(".ai-badge")).toBeNull();
    expect(document.querySelector(".ui-ask-badge")?.textContent).toBe("2");
    await act(async () => button("Undo")!.click());
    await settle();
    expect(calls.some((c) => c.url.endsWith("/changes/c1/undo"))).toBe(true);
    expect(document.querySelector(".ai-prop")?.textContent).toContain("Applied, then undone");
  });

  it("discards a proposal with the user's reason", async () => {
    const calls = serve(STATUS, (c) => (c.url.endsWith("/proposals/p1/discard") ? json({ proposal: { ...PROPOSAL, status: "discarded", note: "not now" } }) : undefined));
    await mountShell();
    await act(async () => (document.querySelector(".ui-ask-button") as HTMLButtonElement).click());
    await until(".ai-prop");
    await act(async () => button("Discard")!.click());
    const input = document.querySelector(".ai-prop-why input") as HTMLInputElement;
    await act(async () => {
      const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
      set.call(input, "not now");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => (document.querySelector(".ai-prop-why") as HTMLFormElement).requestSubmit());
    await settle();
    expect(calls.find((c) => c.url.endsWith("/proposals/p1/discard"))?.body).toEqual({ reason: "not now" });
    expect(document.querySelector(".ai-prop-discarded")?.textContent).toContain("Discarded");
  });

  it("says how to connect a Claude when nothing waits", async () => {
    serve({ ...STATUS, pending: 0 }, (c) => (c.url.endsWith("/proposals?status=pending") ? json({ proposals: [] }) : undefined));
    await mountShell();
    await act(async () => (document.querySelector(".ui-ask-button") as HTMLButtonElement).click());
    await until(".ai-hello");
    expect(document.querySelector(".ai-body")?.textContent).toContain("No proposals wait for you.");
    expect(document.querySelector(".ai-body a")?.getAttribute("href")).toBe("/my/claude");
  });

  it("shows the Connect your Claude page with the address, the command and the prompts", async () => {
    serve(STATUS);
    await mountShell("/my/claude");
    await until(".ai-connect");
    expect(document.querySelector("h1")?.textContent).toBe("Connect your Claude");
    const values = Array.from(document.querySelectorAll(".ui-copy-value")).map((x) => x.textContent);
    expect(values).toEqual(["https://market.example/mcp", "claude mcp add --transport http aemarket https://market.example/mcp"]);
    expect(document.querySelector(".ai-prompts")?.textContent).toContain("Build me a dashboard");
    expect(document.querySelector(".ai-connect")?.textContent).toContain("sees exactly what you can see");
  });

  it("draws My dashboards and a dashboard's widgets with links", async () => {
    serve(STATUS);
    await mountShell("/my/dashboards");
    await until(".ai-dlist");
    expect(document.querySelector("h1")?.textContent).toBe("My dashboards");
    expect(document.body.textContent).not.toContain("The product's screen");
    expect(document.querySelector(".ai-dlist")?.textContent).toContain("My open deals");
    act(() => root?.unmount());
    await mountShell("/my/dashboards/mine");
    await until(".ai-wtable a");
    expect(document.querySelector("h1")?.textContent).toBe("My open deals");
    expect(document.querySelector(".ai-kpi")?.textContent).toBe("7");
    expect(document.querySelector(".ai-kpi")?.getAttribute("href")).toBe("/crm/deals?view=deals.mine");
    expect(document.querySelectorAll(".ai-bars li")).toHaveLength(2);
    expect((document.querySelector(".ai-wtable a") as HTMLAnchorElement).getAttribute("href")).toBe("/crm/deals/d1");
  });

  it("shows My settings with the rules and the change log, and saves a preference", async () => {
    const calls = serve(STATUS, (c) => (c.method === "PUT" && c.url.endsWith("/prefs") ? json(SPACE) : undefined));
    await mountShell("/my/settings");
    await until(".ai-log");
    expect(document.querySelector(".ai-rules")?.textContent).toContain("Big deal moves");
    expect(document.querySelector(".ai-log")?.textContent).toContain("Create the dashboard");
    const sel = document.querySelector('select[aria-label="Start page"]') as HTMLSelectElement;
    await act(async () => {
      sel.value = "/crm/deals";
      sel.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await settle();
    const put = calls.find((c) => c.method === "PUT");
    expect(put?.body).toMatchObject({ prefs: { landing: "/crm/deals" }, summary: "Start on CRM › Deals" });
  });
});
