// Fixture data of the /ui review page and the kit's tests: deals as table
// rows and board cards, a deal layout with every field type, timeline items.
// Deterministic (a fixed seed), so screenshots compare.

import type { BoardCard, Stage } from "./board";
import { addDays } from "./dates";
import type { FieldEnv } from "./fields";
import type { Column, Row, SavedView } from "./table";
import type { TimelineItem } from "./timeline";
import type { FieldDef, FieldValue, Layout, Option, RecordRef } from "./types";

export const DEMO_TODAY = "2026-12-17";

function rng(seed: number) {
  let s = seed;
  return () => {
    s = (s * 1664525 + 1013904223) % 4294967296;
    return s / 4294967296;
  };
}

export const STAGES: Stage[] = [
  { id: "qualified", label: "Qualified", probability: 20, rottingDays: 14 },
  { id: "demo", label: "Demo", probability: 40, rottingDays: 10 },
  { id: "proposal", label: "Proposal", probability: 60, rottingDays: 10 },
  { id: "negotiation", label: "Negotiation", probability: 80, rottingDays: 7 },
];

export const STAGE_OPTIONS: Option[] = [
  { value: "qualified", label: "Qualified", color: "gray" },
  { value: "demo", label: "Demo", color: "blue" },
  { value: "proposal", label: "Proposal", color: "purple" },
  { value: "negotiation", label: "Negotiation", color: "orange" },
];

export const SOURCE_OPTIONS: Option[] = [
  { value: "dream100", label: "Dream 100", color: "blue" },
  { value: "inbound", label: "Inbound form", color: "green" },
  { value: "partner", label: "Partner", color: "teal" },
  { value: "event", label: "Event", color: "yellow" },
];

export const LABEL_OPTIONS: Option[] = [
  { value: "gpu", label: "GPU", color: "purple" },
  { value: "vmware", label: "VMware exit", color: "red" },
  { value: "sovereign", label: "Sovereign cloud", color: "teal" },
  { value: "dbaas", label: "DBaaS", color: "green" },
];

const COMPANIES = ["Acme GmbH", "Northwind", "Globex", "Initech", "Umbrella Cloud", "Hooli", "Stark Hosting", "Wayne Data", "Tyrell Systems", "Cyberdyne", "Soylent Infra", "Wonka Compute", "Aperture Labs", "Black Mesa", "Massive Dynamic", "Vandelay Industries"];
const PEOPLE = ["Anna Schmidt", "Max Bauer", "Lee Chen", "Olga Petrova", "Jonas Weber", "Sara Rossi", "Tomás Novák", "Aigerim Sadykova", "Pierre Martin", "Nina Larsen", "Юлия Смирнова", "Bruno Costa"];
const WHAT = ["Cozystack PoC", "support subscription", "training", "managed Kubernetes", "GPU cloud", "DBaaS pilot", "migration from VMware", "sovereign cloud RFP", "platform audit", "edge rollout"];
const OWNERS = ["Timur Tukaev", "Andrei Kvapil"];

export const RECORDS: RecordRef[] = [...COMPANIES.map((name, i) => ({ id: `c${i}`, name, kind: "company" as const })), ...PEOPLE.map((name, i) => ({ id: `p${i}`, name, kind: "person" as const }))];

export const ENV: FieldEnv = { today: DEMO_TODAY, currency: "EUR", records: RECORDS };

export const COLUMNS: Column[] = [
  { key: "title", label: "Deal", type: "text", width: 260 },
  { key: "company", label: "Company", type: "company", width: 180 },
  { key: "stage", label: "Stage", type: "select", options: STAGE_OPTIONS, width: 130 },
  { key: "amount", label: "Amount", type: "money", width: 130 },
  { key: "probability", label: "Probability", type: "percent", width: 110 },
  { key: "weighted", label: "Weighted", type: "money", width: 120, readOnly: true, readOnlyHint: "Weighted is the amount times the stage probability; change either of them." },
  { key: "close", label: "Expected close", type: "date", width: 140 },
  { key: "contact", label: "Contact", type: "person", width: 170 },
  { key: "source", label: "Source", type: "select", options: SOURCE_OPTIONS, width: 140 },
  { key: "labels", label: "Labels", type: "multiselect", options: LABEL_OPTIONS, width: 200 },
  { key: "website", label: "Website", type: "url", width: 170 },
  { key: "email", label: "Email", type: "email", width: 200 },
  { key: "phone", label: "Phone", type: "phone", width: 150 },
  { key: "seats", label: "Nodes", type: "number", width: 90 },
  { key: "signed", label: "NDA signed", type: "checkbox", width: 110 },
  { key: "next_step", label: "Next step", type: "textarea", width: 220 },
];

