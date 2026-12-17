// The Deals screens' model (crm-ux.md 4, 5, 6): deals as board cards and
// table rows, the columns and the shipped views, the saved views as the
// server keeps them, what an edited cell or field sends, the stage path,
// the key facts, line items and the derived money. Pure.

import type { BoardCard, Stage } from "../ui/board";
import { addMonths } from "../ui/dates";
import type { Column, Filter, Row, SavedView, Sort, ViewColumn } from "../ui/table";
import type { FieldDef, FieldValue, Money, Option } from "../ui/types";
import type { Activity, CrmData, CrmPipeline, CrmStage, Deal, DealInput, DealView, LineItem, Lists, SavedViewRecord } from "./api";

/** Names: how the screens resolve the records a deal points to. */
export interface Names {
  company: (id: string) => { name: string; segment?: string } | undefined;
  person: (id: string) => { name: string; title?: string; email?: string; company_id?: string } | undefined;
}

export const STATUS_LABEL: Record<string, string> = {
  lead: "Lead",
  open: "Open",
  won: "Won",
  lost: "Lost",
};
export const FORECAST_LABEL: Record<string, string> = {
  pipeline: "Pipeline",
  best_case: "Best case",
  commit: "Commit",
  omitted: "Omitted",
};
export const BILLING_LABEL: Record<string, string> = {
  one_time: "One-time",
  monthly: "Monthly",
  annual: "Annual",
};
export const ROLE_LABEL: Record<string, string> = {
  decision_maker: "Decision maker",
  champion: "Champion",
  technical: "Technical",
  finance: "Finance",
  user: "User",
};
export const DEAL_ROLES = Object.keys(ROLE_LABEL);
export const SEGMENT_OPTIONS: Option[] = [
  { value: "dream100", label: "Dream 100", color: "purple" },
  { value: "integrator", label: "Integrator", color: "blue" },
  { value: "industry", label: "Industry", color: "teal" },
  { value: "science", label: "Science", color: "green" },
  { value: "foundation", label: "Foundation", color: "yellow" },
  { value: "community", label: "Community", color: "orange" },
  { value: "other", label: "Other", color: "gray" },
];

/** humanize turns a list value such as "new_business" into "New business". */
export function humanize(v: string): string {
  const s = v.replace(/_/g, " ").trim();
  return s ? s[0].toUpperCase() + s.slice(1) : s;
}

export function listOptions(values: readonly string[], color = "gray"): Option[] {
  return values.map((v) => ({ value: v, label: humanize(v), color }));
}

export function isOpenStage(s: CrmStage): boolean {
  return !s.kind || s.kind === "open";
}

/** livePipelines: the pipelines a user works in, by order. */
export function livePipelines(ps: CrmPipeline[]): CrmPipeline[] {
  return ps.filter((p) => !p.archived).sort((a, b) => (a.order ?? 0) - (b.order ?? 0) || a.name.localeCompare(b.name));
}

/** boardStages: the working stages of a pipeline as board columns; won and
 *  lost stages are the drop zones, not columns. */
export function boardStages(p: CrmPipeline): Stage[] {
  return p.stages.filter(isOpenStage).map((s) => ({
    id: s.id,
    label: s.name,
    probability: s.probability,
    rottingDays: s.rotting_days || undefined,
  }));
}

/** stageOptions: every stage, labelled with its pipeline when there are
 *  several pipelines. */
export function stageOptions(ps: CrmPipeline[]): Option[] {
  const many = ps.length > 1;
  return ps.flatMap((p) =>
    p.stages.map((s) => ({
      value: s.id,
      label: many ? `${p.name} · ${s.name}` : s.name,
      color: s.kind === "won" ? "green" : s.kind === "lost" ? "red" : "blue",
    })),
  );
}

export function stageOf(ps: CrmPipeline[], stageId: string | undefined): { pipeline: CrmPipeline; stage: CrmStage } | null {
  for (const p of ps) {
    const s = p.stages.find((x) => x.id === stageId);
    if (s) {
      return { pipeline: p, stage: s };
    }
  }
  return null;
}

