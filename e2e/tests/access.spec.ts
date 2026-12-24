import { expect, PEOPLE, scenario } from "../lib/scenario.ts";
import { makeCompany, makeDeal, makePipeline, win } from "../lib/steps.ts";

scenario("sign-in", async ({ world, as, visitor, given, when, then, tag }) => {
  await given(1, async () => {
    await makeCompany(await as(PEOPLE.olga), `Secret Shipping ${tag}`);
  });
  const page = await visitor();
  await when(1, async () => {
    await page.goto(world.crm);
    await page.getByRole("link", { name: PEOPLE.olga.name }).click();
  });
  await then(1, async () => {
    await page.getByRole("button", { name: "Account and settings" }).click();
    await expect(page.getByRole("menuitem", { name: `Signed in as ${PEOPLE.olga.id}` })).toBeVisible();
  });
  const other = await visitor();
  await when(2, async () => {
    await other.goto(world.crm);
    await other.getByRole("link", { name: PEOPLE.sam.name }).click();
  });
  await then(2, async () => {
    await expect(other.getByText(/no access|does not have access/i)).toBeVisible();
    const state = await other.evaluate(async () => {
      const r = await fetch("/api/state");
      return { status: r.status, body: await r.text() };
    });
    expect(state.status).toBe(401);
    expect(state.body).not.toContain("Secret Shipping");
  });
  await when(3, async () => {
    await page.getByRole("menuitem", { name: "Sign out" }).click();
  });
  await then(3, async () => {
    await expect(page.getByRole("heading", { name: "Who are you?" })).toBeVisible();
    await page.goto(`${world.crm}/crm/deals`);
    await expect(page.getByRole("heading", { name: "Who are you?" })).toBeVisible();
  });
});

scenario("access-by-role", async ({ as, given, when, then, tag }) => {
  const olga = await as(PEOPLE.olga);
  const title = `Night trains ${tag}`;
  let deal = { id: "" };
  const status = async () => (await olga.ask<{ status: string }>("GET", `/api/crm/deals/${deal.id}`)).status;
  // The scenarios share a world: Vera is a viewer again afterwards.
  const policy = await olga.ask("GET", "/api/access/policy");
  await given(1, async () => {
    const company = await makeCompany(olga, `Night Rail ${tag}`);
    deal = await makeDeal(olga, title, company.id, await makePipeline(olga, `Sales ${tag}`));
  });
  const vera = await as(PEOPLE.vera);
  await when(1, () => vera.open(`/crm/deals/${deal.id}`));
  await then(1, async () => {
    await expect(vera.page.getByRole("heading", { name: title })).toBeVisible();
    await expect(vera.page.getByText("View only")).toBeVisible();
    await expect(vera.page.getByRole("button", { name: /^(Won|Lost)$/, disabled: false })).toHaveCount(0);
  });
  await when(2, async () => {
    const r = await vera.send("POST", `/api/crm/deals/${deal.id}/win`, {});
    expect(r.status).toBe(403);
  });
  await then(2, async () => {
    expect(await status()).toBe("open");
  });
  const rita = await as(PEOPLE.rita);
  await when(3, () => rita.open(`/crm/deals/${deal.id}`));
  await then(3, async () => {
    await expect(rita.page.getByRole("button", { name: "Account and settings" })).toBeVisible();
    await expect(rita.page.getByText(title)).toHaveCount(0);
    await expect(rita.page.getByRole("link", { name: "CRM", exact: true })).toHaveCount(0);
    expect((await rita.send("GET", `/api/crm/deals/${deal.id}`)).status).toBe(403);
  });
  try {
    await when(4, async () => {
      await olga.open("/access");
      await olga.page.getByRole("combobox", { name: "Role for vera" }).selectOption({ label: "Editor" });
      await olga.page.getByRole("button", { name: "Save access settings" }).click();
      await expect(olga.page.getByText("The access settings are saved.")).toBeVisible();
    });
    await then(4, async () => {
      await vera.page.reload();
      await win(vera);
      await expect.poll(status).toBe("won");
    });
  } finally {
    await olga.ask("PUT", "/api/access/policy", policy);
  }
});
