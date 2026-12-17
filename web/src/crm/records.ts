// The model of the CRM's Companies and People screens: the table columns
// (built-in and custom fields), the rows, the shipped views, the record
// card's field definitions and values, what an edit sends to the server,
// and the timeline items. Pure.

import { kindLabel, PERSON_STAGES, ROLES, roleLabel, SEGMENTS, segmentLabel, SENIORITIES, seniorityLabel, stageLabel } from "../kinds";
import type { Column, Row, SavedView } from "../ui/table";
import type { TimelineItem } from "../ui/timeline";
import type { FieldDef, FieldEntity, FieldType, FieldValue, Money, Option } from "../ui/types";
import type { AccountRow, CompanyRecord, ConsentState, ContactRow, DealView, PersonRecord, TimelineEntry } from "./types";
import { ownerOptions } from "../users";
import { count } from "../ui/format";

/** CUSTOM: the prefix of a custom field's column key, so a custom "phone"
 *  never meets the built-in one. */
export const CUSTOM = "f.";

export const SEGMENT_HUE: Record<string, string> = {
  dream100: "purple",
  integrator: "blue",
  industry: "teal",
  science: "green",
  foundation: "orange",
  community: "yellow",
  other: "gray",
};

export const SEGMENT_OPTIONS: Option[] = SEGMENTS.map((s) => ({
  value: s,
  label: segmentLabel(s),
  color: SEGMENT_HUE[s],
}));
export const TIER_OPTIONS: Option[] = [
  { value: "1", label: "Tier 1", color: "red" },
  { value: "2", label: "Tier 2", color: "orange" },
  { value: "3", label: "Tier 3", color: "gray" },
];
export const ROLE_OPTIONS: Option[] = ROLES.map((r, i) => ({
  value: r,
  label: roleLabel(r),
  color: ["green", "purple", "blue", "teal", "gray", "gray"][i] ?? "gray",
}));
export const STAGE_OPTIONS: Option[] = PERSON_STAGES.map((s, i) => ({
  value: s,
  label: stageLabel(s),
  color: i < 2 ? "gray" : i < 5 ? "blue" : i < 7 ? "teal" : "green",
}));
export const SENIORITY_OPTIONS: Option[] = SENIORITIES.map((s) => ({
  value: s,
  label: seniorityLabel(s),
}));

export const CONSENT_LABEL: Record<ConsentState, string> = {
  marketing: "Agreed to marketing mail",
  given: "Consent without marketing",
  none: "No consent on record",
  unsubscribed: "Unsubscribed",
  bounced: "Address bounced",
  complained: "Marked as spam",
  suppressed: "Suppressed by hand",
};
export const CONSENT_OPTIONS: Option[] = (Object.keys(CONSENT_LABEL) as ConsentState[]).map((c) => ({
  value: c,
  label: CONSENT_LABEL[c],
  color: c === "marketing" ? "green" : c === "given" ? "teal" : c === "none" ? "gray" : "red",
}));

/** optionsOf: the distinct non-empty values as options, sorted. */
const SOURCE_TEXT: Record<string, string> = {
  pipedrive: "Pipedrive import",
  apollo: "Apollo",
  "dream100 list": "Dream 100 list",
  dream100: "Dream 100",
  import: "Import",
  form: "Form",
  web_form: "Web form",
  manual: "Added by hand",
  mcp: "Added by the assistant",
  agent: "Added by the assistant",
  linkedin: "LinkedIn",
  csv: "CSV import",
};

/** recordSourceLabel: where a record came from, as people read it
 *  ("pipedrive" → "Pipedrive import"). */
export function recordSourceLabel(source: string | undefined | null): string | null {
  const s = (source ?? "").trim();
  if (!s) {
    return null;
  }
  return SOURCE_TEXT[s.toLowerCase()] ?? s.charAt(0).toUpperCase() + s.slice(1).replace(/_/g, " ");
}

/** valueLabel: a lower-case stored value (an industry) with a capital letter
 *  as an option label; the stored value stays as it is. */
export function valueLabel(v: string): string {
  return v ? v.charAt(0).toLocaleUpperCase() + v.slice(1) : v;
}

