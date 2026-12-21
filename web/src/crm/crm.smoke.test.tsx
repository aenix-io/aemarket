// Smoke tests of the CRM's Tasks and Dashboards screens and the charts they
// added, drawn on the server from small made-up data.

import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { FunnelBars, KpiTile, LineChart, Sparkline } from "../charts";
import { SalesProvider } from "../context";
import { salesCtx, salesState } from "../fixture";
import { AppProviders } from "../ui";
import type { Dashboard, DashBooking, DashHygieneList, DashWinGroup, TaskList } from "./api";
import { DashboardView, type DashboardViewProps } from "./Dashboards";
import { TasksInbox, type TasksInboxProps } from "./Tasks";

const TODAY = "2026-12-02";
const noop = () => undefined;
const later = async () => undefined;

function wrap(node: React.ReactElement): string {
  const ctx = salesCtx(salesState(), { view: "crm", crm: "tasks", query: {} });
  return renderToStaticMarkup(
    <AppProviders>
      <SalesProvider value={ctx}>{node}</SalesProvider>
    </AppProviders>,
  );
}

const LIST: TaskList = {
  today: TODAY,
  total: 3,
  owners: ["alice", "bob"],
  tasks: [
    { id: "t1", kind: "call", subject: "Call about the pilot", due: "2026-11-30", show_on: "2026-11-30", overdue: true, owner: "alice", deal_id: "d1", deal_title: "Northwind pilot", people: [{ id: "p1", name: "Jane Roe" }] },
    { id: "t2", kind: "task", subject: "Send the security answers", due: TODAY, due_time: "15:00", show_on: TODAY, overdue: false, owner: "alice", company_id: "c1", company_name: "Contoso", people: [] },
  ],
  next_steps: [{ deal_id: "d2", deal_title: "Fabrikam renewal", subject: "Book the review", due: "2026-12-04", overdue: false, owner: "alice", stage_name: "Proposal" }],
};

function inbox(over: Partial<TasksInboxProps> = {}): string {
  const p: TasksInboxProps = {
    list: LIST,
    done: { ...LIST, tasks: [], next_steps: [], total: 0 },
    error: null,
    retry: noop,
    me: "alice",
    today: TODAY,
    owner: "me",
    view: "open",
    kinds: [],
    groupBy: "due",
    search: "",
    selected: "t:t1",
    leaving: new Set(),
    canWrite: true,
    setQuery: noop,
    onDone: noop,
    onReopen: noop,
    onSnooze: noop,
    onReschedule: noop,
    onUpdate: later,
    onUpdateStep: later,
    onCreate: later,
    onDelete: noop,
    onReassign: noop,
    onOpenRecord: noop,
    ...over,
  };
  return wrap(<TasksInbox {...p} />);
}

describe("the tasks inbox", () => {
  it("groups the tasks and next steps by due date with counts", () => {
    const html = inbox();
    expect(html).toContain("Overdue");
    expect(html).toContain("Today");
    expect(html).toContain("Call about the pilot");
    expect(html).toContain("Send the security answers");
    // Deal next steps sit among the tasks, but This week starts closed.
    expect(html).toContain("This week");
  });

  it("shows the selected task in the right pane with its actions", () => {
    const html = inbox();
    expect(html).toContain("Northwind pilot");
    expect(html).toContain("Snooze");
    expect(html).toContain("Jane Roe");
  });

  it("offers the Mine and Everyone switch and the type filter", () => {
    const html = inbox();
    expect(html).toContain("Mine");
    expect(html).toContain("Everyone");
    expect(html).toContain("All types");
  });

  it("says what to do when the list could not be loaded", () => {
    const html = inbox({ list: null, error: "The server did not answer." });
    expect(html).toContain("The server did not answer.");
    expect(html).toContain("Retry");
  });

  it("finds nothing for a search with no match and says so", () => {
    const html = inbox({ search: "zebra", selected: "" });
    expect(html).not.toContain("Call about the pilot");
  });
});

const NONE: DashHygieneList = { count: 0, amount: 0, deal_ids: [], deals: [] };
const WG = (over: Partial<DashWinGroup> = {}): DashWinGroup => ({ key: "period", won: 0, lost: 0, rate: null, won_amount: 0, median_days_to_win: null, deal_ids: [], ...over });
const BK = (over: Partial<DashBooking> = {}): DashBooking => ({ month: "2026-11", count: 0, won: 0, new_business: 0, expansion_renewal: 0, other: 0, new_arr: 0, deal_ids: [], ...over });

