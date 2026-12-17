import { describe, expect, it } from "vitest";

import { sortRows } from "../ui/table";
import type { Column } from "../ui/table";
import type { TimelineEntry } from "./api";
import { bellCount } from "./Bell";
import { activities, crmData, deals, partners, sales, TODAY } from "./crmfixture";
import {
  boardDeals,
  boardOrder,
  boardStages,
  cellChange,
  dealCard,
  dealColumns,
  dealRows,
  DEFAULT_KEY_FACTS,
  humanize,
  itemsTotal,
  itemTotal,
  keyFactsOf,
  mergeViews,
  nextStepOf,
  nextTasks,
  ownersOf,
  pipelineTotals,
  recordOfView,
  recurringPreview,
  rotState,
  shippedViews,
  stageOf,
  stageOptions,
  stagePath,
  viewChanges,
  viewFromRecord,
  type Names,
} from "./deals";
import { firstLine, formatSize, refOf, tabCounts, timelineItems } from "./timeline";

const names: Names = {
  company: (id) => ({ c1: { name: "Acme Cloud", segment: "dream100" }, c2: { name: "Beta Systems", segment: "integrator" } })[id],
  person: (id) => ({ p1: { name: "Anna Berg", email: "anna@acme.test" } })[id],
};

const pipelines = [sales, partners];
const input = { pipelines, fields: crmData().config.fields, lists: crmData().config.lists, owners: ["tym83"], reportCurrency: "EUR" };

describe("the board", () => {
  it("draws the working stages as columns; won and lost are the drop zones", () => {
    expect(boardStages(sales).map((s) => s.id)).toEqual(["s1", "s2"]);
    expect(boardStages(sales)[0]).toMatchObject({ label: "Qualified", probability: 20, rottingDays: 10 });
    expect(boardStages(partners).map((s) => s.id)).toEqual(["t1", "t2"]);
  });

  it("shows the open deals of the pipeline among those the view lets through", () => {
    expect(boardDeals(deals, "p1", null).map((d) => d.id)).toEqual(["d1", "d2"]);
    expect(boardDeals(deals, "p1", new Set(["d2"])).map((d) => d.id)).toEqual(["d2"]);
  });

  it("orders the cards column by column for the side panel", () => {
    expect(boardOrder([deals[1], deals[0]], sales)).toEqual(["d1", "d2"]);
  });

  it("sums the column totals in the report currency", () => {
    expect(pipelineTotals(boardDeals(deals, "p1", null))).toEqual({ count: 2, total: 24920, weighted: 5352 });
  });

  it("makes a card with the company, the amount, the next task and the people", () => {
    const tasks = nextTasks(activities);
    const card = dealCard(deals[0], names, tasks.get("d1"));
    expect(card).toMatchObject({ id: "d1", stage: "s1", company: "Acme Cloud", amount: { amount: 24000, currency: "EUR" }, amountReport: 24000, weighted: 4800, people: ["Anna Berg"], daysInStage: 3 });
    expect(card.nextTask).toEqual({ text: "Book the demo", due: "2026-12-04" });
  });

  it("takes the earliest open task as the next step, else the deal's own", () => {
    const tasks = nextTasks(activities);
    expect(tasks.get("d1")?.id).toBe("a1");
    expect(tasks.has("d2")).toBe(false);
    expect(nextStepOf(deals[1], undefined)).toEqual({ text: "Send the order form", due: "2026-12-05" });
    expect(nextStepOf(deals[0], undefined)).toBeUndefined();
  });

  it("says when a deal is late or forgotten in its stage", () => {
    const st = sales.stages[0];
    expect(rotState({ ...deals[0], days_in_stage: 5 }, st)).toBe("none");
    expect(rotState({ ...deals[0], days_in_stage: 11 }, st)).toBe("late");
    expect(rotState({ ...deals[0], days_in_stage: 21 }, st)).toBe("forgotten");
    expect(rotState({ ...deals[0], days_in_stage: 50 }, sales.stages[1])).toBe("none");
    expect(rotState({ ...deals[0], status: "won", days_in_stage: 50 }, st)).toBe("none");
  });
});