export function optionsOf(values: Iterable<string | undefined>): Option[] {
  const seen = new Map<string, string>();
  for (const v of values) {
    const t = (v ?? "").trim();
    if (t && !seen.has(t.toLowerCase())) {
      seen.set(t.toLowerCase(), t);
    }
  }
  return [...seen.values()].sort((a, b) => a.localeCompare(b)).map((v) => ({ value: v, label: v }));
}

/** day: the day of a moment written as a day or an RFC 3339 time. */
export function day(at: string | undefined): string | null {
  return at ? at.slice(0, 10) : null;
}

function customColumns(defs: FieldDef[], entity: FieldEntity): Column[] {
  return defs
    .filter((d) => d.entity === entity && !d.archived)
    .map((d) => ({
      key: CUSTOM + d.key,
      label: d.label,
      type: d.type,
      options: d.options,
      help: d.help,
      width: d.type === "textarea" ? 240 : 160,
    }));
}

const RO_DERIVED = "Calculated from the company's deals, people and tasks.";

export function companyColumns(defs: FieldDef[], rows: AccountRow[], owners: string[], currency: string): Column[] {
  return [
    { key: "name", label: "Company", type: "text", width: 240 },
    {
      key: "segment",
      label: "Segment",
      type: "select",
      options: SEGMENT_OPTIONS,
      width: 130,
    },
    {
      key: "tier",
      label: "Tier",
      type: "select",
      options: TIER_OPTIONS,
      width: 90,
    },
    {
      key: "owner",
      label: "Owner",
      type: "select",
      options: ownerOptions([...owners, ...rows.map((r) => r.owner)]),
      width: 120,
    },
    {
      key: "open_amount",
      label: "Open pipeline",
      type: "money",
      width: 130,
      readOnly: true,
      readOnlyHint: `The sum of the open deals in ${currency}.`,
    },
    {
      key: "open_deals",
      label: "Open deals",
      type: "number",
      width: 100,
      readOnly: true,
      readOnlyHint: RO_DERIVED,
    },
    {
      key: "has_open_deal",
      label: "Has open deal",
      type: "checkbox",
      width: 110,
      readOnly: true,
      readOnlyHint: RO_DERIVED,
    },
    {
      key: "people",
      label: "People",
      type: "number",
      width: 90,
      readOnly: true,
      readOnlyHint: "The company's current people; those who left are alumni.",
    },
    {
      key: "last_activity",
      label: "Last activity",
      type: "date",
      width: 130,
      readOnly: true,
      readOnlyHint: "The newest touch, done task, call, note or mail on the company, its people or its deals.",
    },
    {
      key: "next_task",
      label: "Next task",
      type: "date",
      width: 120,
      readOnly: true,
      readOnlyHint: "The earliest open task on the company or its deals.",
    },
    {
      key: "country",
      label: "Country",
      type: "select",
      options: optionsOf(rows.map((r) => r.country)),
      width: 130,
    },
    {
      key: "industry",
      label: "Industry",
      type: "select",
      options: optionsOf(rows.map((r) => r.industry)).map((o) => ({ ...o, label: valueLabel(o.label) })),
      width: 160,
    },
    {
      key: "tags",
      label: "Tags",
      type: "multiselect",
      options: optionsOf(rows.flatMap((r) => r.tags)),
      width: 180,
    },
    { key: "domain", label: "Domain", type: "text", width: 160 },
    { key: "employees", label: "Employees", type: "number", width: 110 },
    {
      key: "won_amount",
      label: "Won",
      type: "money",
      width: 120,
      readOnly: true,
      readOnlyHint: `The sum of the won deals in ${currency}.`,
    },
    {
      key: "leads",
      label: "Leads",
      type: "number",
      width: 90,
      readOnly: true,
      readOnlyHint: RO_DERIVED,
    },
    {
      key: "alumni",
      label: "Alumni",
      type: "number",
      width: 90,
      readOnly: true,
      readOnlyHint: "People who left the company.",
    },
    {
      key: "source",
      label: "Source",
      type: "text",
      width: 120,
      readOnly: true,
      readOnlyHint: "Where the company came from: an import, Apollo or a form.",
    },
    {
      key: "created_at",
      label: "Added",
      type: "date",
      width: 120,
      readOnly: true,
      readOnlyHint: "The day the company was added.",
    },
    ...customColumns(defs, "company"),
  ];
}