const DASH: Dashboard = {
  generated_at: "2026-12-02T10:00:00Z",
  currency: "EUR",
  from: "2026-10-01",
  to: TODAY,
  time_zone: "Europe/Prague",
  week_start: "monday",
  unconverted_currencies: ["GBP"],
  fx_missing: [{ currency: "GBP", deals: 2, deal_ids: ["d1", "d2"] }],
  rates: [
    { currency: "USD", rate: 0.926, set_on: "2026-04-09", table_deals: 3, fixed_deals: 2 },
    { currency: "GBP", rate: 0, table_deals: 0, fixed_deals: 0 },
  ],
  pipelines: [
    {
      id: "pl1",
      name: "Enterprise",
      count: 3,
      amount: 90000,
      weighted: 30000,
      deal_ids: ["d1", "d2", "d3"],
      stages: [
        { id: "s1", name: "Qualified", probability: 20, count: 2, amount: 40000, weighted: 8000, deal_ids: ["d1", "d2"] },
        { id: "s2", name: "Proposal", probability: 50, count: 1, amount: 50000, weighted: 25000, deal_ids: ["d3"] },
      ],
    },
  ],
  forecast: [
    { bucket: "2026-12", count: 1, amount: 50000, weighted: 25000, pipeline: 0, best_case: 50000, commit: 0, omitted: 0, deal_ids: ["d3"], omitted_ids: [] },
    { bucket: "undated", count: 2, amount: 40000, weighted: 8000, pipeline: 40000, best_case: 0, commit: 0, omitted: 1000, deal_ids: ["d1", "d2"], omitted_ids: ["d4"] },
  ],
  bookings: { months: [BK({ month: "2026-10" }), BK({ month: "2026-11", count: 1, won: 12000, new_business: 12000, new_arr: 12000, deal_ids: ["d9"] })], total: BK({ month: "", count: 1, won: 12000, new_business: 12000, new_arr: 12000, deal_ids: ["d9"] }) },
  win_rate: {
    period: WG({ won: 1, lost: 3, rate: 0.25, won_amount: 12000, median_days_to_win: 40, deal_ids: ["d9", "d7", "d8", "d6"] }),
    months: [WG({ key: "2026-10", lost: 1, rate: 0, deal_ids: ["d7"] }), WG({ key: "2026-11", won: 1, lost: 2, rate: 1 / 3, median_days_to_win: 40, deal_ids: ["d9", "d8", "d6"] })],
    by_source: [WG({ key: "inbound", won: 1, lost: 1, rate: 0.5, deal_ids: ["d9", "d8"] })],
    by_segment: [WG({ key: "dream100", won: 1, lost: 3, rate: 0.25, deal_ids: ["d9"] })],
  },
  conversion: [{ pipeline_id: "pl1", name: "Enterprise", stages: [{ stage_id: "s1", name: "Qualified", entered: 4, advanced: 1, rate: 0.25, median_days: 12, deal_ids: ["d1"] }], excluded: 3, excluded_ids: ["d4", "d5", "d6"] }],
  lost_reasons: [
    { reason: "No budget", count: 2, amount: 30000, deal_ids: ["d7", "d8"] },
    { reason: "Timing", count: 1, amount: 5000, deal_ids: ["d6"] },
  ],
  sources: {
    by_source: [{ key: "inbound", leads: 3, deals: 2, pipeline: 40000, won: 12000, deal_ids: ["d1", "d2"] }],
    by_campaign: [],
    by_form: [],
    by_detail: [
      { key: "Workshop registration", leads: 1, deals: 2, pipeline: 40000, won: 0, deal_ids: ["d1", "d2"] },
      { key: "none", leads: 2, deals: 0, pipeline: 0, won: 0, deal_ids: ["d4"] },
    ],
  },
  hygiene: { no_next_step: { count: 1, amount: 50000, deal_ids: ["d3"], deals: [{ id: "d3", title: "Fabrikam renewal", amount: 50000 }] }, past_expected_close: NONE, rotting: NONE, no_amount: NONE },
  activity: { weeks: [{ week: "2026-W48", week_start: "2026-11-23", owner: "alice", tasks: 4, calls: 2, meetings: 1, other: 0, activity_ids: ["a1"], deal_ids: ["d1"] }], overdue: [] },
  forms: [{ form_id: "f1", title: "Contact us", submissions: 3, with_deal: 1, spam: 1, deal_ids: ["d1"], weeks: [{ week: "2026-W47", week_start: "2026-11-16", submissions: 1, with_deal: 0, deal_ids: [] }, { week: "2026-W48", week_start: "2026-11-23", submissions: 2, with_deal: 1, deal_ids: ["d1"] }] }],
  outreach: [{ segment: "dream100", companies: 40, companies_with_deal: 4, open_deals: 3, pipeline: 90000, won_deals: 1, won: 12000, company_ids: [], deal_ids: ["d1"] }],
  movement: {
    created: { count: 4, amount: 0, deal_ids: ["d1", "d2", "d3", "d4"] },
    advanced: { count: 2, amount: 50000, deal_ids: ["d1", "d3"] },
    slipped: { count: 1, amount: 0, deal_ids: ["d2"] },
    won: { count: 1, amount: 12000, deal_ids: ["d9"] },
    lost: { count: 3, amount: 35000, deal_ids: ["d6", "d7", "d8"] },
    weeks: [
      { week: "2026-W47", week_start: "2026-11-16", created: 1, advanced: 1, slipped: 0, won: 0, lost: 1, deal_ids: ["d1", "d7"] },
      { week: "2026-W48", week_start: "2026-11-23", created: 3, advanced: 1, slipped: 1, won: 1, lost: 2, deal_ids: ["d2", "d3", "d9"] },
    ],
  },
  contact: {
    buckets: [
      { key: "week", count: 1, amount: 50000, deal_ids: ["d3"] },
      { key: "month", count: 0, amount: 0, deal_ids: [] },
      { key: "quarter", count: 1, amount: 20000, deal_ids: ["d1"] },
      { key: "older", count: 0, amount: 0, deal_ids: [] },
      { key: "never", count: 1, amount: 20000, deal_ids: ["d2"] },
    ],
    cold: [
      { id: "d1", title: "Contoso pilot", stage: "Qualified", stage_rank: 0, amount: 20000, last: "2026-10-01", last_kind: "call", days: 62 },
      { id: "d2", title: "Northwind", stage: "Qualified", stage_rank: 0, amount: 20000, days: null },
    ],
    plan: [{ id: "d3", title: "Fabrikam renewal", stage: "Proposal", stage_rank: 1, amount: 50000, last: "2026-12-01", last_kind: "email", days: 1, no_next_step: true }],
  },
  aging: [
    {
      pipeline_id: "pl1",
      name: "Enterprise",
      count: 3,
      stuck: 1,
      stages: [
        {
          stage_id: "s1",
          name: "Qualified",
          count: 2,
          amount: 40000,
          median_days: 50,
          buckets: [
            { key: "0-14", count: 0, deal_ids: [] },
            { key: "15-30", count: 1, deal_ids: ["d2"] },
            { key: "31-90", count: 0, deal_ids: [] },
            { key: "90+", count: 1, deal_ids: ["d1"] },
          ],
          stuck: 1,
          stuck_ids: ["d1"],
          limit: 90,
        },
      ],
    },
  ],
  work: [
    { week: "2026-W47", week_start: "2026-11-16", calls: 2, meetings: 1, tasks: 4, emails_sent: 6, emails_in: 3, notes: 2, touches: 5, replies: 1, deal_ids: ["d1"], activity_count: 7 },
    { week: "2026-W48", week_start: "2026-11-23", calls: 1, meetings: 0, tasks: 3, emails_sent: 2, emails_in: 4, notes: 1, touches: 0, replies: 0, deal_ids: ["d3"], activity_count: 4 },
  ],
  funnel: [
    {
      segment: "dream100",
      steps: [
        { key: "listed", count: 40, company_ids: ["c1", "c2"], deal_ids: [] },
        { key: "researched", count: 30, company_ids: ["c1"], deal_ids: [] },
        { key: "engaged", count: 8, company_ids: ["c1"], deal_ids: [] },
        { key: "connected", count: 5, company_ids: ["c1"], deal_ids: [] },
        { key: "conversation", count: 3, company_ids: ["c1"], deal_ids: [] },
        { key: "commercial", count: 2, company_ids: ["c1"], deal_ids: [] },
        { key: "deal", count: 2, company_ids: ["c1"], deal_ids: ["d1"] },
        { key: "won", count: 0, company_ids: [], deal_ids: [] },
      ],
      queued: 12,
      touches: 30,
      replies: 2,
    },
  ],
  gaps: [
    { key: "amount", count: 1, total: 3, amount: 0, deal_ids: ["d2"] },
    { key: "expected_close", count: 2, total: 3, amount: 40000, deal_ids: ["d1", "d2"] },
    { key: "probability", count: 0, total: 3, amount: 0, deal_ids: [] },
    { key: "company", count: 0, total: 3, amount: 0, deal_ids: [] },
    { key: "region", count: 3, total: 3, amount: 90000, deal_ids: ["d1", "d2", "d3"] },
    { key: "source", count: 1, total: 3, amount: 20000, deal_ids: ["d2"] },
  ],
  accounts: [{ company_id: "c1", name: "Fabrikam", segment: "dream100", open: 2, amount: 70000, stage: "Proposal", stage_rank: 1, last: "2026-12-01", days: 1, recent: 9, deal_ids: ["d1", "d3"] }],
  breakdown: {
    by_source: [{ key: "inbound", count: 2, amount: 70000, deal_ids: ["d1", "d3"] }, { key: "none", count: 1, amount: 20000, deal_ids: ["d2"] }],
    by_region: [{ key: "europe", count: 2, amount: 70000, deal_ids: ["d1", "d3"] }, { key: "unknown", count: 1, amount: 20000, deal_ids: ["d2"] }],
    by_segment: [{ key: "dream100", count: 3, amount: 90000, deal_ids: ["d1", "d2", "d3"] }],
  },
  inbound: [
    { week: "2026-W47", week_start: "2026-11-16", total: 1, leads: 0, by_source: { inbound: 1 }, deal_ids: ["d1"] },
    { week: "2026-W48", week_start: "2026-11-23", total: 3, leads: 1, by_source: { inbound: 2, event: 1 }, deal_ids: ["d2", "d3", "d4"] },
  ],
};

