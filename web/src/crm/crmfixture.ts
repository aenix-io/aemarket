// A made-up CRM for the Deals tests: two pipelines, five deals and a few
// activities. Invented names only.

import type { Activity, CrmData, CrmPipeline, DealView } from "./dealsApi";

export const TODAY = "2026-12-03";

export const sales: CrmPipeline = {
  id: "p1",
  name: "Sales",
  order: 1,
  stages: [
    { id: "s1", name: "Qualified", probability: 20, rotting_days: 10 },
    { id: "s2", name: "Proposal", probability: 60, key_fields: ["amount", "billing"] },
    { id: "s3", name: "Client", probability: 100, kind: "won" },
    { id: "s4", name: "Lost", probability: 0, kind: "lost" },
  ],
};

export const partners: CrmPipeline = {
  id: "p2",
  name: "Partners",
  order: 2,
  stages: [
    { id: "t1", name: "Reviewing", probability: 10 },
    { id: "t2", name: "Signed", probability: 0, kind: "open" },
  ],
};

function deal(over: Partial<DealView> & { id: string; title: string }): DealView {
  return {
    status: "open",
    pipeline_id: "p1",
    stage_id: "s1",
    owner: "tym83",
    amount_report: 0,
    report_currency: "EUR",
    effective_probability: 20,
    weighted: 0,
    mrr: 0,
    arr: 0,
    days_in_stage: 3,
    age_days: 30,
    created_at: "2026-11-03T10:00:00Z",
    ...over,
  } as DealView;
}

export const deals: DealView[] = [
  deal({ id: "d1", title: "Acme — Cozystack PoC", company_id: "c1", person_ids: ["p1"], primary_person_id: "p1", amount: 24000, currency: "EUR", amount_report: 24000, weighted: 4800, expected_close: "2026-12-20" }),
  deal({
    id: "d2",
    title: "Beta — support",
    company_id: "c2",
    stage_id: "s2",
    amount: 1000,
    currency: "USD",
    amount_report: 920,
    weighted: 552,
    billing: "monthly",
    mrr: 920,
    arr: 11040,
    days_in_stage: 25,
    rotting: false,
    effective_probability: 60,
    next_step: "Send the order form",
    next_step_at: "2026-12-05",
    fields: { region: "EMEA" },
  }),
  deal({ id: "d3", title: "Gamma — lead", company_id: "c3", status: "lead", pipeline_id: undefined, stage_id: undefined, source: "inbound" }),
  deal({ id: "d4", title: "Delta — won", company_id: "c4", status: "won", stage_id: "s3", won_at: "2026-11-30T09:00:00Z", amount: 5000, amount_report: 5000 }),
  deal({ id: "d5", title: "Old partner deal", company_id: "c2", pipeline_id: "p2", stage_id: "t1", days_in_stage: 40, rotting: true }),
];

export const activities: Activity[] = [
  { id: "a1", kind: "task", subject: "Book the demo", due: "2026-12-04", deal_id: "d1", owner: "tym83" } as Activity,
  { id: "a2", kind: "task", subject: "Later task", due: "2026-12-10", deal_id: "d1", owner: "tym83" } as Activity,
  { id: "a3", kind: "call", subject: "Done call", done: true, deal_id: "d2", owner: "tym83" } as Activity,
];

export function crmData(over: Partial<CrmData> = {}): CrmData {
  return {
    config: {
      pipelines: [sales, partners],
      fields: [{ key: "region", entity: "deal", label: "Region", type: "text" }],
      layouts: [],
      lists: { lost_reasons: ["No budget", "Timing"], deal_types: ["new_business"], sources: ["inbound", "outbound"], products: [] },
    },
    layouts: {
      deal: { entity: "deal", sections: [{ title: "Details", fields: ["title", "company_id", "stage_id", "amount", "region"] }] },
    },
    report_currency: "EUR",
    deals,
    activities,
    counts: {},
    targets: {},
    ...over,
  };
}