export function personColumns(defs: FieldDef[], rows: ContactRow[], owners: string[]): Column[] {
  return [
    { key: "name", label: "Person", type: "text", width: 220 },
    { key: "title", label: "Title", type: "text", width: 200 },
    { key: "company", label: "Company", type: "company", width: 180 },
    {
      key: "segment",
      label: "Segment",
      type: "select",
      options: SEGMENT_OPTIONS,
      width: 130,
      help: "Their own segment, else their company's.",
    },
    {
      key: "role",
      label: "Role",
      type: "select",
      options: ROLE_OPTIONS,
      width: 130,
    },
    {
      key: "stage",
      label: "Stage",
      type: "select",
      options: STAGE_OPTIONS,
      width: 120,
      readOnly: true,
      readOnlyHint: "The outreach stage their touches reach.",
    },
    {
      key: "tier",
      label: "Tier",
      type: "select",
      options: TIER_OPTIONS,
      width: 90,
    },
    {
      key: "owner",
      label: "Owner",
      type: "select",
      options: ownerOptions([...owners, ...rows.map((r) => r.owner)]),
      width: 120,
    },
    { key: "email", label: "Email", type: "email", width: 200 },
    { key: "phone", label: "Phone", type: "phone", width: 140 },
    { key: "linkedin", label: "LinkedIn", type: "url", width: 180 },
    { key: "location", label: "Location", type: "text", width: 160 },
    {
      key: "last_activity",
      label: "Last activity",
      type: "date",
      width: 130,
      readOnly: true,
      readOnlyHint: "The newest touch, done task, call, note or mail with them.",
    },
    {
      key: "open_deals",
      label: "Open deals",
      type: "number",
      width: 100,
      readOnly: true,
      readOnlyHint: "The open deals they are on.",
    },
    {
      key: "has_open_deal",
      label: "Has open deal",
      type: "checkbox",
      width: 110,
      readOnly: true,
      readOnlyHint: "Whether they are on an open deal.",
    },
    {
      key: "consent",
      label: "Consent",
      type: "select",
      options: CONSENT_OPTIONS,
      width: 180,
      readOnly: true,
      readOnlyHint: "From forms and campaigns: their consent and whether their address is suppressed.",
    },
    {
      key: "seniority",
      label: "Seniority",
      type: "select",
      options: SENIORITY_OPTIONS,
      width: 120,
    },
    {
      key: "tags",
      label: "Tags",
      type: "multiselect",
      options: optionsOf(rows.flatMap((r) => r.tags)),
      width: 180,
    },
    {
      key: "alumni",
      label: "Alumni",
      type: "checkbox",
      width: 90,
      readOnly: true,
      readOnlyHint: "They left their company; the Dream 100 dossier moves people.",
    },
    {
      key: "source",
      label: "Source",
      type: "text",
      width: 120,
      readOnly: true,
      readOnlyHint: "Where the person came from.",
    },
    {
      key: "created_at",
      label: "Added",
      type: "date",
      width: 120,
      readOnly: true,
      readOnlyHint: "The day the person was added.",
    },
    ...customColumns(defs, "person"),
  ];
}

/** customValue reads a stored custom value as the kit's field value. */
export function customValue(type: FieldType, v: unknown, currency: string): FieldValue {
  if (v === undefined || v === null || v === "") {
    return null;
  }
  if (type === "money" && typeof v === "number") {
    return { amount: v, currency } satisfies Money;
  }
  if (Array.isArray(v)) {
    return v.map(String);
  }
  if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") {
    return v;
  }
  return String(v);
}

function customValues(defs: FieldDef[], entity: FieldEntity, fields: Record<string, unknown> | undefined, currency: string): Record<string, FieldValue> {
  const out: Record<string, FieldValue> = {};
  for (const d of defs) {
    if (d.entity === entity) {
      out[CUSTOM + d.key] = customValue(d.type, fields?.[d.key], currency);
    }
  }
  return out;
}

const tier = (t: number | undefined) => (t ? String(t) : null);
const money = (n: number, currency: string): Money | null => (n ? { amount: n, currency } : null);