export function demoRows(n = 320): Row[] {
  const r = rng(42);
  const pick = <T,>(xs: T[]) => xs[Math.floor(r() * xs.length)];
  return Array.from({ length: n }, (_, i) => {
    const ci = Math.floor(r() * COMPANIES.length);
    const stage = pick(STAGES);
    const amount = r() < 0.12 ? null : Math.round((5 + r() * 120) * 1000);
    const currency = r() < 0.75 ? "EUR" : "USD";
    const values: Record<string, FieldValue> = {
      title: `${COMPANIES[ci]} — ${pick(WHAT)}`,
      company: `c${ci}`,
      stage: stage.id,
      amount: { amount, currency },
      probability: stage.probability,
      weighted: { amount: amount === null ? null : Math.round((amount * stage.probability) / 100), currency },
      close: r() < 0.1 ? null : addDays(DEMO_TODAY, Math.round(r() * 120 - 20)),
      contact: r() < 0.2 ? null : `p${Math.floor(r() * PEOPLE.length)}`,
      source: pick(SOURCE_OPTIONS).value,
      labels: LABEL_OPTIONS.filter(() => r() < 0.3).map((o) => o.value),
      website: `https://${COMPANIES[ci].toLowerCase().replace(/[^a-z]+/g, "")}.example`,
      email: r() < 0.3 ? null : `${PEOPLE[i % PEOPLE.length].split(" ")[0].toLowerCase().replace(/[^a-z]/g, "") || "julia"}@${COMPANIES[ci].toLowerCase().replace(/[^a-z]+/g, "")}.example`,
      phone: r() < 0.5 ? null : `+49 30 ${Math.floor(1000000 + r() * 8999999)}`,
      seats: Math.round(3 + r() * 60),
      signed: r() < 0.4,
      next_step: r() < 0.3 ? null : pick(["Call the CTO about the PoC scope", "Send the proposal", "Book a demo with the platform team", "Wait for the security questionnaire"]),
    };
    return { id: `d${i + 1}`, values };
  });
}

export const VIEWS: SavedView[] = [
  {
    id: "all",
    name: "All open",
    shared: true,
    isDefault: true,
    columns: COLUMNS.filter((c) => !["email", "phone", "website", "seats"].includes(c.key)).map((c) => ({ key: c.key, width: c.width ?? 160 })),
    filters: [],
    sorts: [{ field: "close", dir: "asc" }],
    aggregates: { amount: "sum", weighted: "sum" },
  },
  {
    id: "closing",
    name: "Closing this month",
    shared: true,
    columns: ["title", "company", "stage", "amount", "close", "contact"].map((k) => ({ key: k, width: COLUMNS.find((c) => c.key === k)?.width ?? 160 })),
    filters: [{ field: "close", op: "between", values: [DEMO_TODAY, "2026-12-31"] }],
    sorts: [{ field: "amount", dir: "desc" }],
    aggregates: { amount: "sum" },
  },
  {
    id: "mine",
    name: "My GPU deals",
    shared: false,
    columns: ["title", "company", "stage", "amount", "labels"].map((k) => ({ key: k, width: COLUMNS.find((c) => c.key === k)?.width ?? 160 })),
    filters: [{ field: "labels", op: "any_of", values: ["gpu"] }],
    sorts: [],
  },
];

export function demoCards(rows: Row[], n = 22): BoardCard[] {
  const r = rng(7);
  return rows.slice(0, n).map((row, i) => {
    const company = RECORDS.find((x) => x.id === row.values.company)?.name;
    const people = PEOPLE.filter(() => r() < 0.25).slice(0, 5);
    return {
      id: row.id,
      stage: String(row.values.stage),
      title: String(row.values.title).replace(/^.* — /, `${company?.split(" ")[0]} — `),
      company,
      amount: row.values.amount as BoardCard["amount"],
      close: (row.values.close as string | null) ?? undefined,
      nextTask: r() < 0.7 ? { text: String(row.values.next_step ?? "Call the CTO"), due: addDays(DEMO_TODAY, Math.round(r() * 6 - 2)) } : undefined,
      people,
      owner: OWNERS[i % 2],
      daysInStage: Math.round(r() * 30),
      priority: r() < 0.2 ? 2 : r() < 0.3 ? 1 : 0,
    };
  });
}