/** nextTasks: each deal's next open activity, the earliest due first (one
 *  without a day comes last). */
export function nextTasks(activities: Activity[]): Map<string, Activity> {
  const out = new Map<string, Activity>();
  for (const a of activities) {
    if (!a.deal_id || a.done) {
      continue;
    }
    const cur = out.get(a.deal_id);
    const key = (x: Activity) => `${x.due ?? "9999-99-99"} ${x.due_time ?? "99:99"}`;
    if (!cur || key(a) < key(cur)) {
      out.set(a.deal_id, a);
    }
  }
  return out;
}

/** nextStepOf: what the card says comes next: the next open task, else the
 *  deal's own next step; nothing when neither is set. */
export function nextStepOf(d: Deal, task: Activity | undefined): { text: string; due?: string } | undefined {
  if (task) {
    return { text: task.subject, due: task.due };
  }
  if (d.next_step) {
    return { text: d.next_step, due: d.next_step_at };
  }
  return undefined;
}

/** dealCard: a deal as a board card. */
export function dealCard(d: DealView, names: Names, task: Activity | undefined): BoardCard {
  const people = (d.person_ids ?? []).map((id) => names.person(id)?.name).filter((n): n is string => !!n);
  return {
    id: d.id,
    stage: d.stage_id ?? "",
    title: d.title,
    company: d.company_id ? names.company(d.company_id)?.name : undefined,
    amount: d.amount ? { amount: d.amount, currency: d.currency || d.report_currency } : undefined,
    amountReport: d.amount_report,
    weighted: d.weighted,
    close: d.expected_close,
    nextTask: nextStepOf(d, task),
    people,
    owner: d.owner,
    daysInStage: d.days_in_stage ?? 0,
  };
}

/** boardDeals: the open deals of a pipeline among the ids a view lets through. */
export function boardDeals(deals: DealView[], pipelineId: string, ids: ReadonlySet<string> | null): DealView[] {
  return deals.filter((d) => d.status === "open" && d.pipeline_id === pipelineId && (!ids || ids.has(d.id)));
}

/** boardOrder: the ids as the board reads, column by column (for the
 *  side panel's previous and next). */
export function boardOrder(deals: DealView[], p: CrmPipeline): string[] {
  const at = new Map(p.stages.map((s, i) => [s.id, i]));
  return deals
    .map((d, i) => ({ d, i }))
    .sort((a, b) => (at.get(a.d.stage_id ?? "") ?? 0) - (at.get(b.d.stage_id ?? "") ?? 0) || a.i - b.i)
    .map((x) => x.d.id);
}

/** pipelineTotals: the board header's summary in the report currency. */
export function pipelineTotals(deals: DealView[]): {
  count: number;
  total: number;
  weighted: number;
} {
  let total = 0;
  let weighted = 0;
  for (const d of deals) {
    total += d.amount_report || 0;
    weighted += d.weighted || 0;
  }
  return { count: deals.length, total, weighted };
}

// ---- table columns and rows ----

/** The builtin deal fields: label, type, and for the read-only ones where
 *  their value comes from. */
export const READONLY_HINT: Record<string, string> = {
  pipeline_id: "Move the deal on the board or by its stage to change the pipeline.",
  status: "Mark the deal won or lost, reopen it, or convert the lead to change its status.",
  amount_report: "The amount converted into the report currency by the rates in Settings.",
  weighted: "The amount in the report currency times the probability.",
  mrr: "Monthly recurring revenue from the billing of the deal or its line items.",
  arr: "Annual recurring revenue: twelve times the monthly revenue.",
  days_in_stage: "Days since the deal entered its stage.",
  age_days: "Days since the deal was created.",
  rotting: "The deal stayed in its stage longer than the stage allows.",
  has_next_step: "Set a next step or create a task on the deal.",
  segment: "The category of the deal's company.",
  people: "Change the people in the People block of the deal.",
  person_ids: "Change the people in the People block of the deal.",
  primary_person_id: "Mark the main contact with the star in the People block.",
  items: "Edit the line items in the Money block of the deal.",
  utm: "Taken from the form the deal came from.",
  won_at: "Set when the deal is won.",
  lost_at: "Set when the deal is lost.",
  lost_reason: "Chosen when the deal is marked lost.",
  lost_note: "Written when the deal is marked lost.",
  created_at: "Set when the deal was created.",
  currency: "Change the currency with the amount.",
};

