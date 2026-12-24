// What several scenarios set up or do the same way.
import type { Locator, Page } from "@playwright/test";

import type { Seat } from "./scenario.ts";

export interface Pipeline {
  id: string;
  name: string;
  stages: { id: string; name: string }[];
}

export const makePipeline = (admin: Seat, name: string) =>
  admin.ask<Pipeline>("POST", "/api/crm/pipelines", {
    name,
    stages: [{ name: "Talk", probability: 20 }, { name: "Proposal", probability: 50 }, { name: "Contract", probability: 80 }],
  });

export const makeCompany = (seat: Seat, name: string, more: object = {}) =>
  seat.ask<{ id: string }>("POST", "/api/companies", { name, segment: "dream100", tier: 2, ...more });

export const makeDeal = (seat: Seat, title: string, companyId: string, p: Pipeline, more: object = {}) =>
  seat.ask<{ id: string }>("POST", "/api/crm/deals", { title, company_id: companyId, pipeline_id: p.id, stage_id: p.stages[0]?.id, status: "open", ...more });

/** choose picks an option of the program's own select. */
export async function choose(where: Page | Locator, label: string, option: string) {
  const page = "page" in where ? where.page() : where;
  await where.getByRole("button", { name: label, exact: false }).or(where.getByRole("combobox", { name: label })).first().click();
  const list = page.getByRole("option", { name: option }).first();
  await list.click();
}

/** A person reads the form before sending it; the program holds what comes
 *  sooner than three seconds for review. */
export const readForm = (page: Page) => page.waitForTimeout(3_200);

/** winButton and loseButton are at the head of a deal; the stages below it
 *  have a Won and a Lost of their own. */
export const winButton = (seat: Seat) => seat.page.getByRole("button", { name: "Won", exact: true }).and(seat.page.locator(".dl-won-btn"));
export const loseButton = (seat: Seat) => seat.page.getByRole("button", { name: "Lost", exact: true }).and(seat.page.locator(".dl-lost-btn"));

/** win marks the open deal won; it has no amount, so the program asks. */
export async function win(seat: Seat) {
  await winButton(seat).click();
  await seat.page.getByRole("dialog").getByRole("button", { name: "Mark won" }).click();
  await seat.page.getByRole("button", { name: "Reopen" }).waitFor();
}