export function accountRow(r: AccountRow, defs: FieldDef[], currency: string): Row {
  return {
    id: r.id,
    values: {
      name: r.name,
      segment: r.segment,
      tier: tier(r.tier),
      owner: r.owner || null,
      open_amount: money(r.open_amount, currency),
      open_deals: r.open_deals,
      has_open_deal: r.open_deals > 0,
      people: r.people,
      last_activity: day(r.last_activity),
      next_task: r.next_task || null,
      country: r.country || null,
      industry: r.industry || null,
      tags: r.tags,
      domain: r.domain || null,
      employees: r.employees || null,
      won_amount: money(r.won_amount, currency),
      leads: r.leads,
      alumni: r.alumni,
      source: recordSourceLabel(r.source),
      created_at: day(r.created_at),
      ...customValues(defs, "company", r.fields, currency),
    },
  };
}

export function contactRow(r: ContactRow, defs: FieldDef[], currency: string): Row {
  return {
    id: r.id,
    values: {
      name: r.name,
      title: r.title || null,
      company: r.company_id || null,
      segment: r.segment,
      role: r.role || null,
      stage: r.stage,
      tier: tier(r.tier),
      owner: r.owner || null,
      email: r.email || null,
      phone: r.phone || null,
      linkedin: r.linkedin || null,
      location: r.location || null,
      last_activity: day(r.last_activity),
      open_deals: r.open_deals,
      has_open_deal: r.open_deals > 0,
      consent: r.consent,
      seniority: r.seniority || null,
      tags: r.tags,
      alumni: !!r.alumni,
      source: recordSourceLabel(r.source),
      created_at: day(r.created_at),
      ...customValues(defs, "person", r.fields, currency),
    },
  };
}

const col = (key: string, width: number) => ({ key, width });

/** SHIPPED: the views every list starts with (crm-ux.md 4.2). */
export function shippedViews(entity: "company" | "person"): SavedView[] {
  if (entity === "company") {
    const columns = [col("name", 240), col("segment", 130), col("tier", 90), col("owner", 120), col("open_amount", 130), col("people", 90), col("last_activity", 130), col("country", 130), col("tags", 180)];
    return [
      {
        id: "company-all",
        name: "All",
        shared: true,
        columns,
        filters: [],
        sorts: [{ field: "name", dir: "asc" }],
        isDefault: true,
      },
      {
        id: "company-dream100",
        name: "Dream 100",
        shared: true,
        columns,
        filters: [{ field: "segment", op: "any_of", values: ["dream100"] }],
        sorts: [{ field: "tier", dir: "asc" }],
      },
      {
        id: "company-integrators",
        name: "Integrators",
        shared: true,
        columns,
        filters: [{ field: "segment", op: "any_of", values: ["integrator"] }],
        sorts: [{ field: "name", dir: "asc" }],
      },
      {
        id: "company-open",
        name: "With open deals",
        shared: true,
        columns: [col("name", 240), col("segment", 130), col("owner", 120), col("open_deals", 100), col("open_amount", 130), col("next_task", 120), col("last_activity", 130)],
        filters: [{ field: "has_open_deal", op: "checked", values: [] }],
        sorts: [{ field: "open_amount", dir: "desc" }],
        aggregates: { open_amount: "sum" },
      },
    ];
  }
  const columns = [col("name", 220), col("title", 200), col("company", 180), col("segment", 130), col("role", 130), col("stage", 120), col("owner", 120), col("email", 200), col("last_activity", 130)];
  return [
    {
      id: "person-all",
      name: "All",
      shared: true,
      columns,
      filters: [],
      sorts: [{ field: "name", dir: "asc" }],
      isDefault: true,
    },
    {
      id: "person-decision",
      name: "Decision makers",
      shared: true,
      columns,
      filters: [{ field: "role", op: "any_of", values: ["decision_maker"] }],
      sorts: [{ field: "name", dir: "asc" }],
    },
    {
      id: "person-nocompany",
      name: "No company",
      shared: true,
      columns: [col("name", 220), col("title", 200), col("segment", 130), col("location", 160), col("email", 200), col("consent", 180), col("last_activity", 130)],
      filters: [{ field: "company", op: "empty", values: [] }],
      sorts: [{ field: "name", dir: "asc" }],
    },
  ];
}