export interface DealDefsInput {
  pipelines: CrmPipeline[];
  fields: FieldDef[];
  lists: Lists;
  owners: string[];
  reportCurrency: string;
}

/** dealDefs: every deal field as the kit sees it, the builtins first (with
 *  the keys a layout names), then the custom fields. */
export function dealDefs(x: DealDefsInput): FieldDef[] {
  const def = (key: string, label: string, type: FieldDef["type"], options?: Option[], help?: string): FieldDef => ({ key, entity: "deal", label, type, options, help });
  const ps = livePipelines(x.pipelines);
  const builtins: FieldDef[] = [
    def("title", "Title", "text"),
    def("company_id", "Company", "company"),
    def("person_ids", "People", "text"),
    def("primary_person_id", "Main contact", "person"),
    def(
      "pipeline_id",
      "Pipeline",
      "select",
      x.pipelines.map((p) => ({ value: p.id, label: p.name, color: "blue" })),
    ),
    def("stage_id", "Stage", "select", stageOptions(ps)),
    def("status", "Status", "select", [
      { value: "lead", label: "Lead", color: "purple" },
      { value: "open", label: "Open", color: "blue" },
      { value: "won", label: "Won", color: "green" },
      { value: "lost", label: "Lost", color: "red" },
    ]),
    def(
      "owner",
      "Owner",
      "select",
      x.owners.map((o) => ({ value: o, label: o, color: "gray" })),
    ),
    def("amount", "Amount", "money"),
    def("currency", "Currency", "text"),
    def("items", "Line items", "text"),
    def(
      "billing",
      "Billing",
      "select",
      Object.entries(BILLING_LABEL).map(([value, label]) => ({
        value,
        label,
        color: "teal",
      })),
    ),
    def("contract_months", "Contract, months", "number"),
    def("probability", "Probability", "percent", undefined, "The owner's own probability; empty takes the stage's."),
    def(
      "forecast",
      "Forecast",
      "select",
      Object.entries(FORECAST_LABEL).map(([value, label]) => ({
        value,
        label,
        color: value === "commit" ? "green" : value === "best_case" ? "teal" : "gray",
      })),
    ),
    def("expected_close", "Expected close", "date"),
    def("deal_type", "Deal type", "select", listOptions(x.lists.deal_types, "purple")),
    def("source", "Source", "select", listOptions(x.lists.sources, "orange")),
    def("source_detail", "Source detail", "text"),
    def("utm", "UTM", "text"),
    def("partner_company_id", "Partner", "company"),
    def("competitors", "Competitors", "multiselect", []),
    def("labels", "Labels", "multiselect", []),
    def("next_step", "Next step", "text"),
    def("next_step_at", "Next step on", "date"),
    def("won_at", "Won on", "date"),
    def("lost_at", "Lost on", "date"),
    def("lost_reason", "Lost reason", "select", listOptions(x.lists.lost_reasons, "red")),
    def("lost_note", "Lost note", "textarea"),
    def("created_at", "Created", "date"),
  ];
  const custom = x.fields.filter((f) => f.entity === "deal" && !f.archived);
  return [...builtins, ...custom];
}

/** dealColumns: the table's columns: the builtin fields a table shows, the
 *  derived numbers, then every custom field. */
