import type { Page } from "@playwright/test";

import { expect, PEOPLE, scenario, type Seat } from "../lib/scenario.ts";
import { choose, makePipeline, readForm } from "../lib/steps.ts";
import type { World } from "../lib/world.ts";

const FIELDS = [
  { key: "name", label: "Your name", type: "text", required: true, maps_to: "person.name" },
  { key: "email", label: "Work email", type: "email", required: true, maps_to: "person.email" },
  { key: "company", label: "Company", type: "text", required: true, maps_to: "company.name" },
  { key: "message", label: "Message", type: "textarea" },
];

const makeForm = (admin: Seat, form: object) => admin.ask<{ id: string; slug: string }>("POST", "/api/crm/forms", { language: "en", active: true, ...form });

/** strictPolicy is what a careful site sends: nothing by default, and of the
 *  program only its script and the address the form is sent to. */
const strictPolicy = (w: World) =>
  `default-src 'none'; script-src ${w.crm}; connect-src ${w.crm}; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`;

scenario("form-on-another-site", async ({ world, as, visitor, given, when, then, tag }) => {
  const slug = `talk-${tag}`;
  const path = `/contact-${tag}`;
  const stopped: string[] = [];
  let page: Page | undefined;
  await given(1, async () => {
    await makeForm(await as(PEOPLE.olga), {
      slug, title: "Book a talk", fields: FIELDS, target: { kind: "none" }, thank_you: "Thank you, we will write tomorrow.", allowed_origins: [world.site],
    });
  });
  await given(2, async () => {
    world.pages.set(path, {
      csp: strictPolicy(world),
      html: `<!doctype html><html lang="en"><title>Contact</title><h1>Contact us</h1><div data-aemarket-form="${slug}"></div><script src="${world.crm}/f/${slug}.js"></script></html>`,
    });
    page = await visitor();
    page.on("console", (m) => {
      if (/Content Security Policy/i.test(m.text())) {
        stopped.push(m.text());
      }
    });
    await page.goto(world.site + path);
  });
  if (!page) {
    throw new Error("the visitor has no page");
  }
  const visitorPage: Page = page;
  await when(1, async () => {
    await visitorPage.getByLabel("Your name").fill("Lena Holm");
    await visitorPage.getByLabel("Work email").fill("lena at holm");
    await visitorPage.getByLabel("Company").fill(`Holm Timber ${tag}`);
    await visitorPage.getByRole("button", { name: "Send" }).click();
  });
  await then(1, async () => {
    await expect(visitorPage.getByLabel("Work email")).toHaveAttribute("aria-invalid", "true");
    await expect(visitorPage.getByText(/valid email/i)).toBeVisible();
  });
  await then(4, async () => {
    await expect(visitorPage.locator('input[name="_website"]')).not.toBeInViewport();
  });
  await when(2, async () => {
    await visitorPage.getByLabel("Work email").fill(`lena-${tag}@holm.test`);
    await readForm(visitorPage);
    await visitorPage.getByRole("button", { name: "Send" }).click();
  });
  await then(2, () => expect(visitorPage.getByText("Thank you, we will write tomorrow.")).toBeVisible());
  await then(3, async () => {
    expect(stopped).toEqual([]);
  });
});

scenario("submission-becomes-deal", async ({ world, as, visitor, given, when, then, tag }) => {
  const erik = await as(PEOPLE.erik);
  const company = `Baker Street Bikes ${tag}`;
  const slug = `offer-${tag}`;
  await given(1, async () => {
    const olga = await as(PEOPLE.olga);
    const p = await makePipeline(olga, `Inbound ${tag}`);
    await makeForm(olga, {
      slug, title: `Get an offer ${tag}`, fields: FIELDS, notify: [PEOPLE.erik.id],
      target: { kind: "deal", pipeline_id: p.id, stage_id: p.stages[0]?.id, owner: PEOPLE.erik.id, title_template: "{company}: an offer" },
    });
  });
  await when(1, async () => {
    const page = await visitor();
    await page.goto(`${world.crm}/f/${slug}`);
    await page.getByLabel("Your name").fill("Miles Baker");
    await page.getByLabel("Work email").fill(`miles-${tag}@bikes.test`);
    await page.getByLabel("Company").fill(company);
    await page.getByLabel("Message").fill("Twenty bicycles,\n  two of them for children.");
    await readForm(page);
    await page.getByRole("button", { name: "Send" }).click();
    await expect(page.getByRole("status").or(page.getByText(/thank/i)).first()).toBeVisible();
  });
  const item = erik.page.getByRole("region", { name: "Notifications" }).getByRole("listitem").filter({ hasText: tag });
  await then(1, async () => {
    await erik.page.reload();
    await erik.page.getByRole("button", { name: /^Reminders/ }).click();
    await expect(item).toBeVisible();
  });
  await when(2, () => item.getByRole("button").first().click());
  await then(2, async () => {
    await expect(erik.page.getByRole("heading", { level: 1, name: `${company}: an offer` })).toBeVisible();
    await expect(erik.page.getByText("Miles Baker").first()).toBeVisible();
    await expect(erik.page.getByText(company).first()).toBeVisible();
  });
  await then(3, async () => {
    await erik.open("/forms/submissions");
    await erik.page.getByRole("row", { name: company }).getByRole("gridcell").nth(1).click();
    await expect(erik.page.getByText("two of them for children.").first()).toBeVisible();
  });
});