/** Patch is what an edit sends: the record's own route, its custom
 *  values, or nothing for a value that cannot be edited. */
export type Patch = { kind: "record"; body: Record<string, unknown> } | { kind: "values"; fields: Record<string, unknown> } | { kind: "none"; reason: string };

/** plain: a field value as JSON the server takes (money as its amount). */
export function plain(v: FieldValue): unknown {
  if (v === undefined || v === null || v === "") {
    return null;
  }
  if (typeof v === "object" && !Array.isArray(v)) {
    return (v as Money).amount;
  }
  return v;
}

const COMPANY_TEXT = new Set(["name", "domain", "owner", "country", "industry", "segment", "linkedin", "notes"]);
const PERSON_TEXT = new Set(["name", "title", "email", "phone", "linkedin", "location", "owner", "role", "seniority", "segment", "notes", "employer"]);

/** patchFor turns an edit of a column or a card field into a request. */
export function patchFor(entity: "company" | "person", key: string, v: FieldValue): Patch {
  if (key.startsWith(CUSTOM)) {
    return { kind: "values", fields: { [key.slice(CUSTOM.length)]: plain(v) } };
  }
  const text = entity === "company" ? COMPANY_TEXT : PERSON_TEXT;
  const p = plain(v);
  if (text.has(key)) {
    if (key === "name" && !p) {
      return { kind: "none", reason: `A ${entity} needs a name.` };
    }
    if (entity === "company" && key === "segment" && !p) {
      return { kind: "none", reason: "A company always has a segment." };
    }
    return { kind: "record", body: { [key]: p === null ? "" : String(p) } };
  }
  switch (key) {
    case "tier":
      return { kind: "record", body: { tier: p === null ? 0 : Number(p) } };
    case "tags":
      return { kind: "record", body: { tags: Array.isArray(p) ? p : [] } };
    case "employees":
    case "revenue_usd":
      return {
        kind: "record",
        body: { [key]: p === null ? 0 : Math.round(Number(p)) },
      };
    case "company":
    case "company_id":
      return entity === "person" ? { kind: "record", body: { company_id: p === null ? "" : String(p) } } : { kind: "none", reason: "" };
  }
  return {
    kind: "none",
    reason: "This value is calculated and cannot be edited here.",
  };
}

/** BUILTIN_DEFS: the built-in fields of the record cards, as the kit's
 *  field definitions (the layout names them by these keys). */
export function builtinDefs(entity: "company" | "person", owners: string[]): FieldDef[] {
  const d = (key: string, label: string, type: FieldType, options?: Option[], help?: string): FieldDef => ({ key, entity, label, type, options, help });
  const ownerOpts = ownerOptions(owners);
  if (entity === "company") {
    return [
      d("name", "Name", "text"),
      d("domain", "Domain", "text"),
      d("linkedin", "LinkedIn", "url"),
      d("segment", "Segment", "select", SEGMENT_OPTIONS),
      d("tier", "Tier", "select", TIER_OPTIONS),
      d("owner", "Owner", "select", ownerOpts),
      d("tags", "Tags", "multiselect", []),
      d("industry", "Industry", "text"),
      d("country", "Country", "text"),
      d("employees", "Employees", "number"),
      d("revenue_usd", "Revenue, USD", "number"),
      d("notes", "Notes", "textarea"),
      d("source", "Source", "text", undefined, "Where the company came from; set on import."),
    ];
  }
  return [
    d("name", "Name", "text"),
    d("title", "Title", "text"),
    d("company_id", "Company", "company"),
    d("employer", "Employer", "text", undefined, "An employer we do not track as a company."),
    d("role", "Role", "select", ROLE_OPTIONS),
    d("seniority", "Seniority", "select", SENIORITY_OPTIONS),
    d("segment", "Segment", "select", SEGMENT_OPTIONS, "Their own segment; empty takes their company's."),
    d("tier", "Tier", "select", TIER_OPTIONS),
    d("email", "Email", "email"),
    d("linkedin", "LinkedIn", "url"),
    d("location", "Location", "text"),
    d("owner", "Owner", "select", ownerOpts),
    d("tags", "Tags", "multiselect", []),
    d("notes", "Notes", "textarea"),
    d("source", "Source", "text", undefined, "Where the person came from; set on import."),
  ];
}