export function dealColumns(x: DealDefsInput): Column[] {
  const defs = new Map(dealDefs(x).map((d) => [d.key, d]));
  const col = (key: string, width: number, extra: Partial<Column> = {}): Column => {
    const d = defs.get(key)!;
    return {
      key,
      label: d.label,
      type: d.type,
      options: d.options,
      width,
      help: d.help,
      ...extra,
    };
  };
  const ro = (key: string, label: string, type: Column["type"], width: number, options?: Option[]): Column => ({
    key,
    label,
    type,
    width,
    options,
    readOnly: true,
    readOnlyHint: READONLY_HINT[key],
  });
  const custom = x.fields
    .filter((f) => f.entity === "deal" && !f.archived)
    .map((f) => ({
      key: f.key,
      label: f.label,
      type: f.type,
      options: f.options,
      width: 160,
      help: f.help,
    }));
  const people: Column = { ...ro("people", "People", "text", 200) };
  return [
    col("title", 280),
    col("company_id", 200),
    {
      ...col("pipeline_id", 160),
      readOnly: true,
      readOnlyHint: READONLY_HINT.pipeline_id,
    },
    col("stage_id", 200),
    {
      ...col("status", 100),
      readOnly: true,
      readOnlyHint: READONLY_HINT.status,
    },
    col("amount", 130),
    ro("amount_report", `Amount, ${x.reportCurrency}`, "money", 130),
    ro("weighted", `Weighted, ${x.reportCurrency}`, "money", 130),
    col("probability", 110),
    col("forecast", 120),
    col("expected_close", 130),
    col("owner", 110),
    col("source", 120),
    col("deal_type", 130),
    ro("segment", "Segment", "select", 120, SEGMENT_OPTIONS),
    col("next_step", 220),
    col("next_step_at", 130),
    ro("has_next_step", "Has next step", "checkbox", 120),
    ro("rotting", "Rotting", "checkbox", 100),
    ro("days_in_stage", "Days in stage", "number", 120),
    ro("age_days", "Age, days", "number", 110),
    ro("mrr", `MRR, ${x.reportCurrency}`, "money", 120),
    ro("arr", `ARR, ${x.reportCurrency}`, "money", 120),
    col("billing", 110),
    col("contract_months", 130),
    {
      ...col("lost_reason", 160),
      readOnly: true,
      readOnlyHint: READONLY_HINT.lost_reason,
    },
    {
      ...col("won_at", 120),
      readOnly: true,
      readOnlyHint: READONLY_HINT.won_at,
    },
    {
      ...col("lost_at", 120),
      readOnly: true,
      readOnlyHint: READONLY_HINT.lost_at,
    },
    people,
    {
      ...col("created_at", 120),
      readOnly: true,
      readOnlyHint: READONLY_HINT.created_at,
    },
    ...custom,
  ];
}

const money = (amount: number | undefined, currency: string): Money | null => (amount || amount === 0 ? { amount, currency } : null);

function customValue(def: FieldDef | undefined, v: unknown, reportCurrency: string): FieldValue {
  if (v === undefined || v === null) {
    return null;
  }
  if (def?.type === "money" && typeof v === "number") {
    return { amount: v, currency: reportCurrency };
  }
  if (def?.type === "date" && typeof v === "string") {
    return v.slice(0, 10);
  }
  if (Array.isArray(v)) {
    return v.map(String);
  }
  if (typeof v === "object") {
    return JSON.stringify(v);
  }
  return v as FieldValue;
}

/** dealValues: a deal's values by field key, as the table and the card read
 *  them. */