scenario("conference-review", async ({ world, as, visitor, given, when, then, tag }) => {
  const olga = await as(PEOPLE.olga);
  const slug = `cfp-${tag}`;
  const talk = `Lighthouses on Kubernetes ${tag}`;
  const conference = `Harbour Days ${tag}`;
  let form = { id: "" };
  let confId = "";
  await given(1, async () => {
    form = await makeForm(olga, {
      slug, title: `Call for papers ${tag}`, review: true, reviewers: [PEOPLE.rita.id], target: { kind: "none" },
      fields: [
        { key: "name", label: "Your name", type: "text", required: true, maps_to: "person.name" },
        { key: "email", label: "Email", type: "email", required: true, maps_to: "person.email" },
        { key: "talk_title", label: "Title of the talk", type: "text", required: true },
        { key: "abstract", label: "Abstract", type: "textarea", required: true },
      ],
    });
    confId = (await olga.ask<{ id: string }>("POST", "/api/crm/conferences", { name: conference, starts: "2027-05-10", ends: "2027-05-11", time_zone: "Europe/Prague", status: "announced", form_ids: [form.id] })).id;
  });
  await when(1, async () => {
    const page = await visitor();
    await page.goto(`${world.crm}/f/${slug}`);
    await page.getByLabel("Your name").fill("Ada Beacon");
    await page.getByLabel("Email").fill(`ada-${tag}@beacon.test`);
    await page.getByLabel("Title of the talk").fill(talk);
    await page.getByLabel("Abstract").fill("How forty lighthouses share one cluster.");
    await readForm(page);
    await page.getByRole("button", { name: "Send" }).click();
    await expect(page.getByLabel("Your name")).toHaveCount(0);
  });
  const rita = await as(PEOPLE.rita);
  await then(1, async () => {
    await rita.open(`/forms/review?form=${form.id}`);
    await expect(rita.page.getByRole("heading", { name: talk })).toBeVisible();
    await expect(rita.page.getByText("How forty lighthouses share one cluster.")).toBeVisible();
    await expect(rita.page.getByText("Ada Beacon")).toHaveCount(0);
    expect((await rita.send("GET", `/api/crm/submissions?form=${form.id}`)).body).not.toContain("Ada Beacon");
  });
  await when(2, async () => {
    await rita.page.getByRole("radio", { name: "4" }).click();
    await rita.page.getByRole("button", { name: /Save and next/ }).click();
    await expect(rita.page.getByText("You scored every submission")).toBeVisible();
  });
  await when(3, async () => {
    await olga.ask("POST", `/api/crm/forms/${form.id}/review`, { closed: true });
    await olga.open(`/conferences/${confId}?tab=decisions`);
    await choose(olga.page, `Decision on ${talk}`, "Accept");
  });
  await then(2, async () => {
    await expect(olga.page.getByText(/^4(\.00?)?$/).first()).toBeVisible();
  });
  await then(3, async () => {
    await olga.page.reload();
    await expect(olga.page.getByText(talk).first()).toBeVisible();
    await expect(olga.page.getByText(/^Accept/).first()).toBeVisible();
    const subs = await olga.ask<{ decision?: string }[]>("GET", `/api/crm/submissions?form=${form.id}`);
    expect(subs.map((s) => s.decision)).toEqual(["accepted"]);
  });
});