describe("the table", () => {
  it("has the builtin columns, the derived ones read-only, then every custom field", () => {
    const cols = dealColumns(input);
    const keys = cols.map((c) => c.key);
    expect(keys.slice(0, 4)).toEqual(["title", "company_id", "pipeline_id", "stage_id"]);
    expect(keys).toContain("region");
    expect(keys).toContain("rotting");
    expect(keys).toContain("has_next_step");
    expect(cols.find((c) => c.key === "weighted")).toMatchObject({ readOnly: true, label: "Weighted, EUR" });
    expect(cols.find((c) => c.key === "status")?.readOnly).toBe(true);
    expect(cols.find((c) => c.key === "amount")?.readOnly).toBeFalsy();
  });

  it("labels each stage with its pipeline", () => {
    expect(stageOptions(pipelines).map((o) => o.label)).toContain("Partners · Reviewing");
    expect(stageOptions([sales]).map((o) => o.label)).toContain("Qualified");
  });

  it("reads a row's values, custom fields and derived flags included", () => {
    const rows = dealRows(deals, names, nextTasks(activities), crmData().config.fields);
    const d1 = rows.find((r) => r.id === "d1")!.values;
    expect(d1.has_next_step).toBe(true);
    expect(d1.segment).toBe("dream100");
    expect(d1.people).toBe("Anna Berg");
    const d2 = rows.find((r) => r.id === "d2")!.values;
    expect(d2.region).toBe("EMEA");
    expect(d2.mrr).toEqual({ amount: 920, currency: "EUR" });
    const d3 = rows.find((r) => r.id === "d3")!.values;
    expect(d3.amount).toBeNull();
    expect(d3.has_next_step).toBe(false);
  });

  it("turns an edited cell into a deal edit, a field value or a move", () => {
    const custom = new Set(["region"]);
    expect(cellChange("amount", { amount: 5000, currency: "USD" }, pipelines, custom)).toEqual({ kind: "deal", body: { amount: 5000, currency: "USD" } });
    expect(cellChange("amount", null, pipelines, custom)).toEqual({ kind: "deal", body: { amount: 0 } });
    expect(cellChange("probability", null, pipelines, custom)).toEqual({ kind: "deal", body: { probability: -1 } });
    expect(cellChange("probability", 35.4, pipelines, custom)).toEqual({ kind: "deal", body: { probability: 35 } });
    expect(cellChange("next_step", null, pipelines, custom)).toEqual({ kind: "deal", body: { next_step: "" } });
    expect(cellChange("labels", null, pipelines, custom)).toEqual({ kind: "deal", body: { labels: [] } });
    expect(cellChange("region", "APAC", pipelines, custom)).toEqual({ kind: "values", fields: { region: "APAC" } });
    expect(cellChange("stage_id", "s4", pipelines, custom)).toEqual({ kind: "move", stageId: "s4", pipelineId: "p1", lost: true, won: false });
    expect(cellChange("stage_id", "t1", pipelines, custom)).toMatchObject({ kind: "move", pipelineId: "p2", lost: false });
    expect(cellChange("weighted", 3, pipelines, custom).kind).toBe("readonly");
    expect(cellChange("stage_id", "gone", pipelines, custom).kind).toBe("readonly");
  });

  it("sorts days as days, not as the text shown", () => {
    const col: Column = { key: "d", label: "D", type: "date" };
    const rows = [
      { id: "a", values: { d: "2026-07-31" } },
      { id: "b", values: { d: "2026-08-29" } },
    ];
    expect(sortRows(rows, [col], [{ field: "d", dir: "desc" }], { today: TODAY, currency: "EUR", records: [] }).map((r) => r.id)).toEqual(["b", "a"]);
  });

  it("lists the owners with the user first", () => {
    expect(ownersOf([{ ...deals[0], owner: "zed" }, { ...deals[1], owner: "amy" }], "tym83")).toEqual(["tym83", "amy", "zed"]);
  });

  it("humanizes list values", () => {
    expect(humanize("new_business")).toBe("New business");
    expect(humanize("")).toBe("");
  });
});

