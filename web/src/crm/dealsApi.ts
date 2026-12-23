// The CRM's typed client: small calls to /api/crm/... (docs/design/crm.md,
// "REST"). The CRM is never read from /api/state.

import { request } from "../api";
import type { FieldDef, Layout } from "../ui/types";

export type StageKind = "open" | "won" | "lost";

export interface CrmStage {
  id: string;
  name: string;
  probability: number;
  rotting_days?: number;
  kind?: StageKind;
  /** key_fields: the deal fields shown on top while a deal is here. */
  key_fields?: string[];
}

export interface CrmPipeline {
  id: string;
  name: string;
  /** kind: "cfp" is a pipeline of talk proposals, which the sales screens leave out. */
  kind?: "cfp";
  order?: number;
  archived?: boolean;
  stages: CrmStage[];
}

export type DealStatus = "lead" | "open" | "won" | "lost";
export type Billing = "one_time" | "monthly" | "annual";
export type Forecast = "pipeline" | "best_case" | "commit" | "omitted";

export interface LineItem {
  product: string;
  quantity: number;
  unit_price: number;
  discount_pct?: number;
  billing?: Billing;
}

export interface UTM {
  source?: string;
  medium?: string;
  campaign?: string;
  content?: string;
  term?: string;
}

export interface StageEntry {
  pipeline_id?: string;
  stage_id: string;
  at: string;
  by?: string;
}

/** Deal is pkg/sales Deal; DealView adds what the server derives on read. */
export interface Deal {
  id: string;
  /** version is set on the answers about one deal; an edit sends it back
   *  as base_version (docs/design/crm.md, "Concurrent edits"). */
  version?: string;
  title: string;
  company_id?: string;
  person_ids?: string[];
  primary_person_id?: string;
  person_roles?: Record<string, string[]>;
  pipeline_id?: string;
  stage_id?: string;
  status: DealStatus;
  owner?: string;
  amount?: number;
  currency?: string;
  items?: LineItem[];
  billing?: Billing;
  contract_months?: number;
  probability?: number;
  forecast?: Forecast;
  expected_close?: string;
  deal_type?: string;
  source?: string;
  source_detail?: string;
  form_id?: string;
  submission_id?: string;
  utm?: UTM;
  partner_company_id?: string;
  competitors?: string[];
  labels?: string[];
  next_step?: string;
  next_step_at?: string;
  won_at?: string;
  lost_at?: string;
  lost_reason?: string;
  lost_note?: string;
  stage_history?: StageEntry[];
  fields?: Record<string, unknown>;
  pipedrive_id?: number;
  pipedrive_lead_id?: string;
  created_at?: string;
  created_by?: string;
  updated_at?: string;
}

/** FxUse: the rate a deal's money converted at: fixed at the close (set_on the close day) or the fx table's (set_on the day it was set). */
export interface FxUse {
  currency: string;
  report: string;
  rate?: number;
  set_on?: string;
  fixed?: boolean;
  missing?: boolean;
}

export interface DealView extends Deal {
  pipeline_name?: string;
  /** proposal: a talk proposal, on a pipeline of kind cfp. */
  proposal?: boolean;
  stage_name?: string;
  stage_kind?: StageKind;
  amount_report: number;
  report_currency: string;
  fx_missing?: boolean;
  fx?: FxUse;
  effective_probability: number;
  weighted: number;
  effective_forecast?: Forecast;
  mrr: number;
  arr: number;
  days_in_stage?: number;
  rotting?: boolean;
  age_days?: number;
  next_step_overdue?: boolean;
  next_step_due?: boolean;
  past_expected_close?: boolean;
}

export type ActivityKind = "task" | "call" | "meeting" | "email" | "deadline" | "lunch";

export interface Activity {
  id: string;
  kind: ActivityKind;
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
  location?: string;
  remind_at?: string;
  created_at?: string;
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
  cc?: string[];
  at: string;
  subject?: string;
  body_text?: string;
  file_ids?: string[];
  sent?: boolean;
}

export interface MailThread {
  id: string;
  subject: string;
  participants?: string[];
  deal_id?: string;
  at: string;
  messages: MailMessage[];
  /** owner: whose thread it is; shared: the team reads it. */
  owner?: string;
  shared?: boolean;
  /** private: someone else's private thread, shown without its subject and messages. */
  private?: boolean;
}

export interface CrmFile {
  id: string;
  name: string;
  size: number;
  type?: string;
  by?: string;
  at: string;
  deal_id?: string;
}

export interface Touch {
  id: string;
  at: string;
  kind: string;
  person_id?: string;
  by?: string;
  note?: string;
  url?: string;
}

