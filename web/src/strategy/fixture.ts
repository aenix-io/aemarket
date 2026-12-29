// A generic dashboard and month for the Strategy section's tests.

import type { FactsView, LeadGroup, LeadMap, MetricView, StrategyDashboard } from "./api";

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
    goal_groups: [
      { id: "money", title: "Money" },
      { id: "engineering", title: "Engineering", note: "A goal of its own for the products." },
    ],
    funnel_goal: "arr",
    lead_map: true,
    goals: [
      {
        id: "arr",
        group: "money",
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
        group: "engineering",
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
        goal: "engineering",
        title: "Product",
        note: "The plan of the product is made with the community.",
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
      goal: "arr",
      groups: [{ group: "Site", metrics: [metric({ id: "site-users", title: "Monthly users", baseline: 100, target: 1000, fact: 180, fact_month: "2027-04", status: "on_plan", series: [{ month: "2027-03", value: 150 }, { month: "2027-04", value: 180 }] })] }],
      milestones: [{ id: "newsletter", title: "The newsletter is launched", by: "2027-02-28", state: "done", fact: { done: true, date: "2027-02-20" } }],
    },
    resources: {
      group: "money",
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

const cell = (count: number, ids: string[] = []) => ({ count, deal_ids: ids });

const group = (id: string, title: string, reach: number[], over: Partial<LeadGroup> = {}): LeadGroup => ({
  id,
  title,
  reach: reach.map((n, i) => cell(n, ["d1", "d2", "d3"].slice(0, Math.min(3, n)).map((x) => `${x}-${id}-${i}`))),
  entry: reach.map((n) => (reach[0] ? n / reach[0] : null)),
  step: reach.map((n, i) => (i === 0 || !reach[i - 1] ? null : n / reach[i - 1])),
  won: cell(0),
  open: cell(reach[0] - 1, ["d1"]),
  lost: cell(1, ["d2"]),
  open_amount: 20000,
  deals: reach[0],
  time_to: [{ level: 2, from: "created", median_days: 5, deals: 1 }],
  ...over,
});

export function leadMapFixture(): LeadMap {
  return {
    history_note: "The stage history starts in April, so the levels reached are a lower bound.",
    query: { unit: "deals" },
    currency: "USD",
    levels: [
      { level: 0, title: "Lead" },
      { level: 1, title: "Contact" },
      { level: 2, title: "Discovery" },
    ],
    channels: [
      { id: "events", title: "Events" },
      { id: "partners", title: "Partners" },
      { id: "unknown", title: "Source not marked", fallback: true },
    ],
    cohorts: [
      { id: "expo-eu", title: "Expo Europe", kind: "conference", region: "Europe", starts: "2026-03-23", ends: "2026-03-26" },
      { id: "ws", title: "Workshops", kind: "workshop", region: "Europe", starts: "2026-08-01", ends: "2026-08-31", url: "https://example.com/ws" },
    ],
    regions: ["Europe"],
    pipelines: [{ id: "main", name: "Main" }],
    all_deals: 6,
    deals: 6,
    companies: 4,
    no_company: 1,
    first: "2026-03-30",
    last: "2026-12-01",
    by_channel: [group("events", "Events", [3, 3, 2]), group("partners", "Partners", [1, 1, 1]), group("unknown", "Source not marked", [2, 1, 0])],
    by_cohort: [
      group("expo-eu", "Expo Europe", [2, 2, 1], { reasons: { person_tag: 1, note: 1 }, time_to: [{ level: 2, from: "event_end", median_days: 12, deals: 1 }] }),
      group("ws", "Workshops", [1, 0, 0], { reasons: { form: 1 } }),
      group("none", "", [3, 2, 1]),
    ],
    by_month: [group("2026-03", "2026-03", [1, 1, 0]), group("2026-11", "2026-11", [2, 1, 1])],
    by_region: [group("Europe", "Europe", [3, 2, 1]), group("none", "none", [3, 2, 1])],
    by_kind: [group("conference", "conference", [2, 2, 1]), group("workshop", "workshop", [1, 0, 0]), group("none", "none", [3, 2, 1])],
    flow: [
      { from_kind: "channel", from: "events", to_kind: "cohort", to: "expo-eu", count: 2, deal_ids: ["a1", "g1"] },
      { from_kind: "channel", from: "events", to_kind: "cohort", to: "ws", count: 1, deal_ids: ["g1"] },
      { from_kind: "channel", from: "partners", to_kind: "cohort", to: "none", count: 1, deal_ids: ["a2"] },
      { from_kind: "channel", from: "unknown", to_kind: "cohort", to: "none", count: 2, deal_ids: ["l1", "l2"] },
      { from_kind: "cohort", from: "expo-eu", to_kind: "level", to: "2", count: 1, deal_ids: ["g1"] },
      { from_kind: "cohort", from: "expo-eu", to_kind: "level", to: "1", count: 1, deal_ids: ["a1"] },
      { from_kind: "cohort", from: "ws", to_kind: "level", to: "2", count: 1, deal_ids: ["g1"] },
      { from_kind: "cohort", from: "none", to_kind: "level", to: "2", count: 1, deal_ids: ["a2"] },
      { from_kind: "cohort", from: "none", to_kind: "level", to: "0", count: 2, deal_ids: ["l1", "l2"] },
    ],
    at_level: [cell(2, ["l1", "l2"]), cell(1, ["a1"]), cell(2, ["g1", "a2"])],
    weeks: [
      { week: "2026-03-30", channels: { events: cell(1, ["a1"]) } },
      { week: "2026-08-17", channels: { events: cell(1, ["g1"]), partners: cell(1, ["a2"]) } },
      { week: "2026-11-30", channels: { unknown: cell(2, ["l1", "l2"]) } },
    ],
    overlaps: {
      cohorts: ["expo-eu", "ws"],
      cells: [
        [{ count: 2, company_ids: ["acme", "gamma"] }, { count: 1, company_ids: ["gamma"] }],
        [{ count: 1, company_ids: ["gamma"] }, { count: 1, company_ids: ["gamma"] }],
      ],
    },
    unattributed: { channel: "unknown", count: 2, deal_ids: ["l1", "l2"], share: 0.33 },
    touches: { companies: { count: 3, company_ids: ["beta", "zeta", "acme"] }, with_deal: { count: 1, company_ids: ["beta"] }, reach: [{ count: 1, company_ids: ["beta"] }, { count: 1, company_ids: ["beta"] }, { count: 0 }] },
    rows: [
      { id: "l1", title: "Someone wrote", channel: "unknown", cohorts: [], level: 0, status: "lead", amount: 0, has_amount: false, created: "2026-12-01", source: "other" },
      { id: "l2", title: "Another lead", company_id: "delta", company: "Delta", channel: "unknown", cohorts: [], level: 0, status: "open", amount: 0, has_amount: false, created: "2026-11-30", pipeline: "Main", stage: "New" },
      { id: "a1", title: "Acme platform", company_id: "acme", company: "Acme", channel: "events", cohorts: [{ cohort: "expo-eu", reasons: [{ kind: "person_tag", value: "Expo EU" }] }], level: 1, status: "lost", amount: 0, has_amount: false, created: "2026-03-30" },
    ],
    notes: [],
  };
}