export function dealValues(d: DealView, names: Names, task: Activity | undefined, customDefs: FieldDef[]): Record<string, FieldValue> {
  const rc = d.report_currency;
  const people = (d.person_ids ?? []).map((id) => names.person(id)?.name ?? id);
  const items = d.items ?? [];
  const values: Record<string, FieldValue> = {
    title: d.title,
    company_id: d.company_id ?? null,
    person_ids: people.join(", "),
    people: people.join(", "),
    primary_person_id: d.primary_person_id ?? null,
    pipeline_id: d.pipeline_id ?? null,
    stage_id: d.stage_id ?? null,
    status: d.status,
    owner: d.owner ?? null,
    amount: d.amount ? money(d.amount, d.currency || rc) : null,
    currency: d.currency ?? null,
    items: items.length ? `${items.length} ${items.length === 1 ? "line item" : "line items"}: ${items.map((i) => i.product).join(", ")}` : null,
    billing: d.billing ?? null,
    contract_months: d.contract_months ?? null,
    probability: d.status === "lead" ? (d.probability ?? null) : d.effective_probability,
    forecast: d.forecast ?? d.effective_forecast ?? null,
    expected_close: d.expected_close ?? null,
    deal_type: d.deal_type ?? null,
    source: d.source ?? null,
    source_detail: d.source_detail ?? null,
    utm:
      d.utm && Object.values(d.utm).some(Boolean)
        ? Object.entries(d.utm)
            .filter(([, v]) => v)
            .map(([k, v]) => `${k}: ${v}`)
            .join(", ")
        : null,
    partner_company_id: d.partner_company_id ?? null,
    competitors: d.competitors ?? [],
    labels: d.labels ?? [],
    next_step: d.next_step ?? null,
    next_step_at: d.next_step_at ?? null,
    won_at: d.won_at?.slice(0, 10) ?? null,
    lost_at: d.lost_at?.slice(0, 10) ?? null,
    lost_reason: d.lost_reason ?? null,
    lost_note: d.lost_note ?? null,
    created_at: d.created_at?.slice(0, 10) ?? null,
    amount_report: money(d.amount_report, rc),
    weighted: money(d.weighted, rc),
    mrr: d.mrr ? money(d.mrr, rc) : null,
    arr: d.arr ? money(d.arr, rc) : null,
    days_in_stage: d.days_in_stage ?? null,
    age_days: d.age_days ?? null,
    rotting: !!d.rotting,
    has_next_step: !!(task || d.next_step),
    segment: d.company_id ? (names.company(d.company_id)?.segment ?? null) : null,
  };
  const byKey = new Map(customDefs.map((f) => [f.key, f]));
  for (const [k, v] of Object.entries(d.fields ?? {})) {
    values[k] = customValue(byKey.get(k), v, rc);
  }
  return values;
}

export function dealRows(deals: DealView[], names: Names, tasks: Map<string, Activity>, customDefs: FieldDef[]): Row[] {
  return deals.map((d) => ({
    id: d.id,
    values: dealValues(d, names, tasks.get(d.id), customDefs),
  }));
}

// ---- what an edit sends ----

export type CellChange =
  | { kind: "deal"; body: DealInput }
  | { kind: "values"; fields: Record<string, unknown> }
  | {
      kind: "move";
      stageId: string;
      pipelineId: string;
      lost: boolean;
      won: boolean;
    }
  | { kind: "readonly"; hint: string };

const DEAL_KEYS = new Set([
  "title",
  "company_id",
  "primary_person_id",
  "owner",
  "billing",
  "contract_months",
  "forecast",
  "expected_close",
  "deal_type",
  "source",
  "source_detail",
  "partner_company_id",
  "competitors",
  "labels",
  "next_step",
  "next_step_at",
]);

/** cellChange: what saving a value of a field sends: a deal edit, a custom
 *  field value, a stage move, or nothing (a derived field). */
export function cellChange(key: string, value: FieldValue, pipelines: CrmPipeline[], customKeys: ReadonlySet<string>): CellChange {
  const ro = READONLY_HINT[key];
  if (key === "stage_id") {
    const at = stageOf(pipelines, typeof value === "string" ? value : undefined);
    if (!at) {
      return { kind: "readonly", hint: "Choose one of the pipeline's stages." };
    }
    return {
      kind: "move",
      stageId: at.stage.id,
      pipelineId: at.pipeline.id,
      lost: at.stage.kind === "lost",
      won: at.stage.kind === "won",
    };
  }
  if (key === "amount") {
    const m = value as Money | null;
    if (!m || m.amount === null) {
      return { kind: "deal", body: { amount: 0 } };
    }
    return { kind: "deal", body: { amount: m.amount, currency: m.currency } };
  }
  if (key === "probability") {
    return {
      kind: "deal",
      body: {
        probability: value === null || value === undefined || value === "" ? -1 : Math.round(Number(value)),
      },
    };
  }
  if (DEAL_KEYS.has(key)) {
    let v: unknown = value;
    if (v === null || v === undefined) {
      v = key === "competitors" || key === "labels" ? [] : key === "contract_months" ? 0 : "";
    }
    return { kind: "deal", body: { [key]: v } as DealInput };
  }
  if (customKeys.has(key)) {
    let v: unknown = value ?? null;
    if (v && typeof v === "object" && !Array.isArray(v) && "amount" in (v as Money)) {
      v = (v as Money).amount;
    }
    return { kind: "values", fields: { [key]: v } };
  }
  return { kind: "readonly", hint: ro ?? "This field is not edited here." };
}

