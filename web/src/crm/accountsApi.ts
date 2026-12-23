// The typed client of the CRM routes the Companies, People and Settings
// screens call (the tasks and dashboards client is api.ts).
// screens call. Errors are SalesErrors whose detail a toast shows.

import { problemOf, request, SalesError } from "../api";
import type { FieldDef, Layout, Option } from "../ui/types";
import type { AccountDetail, AccountRow, Activity, CRMConfigView, CRMMailbox, CRMSettings, CRMTarget, ContactDetail, ContactRow, DealView, FileRec, Lists, Note, Page, Pipeline, Stage, StoredView, TimelineEntry } from "./types";

const enc = encodeURIComponent;

/** ListParams: the filters of GET /api/crm/companies and /people; arrays go
 *  comma-separated, field.<key> filters custom fields. */
export type ListParams = Record<string, string | number | boolean | string[] | undefined>;

export function listQuery(p: ListParams): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(p)) {
    if (v === undefined || v === "" || (Array.isArray(v) && v.length === 0)) {
      continue;
    }
    q.set(k, Array.isArray(v) ? v.join(",") : typeof v === "boolean" ? (v ? "1" : "0") : String(v));
  }
  const s = q.toString();
  return s ? `?${s}` : "";
}

/** PAGE: rows per request when a screen loads a whole list. */
export const PAGE = 5000;

/** loadAll reads every page of a list, in order: the first page says how
 *  many there are, and the rest are asked for at once. */
export async function loadAll<T>(fetchPage: (offset: number, limit: number) => Promise<Page<T>>, limit = PAGE): Promise<T[]> {
  const first = await fetchPage(0, limit);
  const offsets: number[] = [];
  for (let offset = limit; offset < first.total; offset += limit) {
    offsets.push(offset);
  }
  const rest = await Promise.all(offsets.map((offset) => fetchPage(offset, limit)));
  return [...first.items, ...rest.flatMap((p) => p.items)];
}

export interface StageInput {
  id?: string;
  name?: string;
  probability?: number;
  rotting_days?: number;
  kind?: string;
}

export interface PipelineInput {
  name?: string;
  order?: number;
  archived?: boolean;
  stages?: StageInput[];
  kind?: "sales" | "cfp";
}

export interface FieldInput {
  label?: string;
  type?: string;
  options?: Option[];
  required?: boolean;
  help?: string;
  archived?: boolean;
}

export interface BulkInput {
  ids: string[];
  owner?: string;
  segment?: string;
  tier?: number;
  add_tags?: string[];
  remove_tags?: string[];
}

export interface ActivityInput {
  kind: string;
  subject: string;
  due?: string;
  due_time?: string;
  duration_min?: number;
  owner?: string;
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
  note?: string;
}

export interface NoteInput {
  body?: string;
  pinned?: boolean;
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
}

export interface DealInput {
  title: string;
  company_id?: string;
  person_ids?: string[];
  primary_person_id?: string;
  status?: string;
  pipeline_id?: string;
  stage_id?: string;
  owner?: string;
}

/** upload posts a file as multipart form data to POST /api/files. */
async function upload(file: File, links: { company_id?: string; deal_id?: string; person_ids?: string[] }): Promise<FileRec> {
  const form = new FormData();
  form.append("file", file);
  if (links.company_id) {
    form.append("company_id", links.company_id);
  }
  if (links.deal_id) {
    form.append("deal_id", links.deal_id);
  }
  for (const p of links.person_ids ?? []) {
    form.append("person_ids", p);
  }
  let res: Response;
  try {
    res = await fetch("/api/files", {
      method: "POST",
      body: form,
      credentials: "same-origin",
      headers: { Accept: "application/json" },
    });
  } catch (e) {
    throw new SalesError(0, "Network error", e instanceof Error ? e.message : "The server did not answer.", "network");
  }
  const text = await res.text();
  if (!res.ok) {
    throw problemOf(res.status, res.statusText, text);
  }
  return JSON.parse(text) as FileRec;
}

/** ErasureResult: what an erasure removed, by kind. */
export type ErasureResult = Record<string, number | string>;