describe("the views", () => {
  const shipped = shippedViews("tym83", TODAY);
  const ids = new Set(shipped.map((v) => v.id));

  it("ship the board, the open, mine, closing, without next step, rotting, won, lost and leads", () => {
    expect(shipped.map((v) => v.name)).toEqual(["Board", "All open", "My deals", "Closing this month", "Without next step", "Rotting", "Won", "Lost", "Leads"]);
    expect(shipped[0]).toMatchObject({ layout: "board", isDefault: true });
    expect(shipped.find((v) => v.id === "deals.closing")?.filters[1]).toEqual({ field: "expected_close", op: "between", values: ["2026-12-01", "2026-12-31"] });
    expect(shipped.find((v) => v.id === "deals.mine")?.filters[1]).toEqual({ field: "owner", op: "any_of", values: ["tym83"] });
  });

  it("put the server's copies over the shipped ones and add the saved ones", () => {
    const merged = mergeViews(shipped, [
      { id: "deals.won", entity: "deal", name: "Won", shared: true, hidden: true, order: 0, state: {} },
      { id: "deals.open", entity: "deal", name: "Open deals", shared: true, order: 1, state: { filters: [] } },
      { id: "v1", entity: "deal", name: "Mine big", shared: false, layout: "table", default: true, order: 20, state: { filters: [{ field: "amount", op: "gt", values: ["1000"] }] } },
    ]);
    expect(merged.map((v) => v.id)).not.toContain("deals.won");
    expect(merged.find((v) => v.id === "deals.open")?.name).toBe("Open deals");
    expect(merged.find((v) => v.id === "deals.open")?.filters).toEqual([]);
    expect(merged[merged.length - 1].id).toBe("v1");
    expect(merged.filter((v) => v.isDefault).map((v) => v.id)).toEqual(["v1"]);
  });

  it("send the changed views, hide a removed shipped one and delete a removed saved one", () => {
    const saved = viewFromRecord({ id: "v1", entity: "deal", name: "Mine", shared: false, state: {} });
    const before = [...shipped, saved];
    const after = [...shipped.filter((v) => v.id !== "deals.won"), { ...saved, name: "Mine, renamed" }];
    const { put, remove } = viewChanges(before, after, ids, "deal");
    expect(put.find((r) => r.id === "deals.won")?.hidden).toBe(true);
    expect(put.find((r) => r.id === "v1")?.name).toBe("Mine, renamed");
    expect(remove).toEqual([]);
    const gone = viewChanges(before, shipped, ids, "deal");
    expect(gone.remove).toEqual(["v1"]);
  });

  it("keep a view's columns, filters, sorts and totals in its state", () => {
    const r = recordOfView(shipped[1], "deal", 3);
    expect(r).toMatchObject({ id: "deals.open", entity: "deal", order: 3, layout: "table" });
    expect(viewFromRecord(r).filters).toEqual(shipped[1].filters);
  });
});