// ---- views ----

export const DEAL_VIEW_PREFIX = "deals.";

const COLS: ViewColumn[] = [
  { key: "title", width: 280 },
  { key: "company_id", width: 200 },
  { key: "stage_id", width: 200 },
  { key: "amount", width: 130 },
  { key: "weighted", width: 130 },
  { key: "expected_close", width: 130 },
  { key: "next_step", width: 220 },
  { key: "owner", width: 110 },
];
const LEAD_COLS: ViewColumn[] = [
  { key: "title", width: 300 },
  { key: "company_id", width: 200 },
  { key: "people", width: 200 },
  { key: "source", width: 120 },
  { key: "source_detail", width: 240 },
  { key: "created_at", width: 120 },
  { key: "owner", width: 110 },
];

function monthBounds(today: string): [string, string] {
  const first = `${today.slice(0, 7)}-01`;
  const next = addMonths(first, 1);
  const d = new Date(`${next}T00:00:00Z`);
  d.setUTCDate(0);
  return [first, d.toISOString().slice(0, 10)];
}

/** shippedViews: the views the Deals screen ships with (crm-ux.md 4.2). */
export function shippedViews(me: string, today: string): SavedView[] {
  const open: Filter = { field: "status", op: "any_of", values: ["open"] };
  const byClose: Sort[] = [{ field: "expected_close", dir: "asc" }];
  const v = (id: string, name: string, filters: Filter[], extra: Partial<SavedView> = {}): SavedView => ({
    id: DEAL_VIEW_PREFIX + id,
    name,
    shared: true,
    columns: COLS,
    filters,
    sorts: byClose,
    aggregates: {},
    layout: "table",
    ...extra,
  });
  const [first, last] = monthBounds(today);
  return [
    v("board", "Board", [], { layout: "board", isDefault: true, sorts: [] }),
    v("open", "All open", [open]),
    v("mine", "My deals", [open, { field: "owner", op: "any_of", values: [me] }]),
    v("closing", "Closing this month", [open, { field: "expected_close", op: "between", values: [first, last] }]),
    v("no-next-step", "Without next step", [open, { field: "has_next_step", op: "unchecked", values: [] }]),
    v("rotting", "Rotting", [open, { field: "rotting", op: "checked", values: [] }], { sorts: [{ field: "days_in_stage", dir: "desc" }] }),
    v("won", "Won", [{ field: "status", op: "any_of", values: ["won"] }], {
      sorts: [{ field: "won_at", dir: "desc" }],
      columns: [...COLS.slice(0, 4), { key: "won_at", width: 120 }, { key: "owner", width: 110 }],
    }),
    v("lost", "Lost", [{ field: "status", op: "any_of", values: ["lost"] }], {
      sorts: [{ field: "lost_at", dir: "desc" }],
      columns: [...COLS.slice(0, 4), { key: "lost_reason", width: 160 }, { key: "lost_at", width: 120 }, { key: "owner", width: 110 }],
    }),
    v("leads", "Leads", [{ field: "status", op: "any_of", values: ["lead"] }], {
      columns: LEAD_COLS,
      sorts: [{ field: "created_at", dir: "desc" }],
    }),
  ];
}

/** LEADS_VIEW: the shipped view of the leads, whose bulk bar converts. */
export const LEADS_VIEW = `${DEAL_VIEW_PREFIX}leads`;