/** READ_ONLY_FIELDS: card fields shown but not edited (set by imports). */
export const READ_ONLY_FIELDS = new Set(["source"]);

export function companyValues(c: CompanyRecord, defs: FieldDef[], currency: string): Record<string, FieldValue> {
  return {
    name: c.name,
    domain: c.domain || null,
    linkedin: c.linkedin || null,
    segment: c.segment,
    tier: tier(c.tier),
    owner: c.owner || null,
    tags: c.tags ?? [],
    industry: c.industry || null,
    country: c.country || null,
    employees: c.employees || null,
    revenue_usd: c.revenue_usd || null,
    notes: c.notes || null,
    source: recordSourceLabel(c.source),
    ...customValues(defs, "company", c.fields, currency),
  };
}

export function personValues(p: PersonRecord, defs: FieldDef[], currency: string): Record<string, FieldValue> {
  return {
    name: p.name,
    title: p.title || null,
    company_id: p.company_id || null,
    employer: p.employer || null,
    role: p.role || null,
    seniority: p.seniority || null,
    segment: p.segment || null,
    tier: tier(p.tier),
    email: p.email || null,
    linkedin: p.linkedin || null,
    location: p.location || null,
    owner: p.owner || null,
    tags: p.tags ?? [],
    notes: p.notes || null,
    source: recordSourceLabel(p.source),
    ...customValues(defs, "person", p.fields, currency),
  };
}

/** cardDefs: the card's definitions, the custom ones under their prefixed
 *  keys as the layout names them unprefixed. */
export function cardDefs(entity: "company" | "person", custom: FieldDef[], owners: string[], tagOptions: Option[]): FieldDef[] {
  return [...builtinDefs(entity, owners).map((d) => (d.key === "tags" ? { ...d, options: tagOptions } : d)), ...custom.filter((d) => d.entity === entity).map((d) => ({ ...d }))];
}

/** cardValues keys the custom values without the column prefix, as the
 *  layout names them. */
export function unprefix(values: Record<string, FieldValue>): Record<string, FieldValue> {
  const out: Record<string, FieldValue> = {};
  for (const [k, v] of Object.entries(values)) {
    out[k.startsWith(CUSTOM) ? k.slice(CUSTOM.length) : k] = v;
  }
  return out;
}