export interface PersonCampaign {
  campaign_id: string;
  name: string;
  subject: string;
  email: string;
  status: string;
  at: string;
}

export interface TimelineEntry {
  kind: "activity" | "note" | "mail" | "file" | "touch" | "campaign";
  at: string;
  activity?: Activity;
  note?: Note;
  mail?: MailThread;
  file?: CrmFile;
  touch?: Touch;
  campaign?: PersonCampaign;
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
  products: Product[] | null;
}

export interface RecordCounts {
  notes?: number;
  activities?: number;
  open_activities?: number;
  mail?: number;
  files?: number;
}

export interface CrmData {
  config: {
    pipelines: CrmPipeline[];
    fields: FieldDef[];
    layouts: Layout[];
    lists: Lists;
  };
  layouts: Record<string, Layout>;
  report_currency: string;
  deals: DealView[];
  activities: Activity[];
  counts: Record<string, RecordCounts>;
  targets: Record<string, { pipeline_id: string; stage_id?: string }>;
}

export interface Reminder {
  kind: "activity" | "next_step";
  activity_id?: string;
  deal_id?: string;
  deal_title?: string;
  company_id?: string;
  person_ids: string[];
  subject: string;
  what?: string;
  due?: string;
  due_time?: string;
  remind_at?: string;
  overdue: boolean;
  seen: boolean;
}

export interface Notification {
  id: string;
  kind: string;
  at: string;
  subject: string;
  body?: string;
  activity_id?: string;
  deal_id?: string;
  company_id?: string;
  form_id?: string;
  submission_id?: string;
  seen_at?: string;
  mail_error?: string;
}

export interface CrmMailbox {
  id: string;
  email: string;
  name?: string;
  owner: string;
  mine: boolean;
  can_read: boolean;
  can_send: boolean;
  needs_reconsent: boolean;
}

export interface PendingMail {
  pending_id: string;
  status: "pending" | "sent" | "failed" | "cancelled";
  send_at: string;
  error?: string;
}

/** DealInput: the editable fields of a deal; a missing key keeps a value,
 *  an empty string clears it. */
export type DealInput = Partial<Omit<Deal, "id" | "version" | "status" | "stage_history" | "won_at" | "lost_at" | "lost_reason" | "lost_note" | "created_at" | "created_by" | "updated_at" | "probability">> & {
  status?: "lead" | "open";
  /** probability: the owner's own; -1 clears it (the stage's applies). */
  probability?: number;
  /** base_version: the deal's version the edit was made on. */
  base_version?: string;
};

export interface ActivityInput {
  kind?: ActivityKind;
  subject?: string;
  due?: string;
  due_time?: string;
  duration_min?: number;
  owner?: string;
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
  note?: string;
  location?: string;
}

const enc = encodeURIComponent;

function query(q: Record<string, string | undefined>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) {
    if (v) {
      p.set(k, v);
    }
  }
  const s = p.toString();
  return s ? `?${s}` : "";
}

/** uploadFile posts a file as multipart form data (POST /api/files). */
async function uploadFile(file: File, links: { deal_id?: string; company_id?: string; person_ids?: string[] }): Promise<CrmFile> {
  const form = new FormData();
  form.set("file", file);
  if (links.deal_id) form.set("deal_id", links.deal_id);
  if (links.company_id) form.set("company_id", links.company_id);
  for (const p of links.person_ids ?? []) form.append("person_ids", p);
  const res = await fetch("/api/files", {
    method: "POST",
    body: form,
    credentials: "same-origin",
    headers: { Accept: "application/json" },
  });
  const text = await res.text();
  if (!res.ok) {
    const { problemOf } = await import("../api");
    throw problemOf(res.status, res.statusText, text);
  }
  return JSON.parse(text) as CrmFile;
}

