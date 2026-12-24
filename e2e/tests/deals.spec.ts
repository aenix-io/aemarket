import { expect, PEOPLE, scenario, type Seat } from "../lib/scenario.ts";
import { choose, loseButton, makeCompany, makeDeal, makePipeline, win, winButton, type Pipeline } from "../lib/steps.ts";

interface Deal {
  id: string;
  status: string;
  stage_id?: string;
  lost_reason?: string;
}

const dealByTitle = async (seat: Seat, title: string) => {
  const found = (await seat.ask<{ deals: (Deal & { title: string })[] }>("GET", "/api/crm")).deals.find((d) => d.title === title);
  if (!found) {
    throw new Error(`no deal ${title}`);
  }
  return found;
};

scenario("company-and-person", async ({ as, given, when, then, tag }) => {
  const company = `Fjord Ferries ${tag}`;
  const person = `Nora Quay ${tag}`;
  const erik = await as(PEOPLE.erik);
  await given(1, async () => {
    expect((await erik.ask<{ role: string }>("GET", "/api/me")).role).toBe("editor");
  });
  await when(1, async () => {
    await erik.open("/crm/accounts");
    await erik.page.getByRole("button", { name: "New company" }).first().click();
    const dialog = erik.page.getByRole("dialog", { name: "New company" });
    await dialog.getByLabel("Name").fill(company);
    await dialog.getByRole("button", { name: /^(Create|Add)/ }).click();
    await expect(dialog).toHaveCount(0);
  });
  await when(2, async () => {
    await erik.open("/crm/contacts");
    await erik.page.getByRole("button", { name: "New person" }).first().click();
    const dialog = erik.page.getByRole("dialog", { name: "New person" });
    await dialog.getByLabel("Name").fill(person);
    await choose(dialog, "Company", company);
    await dialog.getByRole("button", { name: /^(Create|Add)/ }).click();
    await expect(dialog).toHaveCount(0);
  });
  await then(1, async () => {
    const { companies } = await erik.ask<{ companies: { id: string; name: string }[] }>("GET", "/api/state");
    await erik.open(`/crm/accounts/${companies.find((c) => c.name === company)?.id}`);
    await expect(erik.page.getByRole("heading", { name: company })).toBeVisible();
    await expect(erik.page.getByText(person).first()).toBeVisible();
  });
  await then(2, async () => {
    const vera = await as(PEOPLE.vera);
    await vera.open("/crm/contacts");
    await vera.page.getByRole("textbox", { name: "Search people" }).fill(person);
    await vera.page.getByText(person).first().click();
    await expect(vera.page.getByText(company).first()).toBeVisible();
  });
});

scenario("deal-stages", async ({ as, given, when, then, tag }) => {
  const title = `Harbour cloud ${tag}`;
  const company = `Harbour Works ${tag}`;
  const erik = await as(PEOPLE.erik);
  let p: Pipeline | undefined;
  await given(1, async () => {
    p = await makePipeline(await as(PEOPLE.olga), `Sales ${tag}`);
    await makeCompany(erik, company);
  });
  const stage = (seat: Seat, name: string) =>
    seat.page.getByRole("navigation", { name: `${p?.name}: stages` }).locator('[aria-current="step"]', { hasText: name });
  await when(1, async () => {
    await erik.open("/crm/deals");
    await erik.page.getByRole("button", { name: "New deal" }).first().click();
    const dialog = erik.page.getByRole("dialog", { name: "New deal" });
    await dialog.getByLabel("Title").fill(title);
    await choose(dialog, "Company", company);
    await choose(dialog, "Pipeline", p?.name ?? "");
    await dialog.getByRole("button", { name: "Create deal" }).click();
    await expect(dialog).toHaveCount(0);
  });
  const deal = await dealByTitle(erik, title);
  await then(1, async () => {
    await erik.open(`/crm/deals/${deal.id}`);
    await expect(stage(erik, "Talk")).toBeVisible();
  });
  await when(2, async () => {
    await erik.page.getByRole("button", { name: "Proposal", exact: true }).click();
    await expect(stage(erik, "Proposal")).toBeVisible();
  });
  const vera = await as(PEOPLE.vera);
  await then(2, async () => {
    await vera.open(`/crm/deals/${deal.id}`);
    await expect(stage(vera, "Proposal")).toBeVisible();
  });
  await when(3, async () => {
    await win(erik);
    await expect(erik.page.getByRole("button", { name: "Reopen" })).toBeVisible();
  });
  await then(3, async () => {
    await vera.page.reload();
    await expect(vera.page.getByText("Won", { exact: true }).first()).toBeVisible();
    expect((await dealByTitle(erik, title)).status).toBe("won");
    const { stage_history: moves } = await erik.ask<{ stage_history: { stage_id?: string }[] }>("GET", `/api/crm/deals/${deal.id}`);
    expect(moves.map((m) => m.stage_id).slice(0, 2)).toEqual([p?.stages[0]?.id, p?.stages[1]?.id]);
  });
});

