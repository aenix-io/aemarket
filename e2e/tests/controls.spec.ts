// The controls of every screen: each button, link, field and tab a person
// can use, by the name a screen reader gives it, compared with the lists in
// tests/controls. A control that disappears or changes its name fails here,
// and an intended change shows in the diff of the list, where a person sees
// it. New lists: npx playwright test controls --update-snapshots
import type { Page } from "@playwright/test";

import { expect, PEOPLE, signIn, test } from "../lib/scenario.ts";
import { makeCompany, makeDeal, makePipeline } from "../lib/steps.ts";
import { World } from "../lib/world.ts";

const CONTROL = /^\s*- '?((?:button|link|textbox|combobox|searchbox|spinbutton|checkbox|radio|switch|tab|menuitem|menuitemcheckbox|menuitemradio|slider) "(?:[^"\\]|\\.)*")/;

/** controls lists the page's controls, one a line in the order of the page. */
async function controls(page: Page): Promise<string> {
  const lines = (await page.locator("body").ariaSnapshot()).split("\n").flatMap((l) => {
    const found = CONTROL.exec(l)?.[1];
    return found ? [found] : [];
  });
  return `${lines.join("\n")}\n`;
}

const SCREENS: Record<string, string> = {
  start: "/", companies: "/companies", signals: "/signals", events: "/events", deals: "/crm/deals", deal: "/crm/deals/DEAL", accounts: "/crm/accounts",
  account: "/crm/accounts/COMPANY", contacts: "/crm/contacts", contact: "/crm/contacts/PERSON", tasks: "/crm/tasks", mail: "/crm/mail",
  "crm-settings": "/crm/settings", campaigns: "/campaigns", forms: "/forms", form: "/forms/FORM", "form-settings": "/forms/FORM?tab=settings",
  submissions: "/forms/submissions", review: "/forms/review", conferences: "/conferences", conference: "/conferences/CONFERENCE",
  articles: "/content/articles", space: "/my/dashboards", import: "/import", mailboxes: "/mailboxes", settings: "/settings", access: "/access",
};

// Not in the shared world: the scenarios fill that one in any order.
test("controls of every screen", async ({ browser, contextOptions, viewport, isMobile }) => {
  test.setTimeout(120_000);
  const world = await World.start();
  try {
    const olga = await signIn(world, browser, { ...contextOptions, viewport, isMobile }, PEOPLE.olga);
    const { page } = olga;
    const pipeline = await makePipeline(olga, "Sales");
    const company = await makeCompany(olga, "Lantern Works");
    const person = await olga.ask<{ id: string }>("POST", "/api/people", { name: "Nils Lamp", company_id: company.id, email: "nils@lantern.test" });
    const deal = await makeDeal(olga, "Street lights", company.id, pipeline, { person_ids: [person.id] });
    const form = await olga.ask<{ id: string }>("POST", "/api/crm/forms", {
      slug: "cfp", title: "Call for papers", language: "en", active: true, review: true, target: { kind: "none" },
      fields: [{ key: "name", label: "Name", type: "text", required: true, maps_to: "person.name" }, { key: "talk_title", label: "Title", type: "text", required: true }],
    });
    const conference = await olga.ask<{ id: string }>("POST", "/api/crm/conferences", { name: "Lamp Days", starts: "2027-05-10", ends: "2027-05-11", status: "announced", form_ids: [form.id] });
    const ids: Record<string, string> = { DEAL: deal.id, COMPANY: company.id, PERSON: person.id, FORM: form.id, CONFERENCE: conference.id };

    for (const [name, path] of Object.entries(SCREENS)) {
      await test.step(name, async () => {
        await olga.open(path.replace(/[A-Z]{4,}/, (k) => ids[k] ?? k));
        await expect(page.getByRole("button", { name: "Open the status" })).toBeVisible();
        await page.waitForLoadState("networkidle");
        // A screen is there when its list of controls stays the same.
        let last = "";
        let same = 0;
        await expect.poll(async () => {
          const now = await controls(page);
          same = now === last ? same + 1 : 0;
          last = now;
          return same;
        }, { intervals: [200] }).toBeGreaterThanOrEqual(4);
        expect.soft(last).toMatchSnapshot(`${name}.txt`);
      });
    }
    await test.step("form-page", async () => {
      await page.goto(`${world.crm}/f/cfp`);
      expect.soft(await controls(page)).toMatchSnapshot("form-page.txt");
    });
  } finally {
    await world.stop();
  }
});