/** Every field type of pkg/sales/crm.go FieldTypes on one deal card. */
export const DEAL_DEFS: FieldDef[] = [
  { key: "amount", entity: "deal", label: "Amount", type: "money", help: "The deal's value in its currency." },
  { key: "expected_close", entity: "deal", label: "Expected close", type: "date" },
  { key: "probability", entity: "deal", label: "Probability", type: "percent" },
  { key: "next_step", entity: "deal", label: "Next step", type: "text" },
  { key: "deal_type", entity: "deal", label: "Type", type: "select", options: [{ value: "new", label: "New business", color: "blue" }, { value: "upsell", label: "Upsell", color: "green" }, { value: "renewal", label: "Renewal", color: "gray" }] },
  { key: "source", entity: "deal", label: "Source", type: "select", options: SOURCE_OPTIONS },
  { key: "labels", entity: "deal", label: "Labels", type: "multiselect", options: LABEL_OPTIONS },
  { key: "company_id", entity: "deal", label: "Company", type: "company" },
  { key: "primary_person_id", entity: "deal", label: "Primary contact", type: "person" },
  { key: "nodes", entity: "deal", label: "Nodes", type: "number" },
  { key: "nda", entity: "deal", label: "NDA signed", type: "checkbox" },
  { key: "website", entity: "deal", label: "Website", type: "url" },
  { key: "billing_email", entity: "deal", label: "Billing email", type: "email" },
  { key: "billing_phone", entity: "deal", label: "Billing phone", type: "phone" },
  { key: "scope", entity: "deal", label: "Scope", type: "textarea", help: "What the PoC covers, in the customer's words." },
  { key: "competitors", entity: "deal", label: "Competitors", type: "multiselect", options: [{ value: "openshift", label: "OpenShift", color: "red" }, { value: "rancher", label: "Rancher", color: "teal" }, { value: "openstack", label: "OpenStack", color: "orange" }] },
  { key: "partner", entity: "deal", label: "Partner", type: "company" },
];

export const DEAL_LAYOUT: Layout = {
  entity: "deal",
  sections: [
    { title: "Deal", fields: ["deal_type", "source", "labels", "company_id", "primary_person_id", "partner"] },
    { title: "Billing", fields: ["nodes", "billing_email", "billing_phone", "website", "nda"] },
    { title: "PoC", fields: ["scope", "competitors"], hidden: [] },
  ],
};

export const DEAL_VALUES: Record<string, FieldValue> = {
  amount: { amount: 24000, currency: "EUR" },
  expected_close: "2027-01-15",
  probability: 40,
  next_step: "Call the CTO about the PoC scope",
  deal_type: "new",
  source: "dream100",
  labels: ["gpu", "sovereign"],
  company_id: "c0",
  primary_person_id: "p0",
  nodes: 12,
  nda: true,
  website: "https://acme.example",
  billing_email: null,
  billing_phone: null,
  scope: "Three sites, 40 GPU nodes, tenant isolation and managed PostgreSQL.",
  competitors: ["openshift"],
  partner: null,
};

export const KEY_FACTS = ["amount", "expected_close", "probability", "next_step"];

export const TIMELINE: TimelineItem[] = [
  { id: "t1", kind: "task", at: "2026-12-17T15:00:00Z", title: "Call the CTO about the PoC scope", by: "TT" },
  { id: "t2", kind: "task", at: "2026-12-15T09:00:00Z", title: "Send the security questionnaire back", by: "AK" },
  { id: "n1", kind: "note", at: "2026-12-02T11:00:00Z", title: "Their cluster runs on Talos, 3 sites", body: "Their cluster runs on Talos across three sites. They want tenant isolation per business unit and a managed PostgreSQL for the billing team. The platform team is five people.", by: "TT", pinned: true },
  { id: "m1", kind: "mail", at: "2026-12-17T10:42:00Z", title: "Re: PoC scope — Anna Schmidt", body: "Thanks, we can start on Monday if the cluster is ready by then. Max will join from the platform side.", meta: "3 messages" },
  { id: "c1", kind: "change", at: "2026-12-16T14:02:00Z", title: "Amount changed from — to €24 000", by: "TT" },
  { id: "c2", kind: "change", at: "2026-12-16T14:02:30Z", title: "Expected close set to 15 Jan 2027", by: "TT" },
  { id: "c3", kind: "change", at: "2026-12-16T14:03:00Z", title: "Labels: GPU, Sovereign cloud", by: "TT" },
  { id: "s1", kind: "stage", at: "2026-12-16T14:05:00Z", title: "Stage changed Qualified → Demo", by: "TT" },
  { id: "k1", kind: "call", at: "2026-12-16T11:30:00Z", title: "Call with Anna Schmidt · 25 min · connected", body: "Agreed on a demo next week; she will bring the platform team.", by: "TT" },
  { id: "l1", kind: "touch", at: "2026-12-10T08:15:00Z", title: "Commented on Max Bauer's post about edge clusters", by: "TT", tags: ["Max Bauer"] },
  { id: "t3", kind: "task", at: "2026-12-09T09:00:00Z", title: "Share the Cozystack architecture deck", done: true, by: "TT" },
];
