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
import { dashboardFixture, factsFixture } from "../strategy/fixture";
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