scenario("deal-lost-and-reopened", async ({ as, given, when, then, tag }) => {
  const erik = await as(PEOPLE.erik);
  const title = `Mountain huts ${tag}`;
  let deal = { id: "" };
  await given(1, async () => {
    const p = await makePipeline(await as(PEOPLE.olga), `Sales ${tag}`);
    deal = await makeDeal(erik, title, (await makeCompany(erik, `Hut Union ${tag}`)).id, p);
    await erik.open(`/crm/deals/${deal.id}`);
  });
  await when(1, async () => {
    await loseButton(erik).click();
    const dialog = erik.page.getByRole("dialog");
    await dialog.getByText("No budget").click();
    await dialog.getByRole("button", { name: /^(Mark )?lost/i }).click();
    await expect(dialog).toHaveCount(0);
  });
  await then(1, async () => {
    await expect(erik.page.getByText("No budget").first()).toBeVisible();
    expect(await dealByTitle(erik, title)).toMatchObject({ status: "lost", lost_reason: "No budget" });
  });
  await when(2, () => erik.page.getByRole("button", { name: "Reopen" }).click());
  await then(2, async () => {
    await expect(winButton(erik)).toBeVisible();
    await expect.poll(async () => (await dealByTitle(erik, title)).status).toBe("open");
  });
});

scenario("deleted-deal-restored", async ({ as, given, when, then, tag }) => {
  const erik = await as(PEOPLE.erik);
  const olga = await as(PEOPLE.olga);
  const title = `Island school ${tag}`;
  const note = `Ask about the ferry timetable ${tag}`;
  let deal = { id: "" };
  await given(1, async () => {
    const p = await makePipeline(olga, `Sales ${tag}`);
    deal = await makeDeal(erik, title, (await makeCompany(erik, `Island Council ${tag}`)).id, p);
    await erik.ask("POST", "/api/crm/notes", { body: note, deal_id: deal.id });
  });
  await when(1, async () => {
    await erik.open(`/crm/deals/${deal.id}`);
    await erik.page.getByRole("button", { name: "More actions" }).click();
    await erik.page.getByRole("menuitem", { name: /delete/i }).click();
    const confirm = erik.page.getByRole("dialog").getByRole("button", { name: /delete/i });
    if (await confirm.isVisible().catch(() => false)) {
      await confirm.click();
    }
    // The program waits with the deletion while its message offers Undo.
    await expect.poll(async () => (await erik.send("GET", `/api/crm/deals/${deal.id}`)).status, { timeout: 20_000 }).toBe(404);
  });
  await then(1, async () => {
    await erik.open("/crm/deals");
    await expect(erik.page.getByRole("button", { name: "New deal" }).first()).toBeVisible();
    await expect(erik.page.getByText(title)).toHaveCount(0);
  });
  await when(2, async () => {
    await olga.open("/crm/settings?section=trash");
    await olga.page.getByRole("row", { name: title }).or(olga.page.getByRole("listitem").filter({ hasText: title })).getByRole("button", { name: /restore/i }).click();
    await expect.poll(async () => (await erik.send("GET", `/api/crm/deals/${deal.id}`)).status).toBe(200);
  });
  await then(2, async () => {
    await erik.open(`/crm/deals/${deal.id}`);
    await expect(erik.page.getByRole("heading", { name: title })).toBeVisible();
    await expect(erik.page.getByText(note).first()).toBeVisible();
  });
});
