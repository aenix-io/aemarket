// @vitest-environment jsdom
//
// The sending settings and the person's data request parts (export,
// erasure dialog) through axe-core, drawn in a live React root so the
// dialog opens as it does in the app.

import axe from "axe-core";
import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";

import { SalesProvider } from "../context";
import type { CampaignSettings } from "../crm/campaignsApi";
import { DataRequestActions, LegalBasisBlock } from "../crm/PersonCompliance";
import { SettingsForm } from "../crm/SendingSettings";
import type { PersonRecord } from "../crm/types";
import { salesCtx, salesState } from "../fixture";
import { parseRoute } from "../routes";
import { AppProviders } from "../ui/AppShell";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const SETTINGS: CampaignSettings = {
  sending_domain: "news.example.com",
  main_domain: "example.com",
  dkim_selectors: ["s1"],
  ramp: { start: 50, growth: 1.5, max_bounce_rate: 0.02, max_complaint_rate: 0.001 },
  provider_per_hour: { gmail: 200 },
  engaged_days: 90,
  click_tracking: false,
  postal_address: "Example street 1\n10115 Berlin",
  hold: { window_sends: 500, warn_bounce_rate: 0.02, hold_bounce_rate: 0.05, warn_complaint_rate: 0.001, hold_complaint_rate: 0.003 },
  sequence_footer: null,
  seed_addresses: ["seed@example.com"],
};

const PERSON = { id: "p1", name: "Jane Roe", legal_basis: { basis: "consent", source: "form", at: "2026-12-01T10:00:00Z" } } as unknown as PersonRecord;

afterEach(() => {
  document.body.innerHTML = "";
});

async function mount(node: ReactElement, admin: boolean) {
  const el = document.createElement("div");
  document.body.appendChild(el);
  const root = createRoot(el);
  const r = parseRoute("/crm/contacts/p1", "");
  await act(async () =>
    root.render(
      <AppProviders>
        <SalesProvider value={salesCtx({ ...salesState(), can_admin: admin, can_write: true }, r)}>
          <main>
            <h1>Page</h1>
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
  document.title = "aemarket";
  const res = await axe.run(document.body, {
    runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"] },
    rules: { "color-contrast": { enabled: false } },
    resultTypes: ["violations"],
  });
  return res.violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`);
}

describe("axe-core finds no serious violation on", () => {
  it("the sending settings an admin edits", async () => {
    await mount(<SettingsForm initial={SETTINGS} admin onSaved={() => undefined} />, true);
    expect(document.body.textContent).toContain("Save the sending settings");
    expect(await seriousViolations()).toEqual([]);
  });

  it("the sending settings a viewer reads", async () => {
    await mount(<SettingsForm initial={SETTINGS} admin={false} onSaved={() => undefined} />, false);
    expect(await seriousViolations()).toEqual([]);
  });

  it("the legal basis and the erasure dialog", async () => {
    const el = await mount(
      <>
        <LegalBasisBlock p={PERSON} onSaved={() => undefined} />
        <DataRequestActions p={PERSON} />
      </>,
      true,
    );
    const open = [...el.querySelectorAll("button")].find((b) => b.textContent === "Erase person");
    expect(open).toBeDefined();
    await act(async () => open!.click());
    expect(document.body.querySelector('[role="dialog"]')?.textContent).toContain("Erase Jane Roe");
    expect(await seriousViolations()).toEqual([]);
  });
});
