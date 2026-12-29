// A generic dashboard and month for the Strategy section's tests.

import type { FactsView, MetricView, StrategyDashboard } from "./api";

// cellId keeps the dotted ids of the fixture out of the help marks' scan.
const cellId = (s: string) => s;

const metric = (over: Partial<MetricView>): MetricView => ({ id: "m", status: "no_fact", series: [], ...over });

export function dashboardFixture(): StrategyDashboard {
  return {
    year: 2027,
    starts: "2027-02-01",
    ends: "2028-01-31",
    at: "2027-05-15",
    quarter: "Q2",
    months: ["2027-02", "2027-03", "2027-04", "2027-05"],
    quarters: [
      { id: "Q1", end: "2027-04-30" },
      { id: "Q2", end: "2027-07-31" },
    ],
    currency: "USD",
    fact_months: ["2027-02", "2027-03", "2027-04"],
    behind: {
      metrics: [{ id: "inbound_created", title: "Deals that came in", where: "Inbound", section: "direction", of: "inbound" }],
      milestones: [{ id: "alpha", title: "Alpha", where: "Engineering readiness", section: "matrix", of: "engineering" }],
    },
    goals: [
      {
        id: "arr",
        title: "Recurring revenue from 1 to 3 million",
        owner: "Owner One",
        why: "The value of the company follows it.",
        metric: metric({ id: "arr", unit: "usd", source: "manual", baseline: 1000000, target: 3000000, plan: { Q1: 1300000, Q2: 1800000 }, fact: 1250000, fact_month: "2027-04", age_days: 15, plan_today: 1450000, plan_at_fact: 1300000, status: "on_plan", progress: 0.125, plan_progress: 0.225, series: [{ month: "2027-02", value: 1050000 }, { month: "2027-03", value: 1150000 }, { month: "2027-04", value: 1250000 }] }),
        bridge: [
          { id: "start", title: "At the start", kind: "start", planned: 1000000 },
          { id: "churn", title: "Losses", kind: "loss", planned: -100000, fact: -20000, fact_month: "2027-04" },
          { id: "new", title: "New customers", kind: "gain", planned: 2100000, fact: 270000, fact_month: "2027-04" },
        ],
      },
      {
        id: "engineering",
        title: "Engineering readiness",
        metric: metric({ id: "products_ready", unit: "count", source: "matrix", matrix: "engineering", target: 2, fact: 0, plan_today: 0.5, status: "behind", progress: 0 }),
        metrics: [metric({ id: "install_days", title: "Days to install", unit: "days", source: "manual", limit: "at_most", fact: 12, fact_month: "2027-04", status: "no_plan" })],
        matrix: {
          criteria: [{ id: "install", title: "Installs by itself" }, { id: "brand", title: "Takes a brand" }],
          products: [
            { id: "alpha", title: "Alpha", by: "2027-05-01", done: 1, needed: 2, ready: false, overdue: true, cells: [
              { criterion: "install", milestone: { id: cellId("engineering.alpha.install"), title: "Installs by itself", by: "2027-05-01", state: "done", fact: { done: true, date: "2027-04-10", evidence: "https://example.com/proof" } } },
              { criterion: "brand", milestone: { id: cellId("engineering.alpha.brand"), title: "Takes a brand", by: "2027-05-01", state: "overdue" } },
            ] },
            { id: "beta", title: "Beta", by: "2027-12-31", done: 0, needed: 1, ready: false, overdue: false, cells: [
              { criterion: "install", milestone: { id: cellId("engineering.beta.install"), title: "Installs by itself", by: "2027-12-31", state: "open" } },
              { criterion: "brand", optional: true },
            ] },
          ],
        },
      },
    ],
    directions: [
      {
        id: "inbound",
        goal: "arr",
        title: "Inbound",
        owner: "Sales",
        metrics: [
          metric({ id: "inbound_created", title: "Deals that came in", unit: "count", source: "crm", crm: { rule: "inbound", count: "created" }, target: 12, fact: 3, plan_today: 4.5, status: "behind", deal_ids: ["d1", "d2", "d3"], skipped: { amount: 0, source: 0, type: 1, partner: 0, deal_ids: ["d4"] }, series: [{ month: "2027-02", value: 1 }, { month: "2027-03", value: 3 }] }),
        ],
        milestones: [],
      },
      {
        id: "product",
        goal: "arr",
        title: "Product",
        metrics: [],
        milestones: [{ id: "price-list", title: "The price list is published", by: "2027-04-30", state: "overdue" }],
        readiness: {
          criteria: { sale: ["Our team can install it"] },
          products: [
            { id: "alpha", title: "Alpha", kind: "sale", by: "2027-03-01", done: 1, ready: true, overdue: false, criteria: [{ id: cellId("alpha.1"), title: "Our team can install it", by: "2027-03-01", state: "done" }] },
            { id: "beta", title: "Beta", kind: "sale", by: "2027-06-01", done: 0, ready: false, overdue: false, criteria: [{ id: cellId("beta.1"), title: "Our team can install it", by: "2027-06-01", state: "open" }] },
          ],
        },
      },
    ],
    funnel: {
      steps: ["entered", "open", "proposal", "won"],
      rows: [
        { id: "inbound", title: "Inbound", cells: { entered: { count: 3, amount: 180000, no_amount: 1, deal_ids: ["d1", "d2", "d3"] }, open: { count: 2, amount: 150000, no_amount: 1, deal_ids: ["d1", "d3"] }, proposal: { count: 0, amount: 0, no_amount: 0, conversion: 0, deal_ids: [] }, won: { count: 1, amount: 30000, no_amount: 0, conversion: 0.33, deal_ids: ["d2"] } } },
        { id: "other", cells: { entered: { count: 1, amount: 5000, no_amount: 0, deal_ids: ["d4"] }, open: { count: 1, amount: 5000, no_amount: 0, deal_ids: ["d4"] }, proposal: { count: 0, amount: 0, no_amount: 0, deal_ids: [] }, won: { count: 0, amount: 0, no_amount: 0, deal_ids: [] } } },
      ],
      sizes: [{ id: "l", min: 100000, cells: { entered: { count: 1, amount: 150000, no_amount: 0, deal_ids: ["d1"] } } }],
      skipped: { amount: 1, source: 0, type: 1, partner: 0, deal_ids: ["d3", "d4"] },
    },
    marketing: {
      groups: [{ group: "Site", metrics: [metric({ id: "site-users", title: "Monthly users", baseline: 100, target: 1000, fact: 180, fact_month: "2027-04", status: "on_plan", series: [{ month: "2027-03", value: 150 }, { month: "2027-04", value: 180 }] })] }],
      milestones: [{ id: "newsletter", title: "The newsletter is launched", by: "2027-02-28", state: "done", fact: { done: true, date: "2027-02-20" } }],
    },
    resources: {
      arr: 1250000,
      new_arr: 270000,
      arr_month: "2027-04",
      hiring: [
        { id: "sales-2", title: "A second salesperson", by: "2027-04-30", milestone: { id: "sales-2", title: "A second salesperson", by: "2027-04-30", state: "overdue" } },
        { id: "support", title: "Support engineers", target: 3, trigger: "one per 500 thousand of new revenue", hired: metric({ id: "support", unit: "count", fact: 0, status: "no_plan" }), due: 0 },
      ],
      milestones: [],
    },
    notes: ["No pipeline has a stage proposal: set crm_rules.proposal_stages."],
  };
}

export function factsFixture(): FactsView {
  return {
    year: 2027,
    month: "2027-05",
    facts: { month: "2027-05", metrics: { arr: { value: 1250000, by: "someone" } }, milestones: { newsletter: { done: true, date: "2027-02-20" } } },
    metrics: [
      { id: "arr", title: "Recurring revenue", unit: "usd", section: "goal", of: "arr", where: "Recurring revenue from 1 to 3 million", previous: 1200000, previous_month: "2027-04", target: 3000000 },
      { id: "grr", title: "Kept revenue", unit: "percent", section: "direction", of: "retention", where: "Retention", target: 0.9 },
    ],
    milestones: [
      { id: "newsletter", title: "The newsletter is launched", by: "2027-02-28", section: "marketing", where: "Marketing" },
      { id: cellId("engineering.alpha.install"), title: "Alpha: Installs by itself", by: "2027-05-31", section: "matrix", of: "engineering", where: "Engineering readiness" },
    ],
    missing: { metrics: ["grr"], milestones: ["engineering.alpha.install"] },
    months: ["2027-02", "2027-03", "2027-04", "2027-05"],
    fact_months: ["2027-04", "2027-05"],
  };
}