function dash(over: Partial<DashboardViewProps> = {}): string {
  const p: DashboardViewProps = {
    dash: DASH,
    prev: { ...DASH, bookings: { ...DASH.bookings, total: BK({ won: 6000, new_arr: 6000 }) } },
    base: DASH,
    error: null,
    loading: false,
    retry: noop,
    today: TODAY,
    me: "alice",
    board: "overview",
    preset: "this_quarter",
    cmp: "previous",
    range: { from: "2026-10-01", to: TODAY },
    prevRange: { from: "2026-07-01", to: "2026-09-02" },
    filters: { pipeline: [], owner: [], segment: [], source: [] },
    onBoard: noop,
    onPeriod: noop,
    onCompare: noop,
    onFilter: noop,
    drill: null,
    onDrill: noop,
    openDeal: noop,
    ...over,
  };
  return wrap(<DashboardView {...p} />);
}

describe("the dashboards", () => {
  it("draws the overview with its period, comparison and filters", () => {
    const html = dash();
    expect(html).toContain("1 Oct – 2 Dec 2026");
    expect(html).toMatch(/compared with 1 Jul – 2 Sept? 2026/);
    expect(html).toContain("Pipeline:");
    expect(html).toContain("Segment:");
    expect(html).toContain("Pipeline movement per week");
    expect(html).toContain("Open deals by last activity");
    expect(html).toContain("Deals without a next step");
    expect(html).toContain("Top accounts");
    expect(html).toContain("Sales work per week");
    expect(html).toContain("What the forecast is missing");
  });

  it("shows the change of a number on the comparison", () => {
    const html = dash({ board: "results" });
    expect(html).toContain("▲ 100%");
    expect(html).toContain("compared with the previous period");
  });

  it("draws every board", () => {
    const want: Record<DashboardViewProps["board"], string> = {
      overview: "Key numbers",
      pipeline: "Days in the stage",
      activity: "Tasks done per week",
      outreach: "Dream 100: from the list to deals",
      inbound: "New deals and leads per week",
      results: "Bookings per month by deal type",
      quality: "Without a next step",
    };
    for (const [board, text] of Object.entries(want)) {
      expect(dash({ board: board as DashboardViewProps["board"] })).toContain(text);
    }
  });

  it("names the deals going cold with how long ago anything happened", () => {
    const html = dash();
    expect(html).toContain("Contoso pilot");
    expect(html).toContain("call 62 days ago");
    expect(html).toContain("nothing recorded");
  });

  it("offers to plan a next step right from the list", () => {
    expect(dash()).toContain("the next step for Fabrikam renewal");
  });

  it("explains what each missing field blocks and how to fill it", () => {
    const html = dash({ board: "quality" });
    expect(html).toContain("2 of 3 missing");
    expect(html).toContain("Needed for the forecast by month.");
    expect(html).toContain("set on every deal");
  });

  it("says where most outreach companies stop", () => {
    expect(dash({ board: "outreach" })).toContain("Most companies stop before “A person warmed up”: 22 companies of 30 have not got there yet.");
  });

  it("lists what brought the new deals and leads", () => {
    const html = dash({ board: "inbound" });
    expect(html).toContain("Workshop registration");
    expect(html).toContain("name no origin");
  });

  it("makes the marks pickable so each number opens its deals", () => {
    expect(dash()).toContain("sales-hit-pick");
  });

  it("names the currencies without a rate with a way to Settings, and the rates used with their days", () => {
    const html = dash();
    expect(html).toContain("2 deals in GBP have no rate, so their amounts count at par with EUR.");
    expect(html).toContain("Set the rate in Settings");
    expect(html).toContain("Open deals are converted to EUR at the rates of the settings: USD at 0.926, set on 9 April 2026.");
    expect(html).toContain("2 closed deals are converted at the rate fixed when each closed.");
  });

  it("says how many imported deals the conversion leaves out and why", () => {
    expect(dash({ board: "results" })).toContain("3 deals imported from Pipedrive are left out, because Pipedrive kept only two dates of their stage history.");
  });

  it("offers a CSV export of every block", () => {
    for (const board of ["overview", "pipeline", "activity", "outreach", "inbound", "results", "quality"] as const) {
      const html = dash({ board });
      const blocks = (html.match(/class="crm-widget crm-w-/g) ?? []).length + (html.match(/class="crm-kpis"/g) ?? []).length;
      expect((html.match(/>Download CSV</g) ?? []).length, board).toBe(blocks);
    }
  });

  it("opens the deals left out of the forecast apart from those it counts", () => {
    expect(dash({ board: "pipeline" })).toContain("left out of the forecast by their owners</button>");
  });

  it("says what to do when the dashboard could not be loaded", () => {
    const html = dash({ dash: null, error: "The server did not answer." });
    expect(html).toContain("The dashboard could not be loaded. The server did not answer.");
  });

  it("lists the deals behind a number in a side panel with the context of the dashboard", () => {
    const html = dash({ drill: { title: "Lost: No budget", what: "deals lost this quarter", ids: ["d7", "d8"], filter: { key: "source", value: "inbound", label: "Inbound" } } });
    expect(html).toContain("Lost: No budget");
    expect(html).toContain("deals lost this quarter");
  });
});

describe("the new charts", () => {
  it("draws a line with a gap and a dashed comparison line", () => {
    const html = renderToStaticMarkup(
      <LineChart
        title="Win rate"
        categories={["Oct", "Nov", "Dec"]}
        series={[
          { key: "a", label: "Win rate", slot: 1, values: [0.2, null, 0.4] },
          { key: "b", label: "Before", slot: 1, ghost: true, values: [0.1, 0.2, 0.3] },
        ]}
        format={(v) => `${Math.round(v * 100)}%`}
        max={1}
      />,
    );
    expect(html).toContain("sales-line-ghost");
    // November has no win rate: the line breaks there and the hover says so.
    expect(html).toContain('d="M128,129.2M464,100.4"');
    expect(html).toContain("Nov: Win rate no data, Before 20%");
    expect(html).toContain('aria-pressed="false">Table</button>');
  });

  it("draws funnel bars with the inner value inside the outer one", () => {
    const html = renderToStaticMarkup(<FunnelBars title="Stages" rows={[{ key: "a", label: "Qualified", value: 10, inner: 4, note: "40%" }]} format={String} valueLabel="Entered" innerLabel="Moved on" />);
    expect(html).toContain("sales-outer");
    expect(html).toContain("Qualified");
  });

  it("draws a key number as a button when it opens something, with its change in words", () => {
    const html = renderToStaticMarkup(<KpiTile label="Won" value="€12K" delta={{ text: "▲ 100%", tone: "good" }} compareLabel="compared with the previous period" onOpen={noop} />);
    expect(html).toContain("<button");
    expect(html).toContain("▲ 100%");
    expect(renderToStaticMarkup(<Sparkline values={[1, 3, 2]} />)).toContain("<svg");
  });
});
