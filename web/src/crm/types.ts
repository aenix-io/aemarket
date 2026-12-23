// The JSON shapes of the CRM routes the Companies, People and Settings
// screens call (docs/design/crm.md, "REST"), as pkg/sales and
// internal/service write them.

import type { FieldDef, Layout } from "../ui/types";

export type Segment = "dream100" | "integrator" | "industry" | "science" | "foundation" | "community" | "other";
export type StageKind = "open" | "won" | "lost";
export type DealStatus = "lead" | "open" | "won" | "lost";
export type Billing = "one_time" | "monthly" | "annual";

export interface Stage {
  id: string;
  name: string;
  probability: number;
  rotting_days?: number;
  kind?: StageKind;
  pipedrive_id?: number;
}

export interface Pipeline {
  id: string;
  name: string;
  /** kind: "cfp" is a pipeline of talk proposals, which the sales screens leave out. */
  kind?: "cfp";
  order?: number;
  archived?: boolean;
  stages: Stage[];
  pipedrive_id?: number;
}

export interface Product {
  name: string;
  price?: number;
  currency?: string;
  billing?: Billing;
}

export interface Lists {
  lost_reasons: string[];
  deal_types: string[];
  sources: string[];
  products: Product[];
}

export interface CRMTarget {
  pipeline_id: string;
  stage_id?: string;
}

export interface CRMSettings {
  remind_by_mail: boolean;
  service_mailbox: string;
  /** form_repeat_hours: a person's second submission of a form within this many hours joins the open deal; 0 is 24, -1 is off. */
  form_repeat_hours?: number;
}

export interface CRMConfig {
  pipelines: Pipeline[];
  fields: FieldDef[];
  layouts: Layout[];
  lists: Lists;
}

export type Entity = "company" | "person" | "deal";

/** GET /api/crm/config */
export interface CRMConfigView {
  config: CRMConfig;
  layouts: Record<Entity, Layout>;
  report_currency: string;
  targets: Record<string, CRMTarget>;
  settings: CRMSettings;
  segments: Segment[];
  owners: string[];
  /** pipeline id → stage id → deals; "" is the pipeline's total. */
  deal_counts: Record<string, Record<string, number>>;
  field_use: Partial<Record<Entity, Record<string, number>>>;
  option_use: Partial<Record<Entity, Record<string, Record<string, number>>>>;
}

export interface AccountRow {
  id: string;
  name: string;
  domain?: string;
  linkedin?: string;
  segment: Segment;
  tier?: number;
  owner?: string;
  tags: string[];
  industry?: string;
  country?: string;
  employees?: number;
  revenue_usd?: number;
  source?: string;
  parked?: boolean;
  fields?: Record<string, unknown>;
  pipedrive_id?: number;
  created_at?: string;
  people: number;
  alumni: number;
  open_deals: number;
  open_amount: number;
  leads: number;
  won_deals: number;
  won_amount: number;
  last_activity?: string;
  next_task?: string;
  next_task_subject?: string;
}

export type PersonStage = "cold" | "warming" | "ready" | "invited" | "connected" | "guest" | "pitched" | "replied" | "commercial";
export type ConsentState = "marketing" | "given" | "none" | "unsubscribed" | "bounced" | "complained" | "suppressed";
export type Role = "champion" | "decision_maker" | "technical" | "influencer" | "user" | "other";

export interface ContactRow {
  id: string;
  name: string;
  title?: string;
  company_id?: string;
  company_name?: string;
  employer?: string;
  role?: Role;
  seniority?: string;
  own_segment?: Segment;
  segment: Segment;
  tier?: number;
  owner?: string;
  tags: string[];
  email?: string;
  phone?: string;
  linkedin?: string;
  location?: string;
  source?: string;
  alumni?: boolean;
  excluded?: boolean;
  fields?: Record<string, unknown>;
  pipedrive_id?: number;
  created_at?: string;
  stage: PersonStage;
  open_deals: number;
  last_activity?: string;
  consent: ConsentState;
}

export interface Page<T> {
  total: number;
  offset: number;
  limit: number;
  items: T[];
}

export interface DealView {
  id: string;
  title: string;
  company_id?: string;
  person_ids?: string[];
  primary_person_id?: string;
  pipeline_id?: string;
  stage_id?: string;
  status: DealStatus;
  owner?: string;
  amount?: number;
  currency?: string;
  expected_close?: string;
  next_step?: string;
  next_step_at?: string;
  won_at?: string;
  lost_at?: string;
  lost_reason?: string;
  created_at?: string;
  pipeline_name?: string;
  stage_name?: string;
  stage_kind?: StageKind;
  amount_report?: number;
  report_currency?: string;
  weighted?: number;
  days_in_stage?: number;
  rotting?: boolean;
  next_step_overdue?: boolean;
}