/** firstLine: a note's first line without Markdown marks. */
export function firstLine(md: string): string {
  const line = md.split("\n").find((l) => l.trim()) ?? "";
  return line
    .replace(/^#+\s*/, "")
    .replace(/[*_`>]/g, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .trim()
    .slice(0, 140);
}

function excerpt(text: string | undefined, n = 160): string {
  const t = (text ?? "").replace(/\s+/g, " ").trim();
  return t.length > n ? `${t.slice(0, n - 1)}…` : t;
}

function sizeLabel(n: number): string {
  if (n >= 1 << 20) {
    return `${(n / (1 << 20)).toFixed(1)} MB`;
  }
  if (n >= 1024) {
    return `${Math.round(n / 1024)} KB`;
  }
  return `${n} B`;
}

/** TimelineNames: what the timeline tags items with on a company. */
export interface TimelineNames {
  people: ReadonlyMap<string, string>;
  deals: ReadonlyMap<string, string>;
}

/** timelineItems turns GET /api/crm/timeline into the kit's items; on a
 *  company each item is tagged with its people and deal. */
export function timelineItems(entries: TimelineEntry[], names: TimelineNames, tagged: boolean): TimelineItem[] {
  const out: TimelineItem[] = [];
  const tags = (dealId?: string, people?: string[], personId?: string): string[] | undefined => {
    if (!tagged) {
      return undefined;
    }
    const t = [...(people ?? []), ...(personId ? [personId] : [])].map((p) => names.people.get(p)).filter((x): x is string => !!x);
    const deal = dealId ? names.deals.get(dealId) : undefined;
    if (deal) {
      t.push(deal);
    }
    return t.length ? [...new Set(t)] : undefined;
  };
  for (const e of entries) {
    if (e.activity) {
      const a = e.activity;
      const kind = a.kind === "call" ? "call" : a.kind === "meeting" || a.kind === "lunch" ? "meeting" : "task";
      const at = a.done ? a.done_at || e.at : a.due ? `${a.due}T${a.due_time || "09:00"}:00` : e.at;
      out.push({
        id: `a:${a.id}`,
        kind,
        at,
        title: a.subject,
        body: a.note || undefined,
        by: a.owner,
        done: kind === "task" ? !!a.done : true,
        tags: tags(a.deal_id, a.person_ids),
      });
    } else if (e.note) {
      const n = e.note;
      const lines = n.body.split("\n");
      const rest = lines
        .slice(lines.findIndex((l) => l.trim()) + 1)
        .join("\n")
        .trim();
      out.push({
        id: `n:${n.id}`,
        kind: "note",
        at: n.at,
        title: firstLine(n.body) || "Note",
        body: rest || undefined,
        by: n.by,
        pinned: n.pinned,
        tags: tags(n.deal_id, n.person_ids),
      });
    } else if (e.mail?.private) {
      const m = e.mail;
      out.push({ id: `m:${m.id}`, kind: "mail", at: m.at, title: privateThreadTitle(m.owner), tags: tags(m.deal_id, m.person_ids) });
    } else if (e.mail) {
      const m = e.mail;
      const last = m.messages[m.messages.length - 1];
      const from = last?.from?.replace(/\s*<[^>]*>/, "") ?? "";
      out.push({
        id: `m:${m.id}`,
        kind: "mail",
        at: m.at,
        title: m.subject || "(no subject)",
        body: last ? `${from}: ${excerpt(last.body_text)}` : undefined,
        meta: m.messages.length > 1 ? count(m.messages.length, "message") : undefined,
        tags: tags(m.deal_id, m.person_ids),
      });
    } else if (e.file) {
      const f = e.file;
      out.push({
        id: `f:${f.id}`,
        kind: "file",
        at: f.at,
        title: f.name,
        meta: sizeLabel(f.size),
        by: f.by,
        href: `/api/files/${encodeURIComponent(f.id)}`,
        tags: tags(f.deal_id, f.person_ids),
      });
    } else if (e.touch) {
      const t = e.touch;
      out.push({
        id: `t:${t.id}`,
        kind: "touch",
        at: t.at,
        title: kindLabel(t.kind),
        body: t.note || undefined,
        by: t.by,
        tags: tags(undefined, undefined, t.person_id),
      });
    } else if (e.campaign) {
      const c = e.campaign;
      out.push({
        id: `c:${c.campaign_id}:${c.email}`,
        kind: "mail",
        at: c.at,
        title: `Campaign: ${c.name}`,
        body: c.subject,
        meta: c.status,
        tags: tags(undefined, undefined, undefined),
      });
    }
  }
  return out;
}

/** dealSummary: "2 open · €24k" style counts of a record's deals. */
export function dealCounts(deals: DealView[]): {
  open: DealView[];
  closed: DealView[];
} {
  return {
    open: deals.filter((d) => d.status === "open" || d.status === "lead"),
    closed: deals.filter((d) => d.status === "won" || d.status === "lost"),
  };
}

/** COMMITTEE_ORDER: the buying committee's roles, the deciders first. */
export const COMMITTEE_ORDER = ["decision_maker", "champion", "technical", "influencer", "user", "other", ""];

export function committee<T extends { role?: string; name: string }>(people: T[]): { role: string; label: string; people: T[] }[] {
  const groups = new Map<string, T[]>();
  for (const p of people) {
    const r = p.role ?? "";
    groups.set(r, [...(groups.get(r) ?? []), p]);
  }
  return COMMITTEE_ORDER.filter((r) => groups.has(r)).map((r) => ({
    role: r,
    label: r ? roleLabel(r) : "No role yet",
    people: groups.get(r)!.sort((a, b) => a.name.localeCompare(b.name)),
  }));
}

/** privateThreadTitle: how someone else's private mail thread reads on a
 *  timeline; its date is beside it. */
export function privateThreadTitle(owner?: string): string {
  return owner ? `A private email thread of ${owner}` : "A private email thread";
}
