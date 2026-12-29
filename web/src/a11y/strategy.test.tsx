// @vitest-environment jsdom
//
// The Strategy section's dashboard, document and month's form through
// axe-core, in the light and the dark theme, and what they show.

import axe from "axe-core";
import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import { parseRoute } from "../routes";
import { StrategyDashboardView } from "../strategy/Dashboard";
import { MarkdownDoc } from "../strategy/Document";
import { FactsForm } from "../strategy/Facts";
import { dashboardFixture, factsFixture, leadMapFixture } from "../strategy/fixture";
import { LeadMapView } from "../strategy/LeadMap";
import type { LeadQuery } from "../strategy/api";
import { AppProviders } from "../ui/AppShell";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

afterEach(() => {
  document.body.innerHTML = "";
  delete document.documentElement.dataset.theme;
});

async function mount(node: ReactElement) {
  const el = document.createElement("div");
  document.body.appendChild(el);
  const root = createRoot(el);
  const r = parseRoute("/strategy/dashboard", "");
  await act(async () =>
    root.render(
      <AppProviders>
        <SalesProvider value={salesCtx({ ...salesState(), can_strategy_read: true, can_strategy_write: true }, r)}>
          <main>
            <h1>Strategy</h1>
            {node}
          </main>
        </SalesProvider>
      </AppProviders>,
    ),
  );
  return el;
}