describe("the record", () => {
  it("draws the path with the passed stages done and the deal's current", () => {
    const steps = stagePath(sales, deals[1]);
    expect(steps.map((s) => [s.id, s.state])).toEqual([
      ["s1", "done"],
      ["s2", "current"],
      ["s3", "todo"],
    ]);
    const lost = stagePath(sales, { ...deals[0], status: "lost", stage_id: "s4" });
    expect(lost[lost.length - 1]).toMatchObject({ id: "s4", state: "current", kind: "lost" });
    const won = stagePath(sales, deals[3]);
    expect(won.map((s) => s.state)).toEqual(["done", "done", "current"]);
  });

  it("finds a stage in any pipeline", () => {
    expect(stageOf(pipelines, "t2")?.pipeline.id).toBe("p2");
    expect(stageOf(pipelines, undefined)).toBeNull();
  });

  it("shows the stage's key facts, else the default five", () => {
    const known = new Set(["amount", "billing", "expected_close", "probability", "next_step", "owner"]);
    expect(keyFactsOf(pipelines, deals[1], known)).toEqual(["amount", "billing"]);
    expect(keyFactsOf(pipelines, deals[0], known)).toEqual(DEFAULT_KEY_FACTS);
  });

  it("totals line items with their discounts and previews the recurring revenue", () => {
    expect(itemTotal({ product: "Support", quantity: 2, unit_price: 1000, discount_pct: 10 })).toBe(1800);
    expect(itemsTotal([{ product: "A", quantity: 1, unit_price: 99.99 }, { product: "B", quantity: 3, unit_price: 0.01 }])).toBe(100.02);
    expect(recurringPreview({ amount: 1200, billing: "annual" })).toEqual({ mrr: 100, arr: 1200 });
    expect(recurringPreview({ amount: 1200, billing: "one_time" })).toEqual({ mrr: 0, arr: 0 });
    expect(recurringPreview({ amount: 0, billing: "one_time", items: [{ product: "S", quantity: 1, unit_price: 300, billing: "monthly" }, { product: "Setup", quantity: 1, unit_price: 5000 }] })).toEqual({ mrr: 300, arr: 3600 });
  });

  it("builds the timeline newest first with the stage history", () => {
    const entries: TimelineEntry[] = [
      { kind: "note", at: "2026-12-01T10:00:00Z", note: { id: "n1", body: "# Call notes\nThey want a PoC", at: "2026-12-01T10:00:00Z", by: "tym83", pinned: true } },
      { kind: "activity", at: "2026-12-04T00:00:00Z", activity: activities[0] },
      { kind: "file", at: "2026-11-20T10:00:00Z", file: { id: "f1", name: "offer.pdf", size: 2048, at: "2026-11-20T10:00:00Z" } as never },
    ];
    const items = timelineItems(entries, { ...deals[0], stage_history: [{ pipeline_id: "p1", stage_id: "s1", at: "2026-11-03T10:00:00Z", by: "tym83" }] }, names, pipelines);
    expect(items.map((i) => i.id)).toEqual(["a:a1", "n:n1", "f:f1", "s:0"]);
    expect(items[1]).toMatchObject({ kind: "note", title: "Call notes", body: "They want a PoC", pinned: true });
    expect(items[3].title).toBe("Entered Qualified");
    expect(refOf("n:n1")).toEqual({ kind: "note", id: "n1" });
    expect(refOf("c:camp:a@b")).toEqual({ kind: "campaign", id: "camp:a@b" });
    expect(tabCounts(entries)).toEqual({ mail: 0, tasks: 1, notes: 1, files: 1 });
  });

  it("cuts a long first line into a title", () => {
    expect(firstLine("short").title).toBe("short");
    expect(firstLine("x".repeat(200)).title.length).toBe(118);
    expect(formatSize(2048)).toBe("2 KB");
    expect(formatSize(5 * 1024 * 1024)).toBe("5.0 MB");
  });
});

describe("the bell", () => {
  it("counts the reminders not seen and the unseen notifications", () => {
    expect(
      bellCount({
        reminders: [
          { kind: "activity", activity_id: "a1", person_ids: [], subject: "x", overdue: true, seen: false },
          { kind: "activity", activity_id: "a2", person_ids: [], subject: "y", overdue: false, seen: true },
        ],
        notifications: [],
        unseen: 2,
      }),
    ).toBe(3);
  });
});