export function viewFromRecord(r: SavedViewRecord, base?: SavedView): SavedView {
  const st = (r.state ?? {}) as Partial<SavedView>;
  return {
    id: r.id,
    name: r.name,
    shared: r.shared,
    layout: r.layout ?? base?.layout ?? "table",
    isDefault: !!r.default,
    columns: Array.isArray(st.columns) ? st.columns : (base?.columns ?? COLS),
    filters: Array.isArray(st.filters) ? st.filters : (base?.filters ?? []),
    sorts: Array.isArray(st.sorts) ? st.sorts : (base?.sorts ?? []),
    aggregates: st.aggregates && typeof st.aggregates === "object" ? st.aggregates : (base?.aggregates ?? {}),
  };
}

export function recordOfView(v: SavedView, entity: string, order: number, hidden = false): SavedViewRecord {
  return {
    id: v.id,
    entity,
    name: v.name,
    shared: v.shared,
    layout: v.layout ?? "table",
    default: !!v.isDefault,
    hidden: hidden || undefined,
    order,
    state: {
      columns: v.columns,
      filters: v.filters,
      sorts: v.sorts,
      aggregates: v.aggregates ?? {},
    },
  };
}

/** mergeViews: the shipped views with the server's copies over them (a
 *  hidden copy takes a shipped view off), then the saved ones by order. A
 *  default on the server wins over the shipped default. */
export function mergeViews(shipped: SavedView[], records: SavedViewRecord[]): SavedView[] {
  const byId = new Map(records.map((r) => [r.id, r]));
  const out: { v: SavedView; order: number }[] = [];
  shipped.forEach((s, i) => {
    const r = byId.get(s.id);
    if (r?.hidden) {
      return;
    }
    out.push({ v: r ? viewFromRecord(r, s) : s, order: r?.order ?? i });
  });
  const shippedIds = new Set(shipped.map((s) => s.id));
  for (const r of records) {
    if (!shippedIds.has(r.id) && !r.hidden) {
      out.push({ v: viewFromRecord(r), order: r.order ?? shipped.length });
    }
  }
  out.sort((a, b) => a.order - b.order);
  const views = out.map((x) => x.v);
  if (records.some((r) => r.default && !r.hidden)) {
    const def = records.find((r) => r.default && !r.hidden)!.id;
    return views.map((v) => ({ ...v, isDefault: v.id === def }));
  }
  return views;
}

/** viewChanges: what to send when the list of views changes: the views
 *  added or changed (with their position), and the removed ones: a shipped
 *  view is hidden, a saved one deleted. */
export function viewChanges(before: SavedView[], after: SavedView[], shippedIds: ReadonlySet<string>, entity: string): { put: SavedViewRecord[]; remove: string[] } {
  const old = new Map(before.map((v, i) => [v.id, { v, i }]));
  const put: SavedViewRecord[] = [];
  after.forEach((v, i) => {
    const o = old.get(v.id);
    if (!o || JSON.stringify(o.v) !== JSON.stringify(v) || o.i !== i) {
      put.push(recordOfView(v, entity, i));
    }
  });
  const remove: string[] = [];
  const now = new Set(after.map((v) => v.id));
  for (const v of before) {
    if (!now.has(v.id)) {
      if (shippedIds.has(v.id)) {
        put.push(recordOfView(v, entity, 0, true));
      } else {
        remove.push(v.id);
      }
    }
  }
  return { put, remove };
}

// ---- the record ----

export type PathStep = {
  id: string;
  name: string;
  state: "done" | "current" | "todo";
  kind: "open" | "won" | "lost";
};

/** stagePath: the pipeline's stages as a path (Salesforce Path): the ones
 *  the deal passed are done, its own is current. A won or lost deal shows
 *  its close as the current step. */