export const crmApi = {
  crm: () => request<CrmData>("GET", "/api/crm"),
  deals: (
    q: {
      status?: string;
      pipeline_id?: string;
      company_id?: string;
      person_id?: string;
      q?: string;
    } = {},
  ) => request<DealView[]>("GET", `/api/crm/deals${query(q)}`),
  deal: (id: string) => request<DealView>("GET", `/api/crm/deals/${enc(id)}`),
  /** dealRecord: what a deal's page reads — the deal, its company's other
   *  deals and its open activities. */
  dealRecord: (id: string) => request<{ deal: DealView; related: DealView[]; activities: Activity[] }>("GET", `/api/crm/deals/${enc(id)}/record`),
  createDeal: (body: DealInput) => request<DealView>("POST", "/api/crm/deals", body),
  updateDeal: (id: string, body: DealInput) => request<DealView>("PATCH", `/api/crm/deals/${enc(id)}`, body),
  deleteDeal: (id: string) => request<unknown>("DELETE", `/api/crm/deals/${enc(id)}`),
  moveDeal: (
    id: string,
    body: {
      stage_id: string;
      pipeline_id?: string;
      lost_reason?: string;
      lost_note?: string;
    },
  ) => request<DealView>("POST", `/api/crm/deals/${enc(id)}/move`, body),
  winDeal: (id: string) => request<DealView>("POST", `/api/crm/deals/${enc(id)}/win`),
  loseDeal: (id: string, body: { reason: string; note?: string }) => request<DealView>("POST", `/api/crm/deals/${enc(id)}/lose`, body),
  reopenDeal: (id: string) => request<DealView>("POST", `/api/crm/deals/${enc(id)}/reopen`),
  convertLead: (id: string, body: { pipeline_id?: string; stage_id?: string }) => request<DealView>("POST", `/api/crm/deals/${enc(id)}/convert`, body),
  companyDeal: (companyId: string, body: { person_ids?: string[]; title?: string; owner?: string }) => request<DealView>("POST", `/api/companies/${enc(companyId)}/deal`, body),
  setValues: (entity: string, id: string, fields: Record<string, unknown>, base_version?: string) =>
    request<{ fields: Record<string, unknown>; version?: string }>("PATCH", `/api/crm/values/${enc(entity)}/${enc(id)}`, base_version ? { fields, base_version } : { fields }),
  createField: (entity: string, body: Pick<FieldDef, "label" | "type" | "options" | "required" | "help">) => request<FieldDef>("POST", `/api/crm/fields/${enc(entity)}`, body),
  putLayout: (entity: string, layout: Layout) => request<Layout>("PUT", `/api/crm/layouts/${enc(entity)}`, layout),
  timeline: (q: { deal_id?: string; company_id?: string; person_id?: string }) => request<TimelineEntry[]>("GET", `/api/crm/timeline${query(q)}`),
  reminders: () => request<Reminder[]>("GET", "/api/crm/reminders"),
  notifications: (all = false) => request<{ unseen: number; notifications: Notification[] }>("GET", `/api/crm/notifications${all ? "?all=1" : ""}`),
  seeNotifications: (ids?: string[]) => request<{ seen: number }>("POST", "/api/crm/notifications/seen", ids ? { ids } : {}),
  createActivity: (body: ActivityInput) => request<Activity>("POST", "/api/crm/activities", body),
  updateActivity: (id: string, body: ActivityInput) => request<Activity>("PATCH", `/api/crm/activities/${enc(id)}`, body),
  deleteActivity: (id: string) => request<unknown>("DELETE", `/api/crm/activities/${enc(id)}`),
  completeActivity: (id: string, done: boolean, note?: string) =>
    request<Activity>("POST", `/api/crm/activities/${enc(id)}/complete`, {
      done,
      ...(note ? { note } : {}),
    }),
  activityReminded: (id: string) => request<unknown>("POST", `/api/crm/activities/${enc(id)}/reminded`),
  createNote: (body: { body: string; pinned?: boolean; deal_id?: string; company_id?: string; person_ids?: string[] }) => request<Note>("POST", "/api/crm/notes", body),
  updateNote: (id: string, body: { body?: string; pinned?: boolean }) => request<Note>("PATCH", `/api/crm/notes/${enc(id)}`, body),
  deleteNote: (id: string) => request<unknown>("DELETE", `/api/crm/notes/${enc(id)}`),
  uploadFile,
  deleteFile: (id: string) => request<unknown>("DELETE", `/api/files/${enc(id)}`),
  fileUrl: (id: string, download = false) => `/api/files/${enc(id)}${download ? "?download=1" : ""}`,
  mailboxes: () => request<CrmMailbox[]>("GET", "/api/crm/mail/mailboxes"),
  reconsent: (id: string) => request<{ url: string }>("POST", `/api/crm/mail/mailboxes/${enc(id)}/reconsent`),
  sendMail: (body: { mailbox_id: string; to: string[]; cc?: string[]; subject: string; body_text: string; deal_id?: string }) => request<PendingMail>("POST", "/api/crm/mail/send", body),
  mailStatus: (pendingId: string) => request<PendingMail>("GET", `/api/crm/mail/${enc(pendingId)}`),
  cancelMail: (pendingId: string) => request<PendingMail>("POST", `/api/crm/mail/${enc(pendingId)}/cancel`),
  updateStage: (pipelineId: string, stageId: string, body: { key_fields?: string[] }) => request<CrmStage>("PATCH", `/api/crm/pipelines/${enc(pipelineId)}/stages/${enc(stageId)}`, body),
};