/** The company record as stored (the fields the record page edits). */
export interface CompanyRecord {
  id: string;
  /** version: the record's version; an edit sends it back as base_version. */
  version?: string;
  name: string;
  domain?: string;
  linkedin?: string;
  segment: Segment;
  tier?: number;
  owner?: string;
  tags?: string[];
  notes?: string;
  source?: string;
  parked?: boolean;
  employees?: number;
  revenue_usd?: number;
  industry?: string;
  country?: string;
  fields?: Record<string, unknown>;
  pipedrive_id?: number;
  created_at?: string;
}

export interface Consent {
  source: string;
  text?: string;
  at: string;
  marketing: boolean;
  /** page: the page the form was on; method: how the consent was given. */
  page?: string;
  method?: "checkbox" | "double_opt_in";
  form_id?: string;
  /** form_version: a hash of the consent text the person saw. */
  form_version?: string;
  /** confirmed_at: when the person opened the double opt-in link. */
  confirmed_at?: string;
}

export type LegalBasisKind = "consent" | "legitimate_interest" | "contract" | "none";

/** LegalBasis: why the person may be mailed, where it came from and when. */
export interface LegalBasis {
  basis: LegalBasisKind;
  source?: string;
  at?: string;
  note?: string;
}

export interface PersonRecord {
  id: string;
  /** version: the record's version; an edit sends it back as base_version. */
  version?: string;
  name: string;
  title?: string;
  company_id?: string;
  employer?: string;
  role?: Role;
  seniority?: string;
  segment?: Segment;
  tier?: number;
  tags?: string[];
  source?: string;
  linkedin?: string;
  email?: string;
  phone?: string;
  location?: string;
  owner?: string;
  notes?: string;
  alumni?: boolean;
  consent?: Consent;
  pending_consent?: Consent;
  legal_basis?: LegalBasis;
  fields?: Record<string, unknown>;
  pipedrive_id?: number;
  created_at?: string;
}

export interface AccountDetail {
  company: CompanyRecord;
  row: AccountRow;
  people: ContactRow[];
  alumni: ContactRow[];
  deals: DealView[];
  partner_deals: DealView[];
}

export interface Suppression {
  /** email: empty for an erased person, whose entry keeps only the hash. */
  email: string;
  hash?: string;
  reason: "unsubscribed" | "hard_bounce" | "soft_bounce" | "complaint" | "reply_opt_out" | "erased" | "manual";
  at: string;
  source?: string;
  note?: string;
  removed?: { by: string; at: string; reason: string };
}

export interface PersonCampaign {
  campaign_id: string;
  name: string;
  subject: string;
  email: string;
  status: string;
  at: string;
  event_at?: string;
  clicked?: boolean;
  replied?: boolean;
}

export interface ContactDetail {
  person: PersonRecord;
  row: ContactRow;
  company?: AccountRow;
  deals: DealView[];
  suppression?: Suppression;
  campaigns: PersonCampaign[];
}

export interface Activity {
  id: string;
  kind: "task" | "call" | "meeting" | "email" | "deadline" | "lunch";
  subject: string;
  due?: string;
  due_time?: string;
  duration_min?: number;
  done?: boolean;
  done_at?: string;
  owner?: string;
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
  note?: string;
  created_by?: string;
}

export interface Note {
  id: string;
  body: string;
  by?: string;
  at: string;
  pinned?: boolean;
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
}

export interface MailMessage {
  from: string;
  to?: string[];
  at: string;
  subject?: string;
  body_text?: string;
  sent?: boolean;
}

export interface MailThread {
  id: string;
  subject: string;
  at: string;
  participants?: string[];
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
  messages: MailMessage[];
  /** owner: whose thread it is; shared: the team reads it. */
  owner?: string;
  shared?: boolean;
  /** private: someone else's private thread, shown without its subject and messages. */
  private?: boolean;
}

export interface FileRec {
  id: string;
  name: string;
  size: number;
  type?: string;
  by?: string;
  at: string;
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
}

export interface Touch {
  id: string;
  kind: string;
  person_id?: string;
  company_id?: string;
  at: string;
  by?: string;
  note?: string;
  url?: string;
}

export interface TimelineEntry {
  kind: "activity" | "note" | "mail" | "file" | "touch" | "campaign";
  at: string;
  activity?: Activity;
  note?: Note;
  mail?: MailThread;
  file?: FileRec;
  touch?: Touch;
  campaign?: PersonCampaign;
}

/** A saved view as /api/crm/views stores it (the kit's SavedView). */
export interface StoredView {
  id: string;
  name: string;
  shared: boolean;
  owner?: string;
  columns: { key: string; width: number }[];
  filters: { field: string; op: string; values: string[] }[];
  sorts: { field: string; dir: "asc" | "desc" }[];
  aggregates?: Record<string, string>;
  isDefault?: boolean;
  /** layout: "board" draws the deals' pipeline board; a table otherwise. */
  layout?: "table" | "board";
}

/** GET /api/crm/mail/mailboxes */
export interface CRMMailbox {
  id: string;
  email?: string;
  name?: string;
  owner?: string;
  mine?: boolean;
  can_read?: boolean;
  can_send?: boolean;
}