async function seriousViolations(): Promise<string[]> {
  document.documentElement.lang = "en";
  document.title = "Strategy";
  const res = await axe.run(document.body, {
    runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"] },
    rules: { "color-contrast": { enabled: false } },
    resultTypes: ["violations"],
  });
  return res.violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`);
}

describe("the Strategy section", () => {
  for (const theme of ["light", "dark"]) {
    it(`draws the dashboard with no serious violation, ${theme}`, async () => {
      document.documentElement.dataset.theme = theme;
      const el = await mount(<StrategyDashboardView dash={dashboardFixture()} />);
      const text = el.textContent ?? "";
      for (const want of ["What is behind", "Deals that came in", "Recurring revenue from 1 to 3 million", "Bridge: Recurring revenue", "Installs by itself", "n/a", "Funnel", "Left out: 1 deal without a deal type", "Marketing", "Resources", "Our team can install it"]) {
        expect(text, want).toContain(want);
      }
      expect(await seriousViolations()).toEqual([]);
    });
  }

  it("puts money first, nests what serves each goal under it, and engineering last", async () => {
    const el = await mount(<StrategyDashboardView dash={dashboardFixture()} leadMap={<p id="lm-slot">the map</p>} />);
    const groups = [...el.querySelectorAll(".st-group")].map((g) => g.getAttribute("aria-label"));
    expect(groups).toEqual(["Money", "Engineering"]);
    const money = el.querySelector("#st-group-money")!;
    const arr = money.querySelector(".st-goal-tree")!;
    const under = [...arr.querySelectorAll(".st-goal-under > section")].map((x) => x.getAttribute("aria-label"));
    expect(under).toEqual(["Bridge: Recurring revenue from 1 to 3 million", "Inbound", "Funnel", "Marketing"]);
    expect(arr.textContent).toContain("Serves: Recurring revenue from 1 to 3 million");
    expect(arr.textContent).toContain("Feeds: Recurring revenue from 1 to 3 million");
    const eng = [...el.querySelectorAll("#st-group-engineering .st-goal-under > section")].map((x) => x.getAttribute("aria-label"));
    expect(eng).toEqual(["Product", "Engineering readiness"]);
    expect(el.querySelector("#st-direction-product")?.textContent).toContain("made with the community");
    // Resources stand between the money and the engineering blocks, the map at the bottom.
    const tiers = [...el.querySelectorAll(".st-dash > .st-tier")];
    expect(tiers[0].querySelector("[aria-label=Resources]")).toBeTruthy();
    expect(tiers[1].querySelector("[aria-label=Resources]")).toBeNull();
    expect(el.querySelector(".st-dash > #lm-slot")).toBeTruthy();
  });

  for (const theme of ["light", "dark"]) {
    it(`draws the lead map with no serious violation, ${theme}`, async () => {
      document.documentElement.dataset.theme = theme;
      const el = await mount(<LeadMapView map={leadMapFixture()} q={{ unit: "deals" }} onQuery={() => undefined} currency="USD" today="2026-12-29" />);
      const text = el.textContent ?? "";
      for (const want of ["stage history starts in April", "From channel through cohort", "How far they got", "Deals created per week", "Companies two cohorts share", "Companies the outreach touched", "33%", "Someone wrote"]) {
        expect(text, want).toContain(want);
      }
      expect(await seriousViolations()).toEqual([]);
    });
  }

  it("filters the map from a band of the flow and a row, and opens a cell's deals", async () => {
    const asked: LeadQuery[] = [];
    const el = await mount(<LeadMapView map={leadMapFixture()} q={{ unit: "deals" }} onQuery={(q) => asked.push(q)} currency="USD" today="2026-12-29" />);
    const band = el.querySelector<SVGPathElement>(".st-lm-band[aria-label^='Events → Expo Europe']");
    expect(band).toBeTruthy();
    await act(async () => band?.dispatchEvent(new MouseEvent("click", { bubbles: true })));
    expect(asked.at(-1)).toEqual({ unit: "deals", channels: ["events"], cohorts: ["expo-eu"] });
    const row = [...el.querySelectorAll<HTMLButtonElement>(".st-lm-heat button")].find((b) => b.getAttribute("aria-label") === "Partners: filter the map to it");
    await act(async () => row?.click());
    expect(asked.at(-1)).toEqual({ unit: "deals", channels: ["partners"] });
    const cell = [...el.querySelectorAll<HTMLButtonElement>(".st-lm-heat button")].find((b) => b.getAttribute("aria-label")?.startsWith("Events · Discovery: 2"));
    expect(cell).toBeTruthy();
    await act(async () => cell?.click());
    expect(document.body.textContent).toContain("Events · Discovery");
  });

  it("shows only the counts without the right to read the CRM", async () => {
    const m = { ...leadMapFixture(), redacted: true, rows: undefined };
    const el = await mount(<LeadMapView map={m} q={{ unit: "deals" }} onQuery={() => undefined} currency="USD" today="2026-12-29" />);
    expect(el.textContent).toContain("hidden");
    expect(el.querySelectorAll(".st-lm-heat button[aria-label$='Show them']")).toHaveLength(0);
    expect(el.textContent).not.toContain("Someone wrote");
  });

  it("marks an optional cell of a goal's matrix as not applicable and a single readiness criterion as one column", async () => {
    const el = await mount(<StrategyDashboardView dash={dashboardFixture()} />);
    expect(el.querySelectorAll("#st-matrix-beta .st-cell-na")).toHaveLength(1);
    expect(el.querySelectorAll("#st-matrix-alpha .st-cell-na")).toHaveLength(0);
    expect(el.querySelectorAll("#st-product-alpha .st-cell")).toHaveLength(1);
  });

  it("opens the deals behind a number in the side panel", async () => {
    const el = await mount(<StrategyDashboardView dash={dashboardFixture()} />);
    const open = [...el.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.getAttribute("aria-label")?.startsWith("Deals that came in: 3"));
    expect(open).toBeTruthy();
    await act(async () => open?.click());
    expect(document.body.textContent).toContain("Left out: 1 deal without a deal type");
  });

  it("renders the document's tables and lists without HTML of its own", async () => {
    await mount(<MarkdownDoc text={"# Plan\n\nA paragraph with **bold**.\n\n| Goal | Target |\n|---|---|\n| ARR | 3 |\n\n- one\n- two\n\n<script>alert(1)</script>"} />);
    expect(document.querySelectorAll(".st-md-table td")).toHaveLength(2);
    expect(document.querySelectorAll(".st-doc li")).toHaveLength(2);
    expect(document.querySelector("script")).toBeNull();
    expect(await seriousViolations()).toEqual([]);
  });

  it("draws the month's form with what is missing and no serious violation", async () => {
    const el = await mount(<FactsForm view={factsFixture()} onMonth={() => undefined} onSaved={() => undefined} />);
    expect(el.textContent).toContain("Not entered for");
    expect((el.querySelector("#st-f-arr") as HTMLInputElement).value).toBe("1250000");
    expect(el.querySelectorAll(".st-field-missing")).toHaveLength(2);
    expect(await seriousViolations()).toEqual([]);
  });
});