export const crmApi = {
  config: () => request<CRMConfigView>("GET", "/api/crm/config"),
  companies: (p: ListParams) => request<Page<AccountRow>>("GET", `/api/crm/companies${listQuery(p)}`),
  company: (id: string) => request<AccountDetail>("GET", `/api/crm/companies/${enc(id)}`),
  people: (p: ListParams) => request<Page<ContactRow>>("GET", `/api/crm/people${listQuery(p)}`),
  person: (id: string) => request<ContactDetail>("GET", `/api/crm/people/${enc(id)}`),
  bulkCompanies: (b: BulkInput) => request<{ changed: number }>("POST", "/api/crm/companies/bulk", b),
  bulkPeople: (b: BulkInput) => request<{ changed: number }>("POST", "/api/crm/people/bulk", b),
  createCompany: (body: Record<string, unknown>) => request<{ id: string }>("POST", "/api/companies", body),
  createPerson: (body: Record<string, unknown>) => request<{ id: string }>("POST", "/api/people", body),
  updateCompany: (id: string, body: Record<string, unknown>) => request<unknown>("PATCH", `/api/companies/${enc(id)}`, body),
  updatePerson: (id: string, body: Record<string, unknown>) => request<unknown>("PATCH", `/api/people/${enc(id)}`, body),
  /** personExportUrl: the address of a person's data export (a zip). */
  personExportUrl: (id: string) => `/api/people/${enc(id)}/export`,
  erasePerson: (id: string, reason: string) => request<ErasureResult>("POST", `/api/people/${enc(id)}/erase`, { reason, confirm: true }),
  setValues: (entity: string, id: string, fields: Record<string, unknown>, base_version?: string) =>
    request<{ fields: Record<string, unknown>; version?: string }>("PATCH", `/api/crm/values/${enc(entity)}/${enc(id)}`, base_version ? { fields, base_version } : { fields }),

  views: (entity: string) => request<StoredView[]>("GET", `/api/crm/views/${enc(entity)}`).then((v) => v ?? []),
  putViews: (entity: string, views: StoredView[]) => request<StoredView[]>("PUT", `/api/crm/views/${enc(entity)}`, { views }),

  timeline: (q: { company_id?: string; person_id?: string; deal_id?: string }) => request<TimelineEntry[]>("GET", `/api/crm/timeline${listQuery(q)}`).then((t) => t ?? []),
  createNote: (b: NoteInput) => request<Note>("POST", "/api/crm/notes", b),
  updateNote: (id: string, b: NoteInput) => request<Note>("PATCH", `/api/crm/notes/${enc(id)}`, b),
  deleteNote: (id: string) => request<unknown>("DELETE", `/api/crm/notes/${enc(id)}`),
  createActivity: (b: ActivityInput) => request<Activity>("POST", "/api/crm/activities", b),
  completeActivity: (id: string, done: boolean) =>
    request<Activity>("POST", `/api/crm/activities/${enc(id)}/complete`, {
      done,
    }),
  deleteActivity: (id: string) => request<unknown>("DELETE", `/api/crm/activities/${enc(id)}`),
  uploadFile: upload,
  deleteFile: (id: string) => request<unknown>("DELETE", `/api/files/${enc(id)}`),
  createDeal: (b: DealInput) => request<DealView>("POST", "/api/crm/deals", b),

  createField: (entity: string, b: FieldInput) => request<FieldDef>("POST", `/api/crm/fields/${enc(entity)}`, b),
  updateField: (entity: string, key: string, b: FieldInput) => request<FieldDef>("PATCH", `/api/crm/fields/${enc(entity)}/${enc(key)}`, b),
  deleteField: (entity: string, key: string) => request<unknown>("DELETE", `/api/crm/fields/${enc(entity)}/${enc(key)}`),
  putLayout: (entity: string, l: Layout) => request<Layout>("PUT", `/api/crm/layouts/${enc(entity)}`, l),

  createPipeline: (b: PipelineInput) => request<Pipeline>("POST", "/api/crm/pipelines", b),
  updatePipeline: (id: string, b: PipelineInput) => request<Pipeline>("PATCH", `/api/crm/pipelines/${enc(id)}`, b),
  deletePipeline: (id: string) => request<unknown>("DELETE", `/api/crm/pipelines/${enc(id)}`),
  updateStage: (pipeline: string, stage: string, b: StageInput) => request<Stage>("PATCH", `/api/crm/pipelines/${enc(pipeline)}/stages/${enc(stage)}`, b),
  putLists: (l: Lists) => request<Lists>("PUT", "/api/crm/lists", l),
  putTargets: (t: Record<string, CRMTarget>) => request<Record<string, CRMTarget>>("PUT", "/api/crm/targets", t),
  putSettings: (s: CRMSettings) => request<CRMSettings>("PUT", "/api/crm/settings", s),
  sendMail: (b: { mailbox_id: string; to: string[]; subject: string; body_text: string; deal_id?: string }) => request<{ pending_id: string }>("POST", "/api/crm/mail/send", b),
  mailboxes: () => request<CRMMailbox[]>("GET", "/api/crm/mail/mailboxes").then((m) => m ?? []),
  importPipedriveLabels: () => request<{ companies: number; people: number }>("POST", "/api/crm/labels/import-pipedrive"),
};