export function stagePath(p: CrmPipeline, d: Deal): PathStep[] {
  const at = p.stages.findIndex((s) => s.id === d.stage_id);
  const open = p.stages.filter(isOpenStage);
  const steps: PathStep[] = open.map((s) => {
    const i = p.stages.indexOf(s);
    const state: PathStep["state"] = s.id === d.stage_id ? "current" : at >= 0 && i < at ? "done" : d.status === "won" ? "done" : "todo";
    return { id: s.id, name: s.name, state, kind: "open" };
  });
  const won = p.stages.find((s) => s.kind === "won");
  const lost = p.stages.find((s) => s.kind === "lost");
  if (d.status === "lost") {
    steps.push({
      id: lost?.id ?? "__lost",
      name: lost?.name ?? "Lost",
      state: "current",
      kind: "lost",
    });
  } else {
    steps.push({
      id: won?.id ?? "__won",
      name: won?.name ?? "Won",
      state: d.status === "won" ? "current" : "todo",
      kind: "won",
    });
  }
  return steps;
}

export const DEFAULT_KEY_FACTS = ["amount", "expected_close", "probability", "next_step", "owner"];

/** keyFactsOf: the fields on top of a deal: its stage's key fields, else
 *  the default five; only fields that exist. */
export function keyFactsOf(ps: CrmPipeline[], d: Deal, known: ReadonlySet<string>): string[] {
  const st = stageOf(ps, d.stage_id)?.stage as (CrmStage & { key_fields?: string[] }) | undefined;
  const keys = st?.key_fields?.length ? st.key_fields : DEFAULT_KEY_FACTS;
  return keys.filter((k) => known.has(k));
}

export function itemTotal(li: LineItem): number {
  return Math.round(li.quantity * li.unit_price * (1 - (li.discount_pct ?? 0) / 100) * 100) / 100;
}

export function itemsTotal(items: LineItem[]): number {
  return Math.round(items.reduce((a, li) => a + itemTotal(li), 0) * 100) / 100;
}

/** monthly: the monthly value of an amount paid by a billing; null for a
 *  one-time payment. */
export function monthly(amount: number, billing: string | undefined): number | null {
  if (billing === "monthly") {
    return amount;
  }
  if (billing === "annual") {
    return amount / 12;
  }
  return null;
}

/** recurringPreview: MRR and ARR of a deal as edited, in its own currency:
 *  the recurring line items, else the deal's amount by its billing. The
 *  server's numbers (in the report currency) replace these on save. */
export function recurringPreview(d: Pick<Deal, "amount" | "billing" | "items">): { mrr: number; arr: number } {
  let mrr = 0;
  const items = d.items ?? [];
  if (items.length) {
    for (const li of items) {
      mrr += monthly(itemTotal(li), li.billing ?? d.billing) ?? 0;
    }
  } else {
    mrr = monthly(d.amount ?? 0, d.billing) ?? 0;
  }
  mrr = Math.round(mrr * 100) / 100;
  return { mrr, arr: Math.round(mrr * 12 * 100) / 100 };
}

/** owners: the logins deals are assigned to, the user first. */
export function ownersOf(deals: Deal[], me: string): string[] {
  const s = new Set<string>([me]);
  for (const d of deals) {
    if (d.owner) {
      s.add(d.owner);
    }
  }
  return [me, ...[...s].filter((o) => o !== me).sort()];
}

/** rotDays: "12 days in Demo" and whether the deal is late or forgotten. */
export function rotState(d: DealView, stage: CrmStage | undefined): "none" | "late" | "forgotten" {
  const lim = stage?.rotting_days ?? 0;
  const days = d.days_in_stage ?? 0;
  if (!lim || d.status !== "open") {
    return "none";
  }
  return days > lim * 2 ? "forgotten" : days > lim ? "late" : "none";
}

/** emptyCrm: the shape of the CRM before anything is loaded. */
export const EMPTY_CRM: CrmData = {
  config: {
    pipelines: [],
    fields: [],
    layouts: [],
    lists: { lost_reasons: [], deal_types: [], sources: [], products: [] },
  },
  layouts: {},
  report_currency: "EUR",
  deals: [],
  activities: [],
  counts: {},
  targets: {},
};
