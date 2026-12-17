// The typed client of the forms, submissions and CFP review routes
// (docs/design/crm.md, "REST"), and the deal calls the review and the
// mail screen pick and move deals with.

import { request } from "../api";
import type { Option } from "../ui";
import type { CRMConfigView } from "./types";

const enc = encodeURIComponent;

function qs(params: Record<string, string | number | boolean | undefined>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== "" && v !== false) {
      p.set(k, v === true ? "1" : String(v));
    }
  }
  const s = p.toString();
  return s ? `?${s}` : "";
}

// ---- forms ----

/** FormFieldType: the custom field types without the record pickers, plus consent and hidden. */
export type FormFieldType =
  | "text"
  | "textarea"
  | "number"
  | "money"
  | "percent"
  | "date"
  | "select"
  | "multiselect"
  | "checkbox"
  | "url"
  | "email"
  | "phone"
  | "consent"
  | "hidden";

export interface FormField {
  key: string;
  label: string;
  type: FormFieldType;
  required?: boolean;
  options?: Option[];
  placeholder?: string;
  help?: string;
  maps_to?: string;
  default?: string;
}

export type TargetKind = "lead" | "deal" | "none";

export interface FormTarget {
  kind: TargetKind;
  pipeline_id?: string;
  stage_id?: string;
  source?: string;
  deal_type?: string;
  title_template?: string;
  owner?: string;
  segment?: string;
}

/** Form: the stored definition (pkg/sales Form). */
export interface Form {
  id?: string;
  slug: string;
  title: string;
  description?: string;
  language?: string;
  fields: FormField[];
  submit_label?: string;
  target: FormTarget;
  redirect_url?: string;
  thank_you?: string;
  notify?: string[];
  allowed_origins?: string[];
  active: boolean;
  review?: boolean;
  /** reviewers: the logins that score this call for papers; one with the
   *  reviewer role sees only the forms naming them, with speakers hidden. */
  reviewers?: string[];
  marketing?: boolean;
  pipedrive_id?: string;
  created_at?: string;
  created_by?: string;
}

/** FormView: a form with its address and counts. */
export interface FormView extends Form {
  id: string;
  path: string;
  submissions: number;
  new: number;
  spam: number;
}

/** formBody: the definition alone, as POST and PUT take it (they refuse unknown keys). */
export function formBody(f: Form | FormView): Form {
  const { id: _id, created_at: _c, created_by: _b, ...rest } = f as FormView;
  const out: Form & Partial<Pick<FormView, "path" | "submissions" | "new" | "spam">> = { ...rest };
  delete out.path;
  delete out.submissions;
  delete out.new;
  delete out.spam;
  return out;
}

export interface SubmissionUTM {
  source?: string;
  medium?: string;
  campaign?: string;
  term?: string;
  content?: string;
}

export interface Review {
  by: string;
  score: number;
  comment?: string;
  at: string;
}

export interface ReviewStats {
  count: number;
  average: number | null;
  stdev: number | null;
  median: number | null;
  split: boolean;
}

export type SubmissionStatus = "new" | "processed" | "spam";

export interface Submission {
  id: string;
  form_id: string;
  at: string;
  answers: Record<string, unknown>;
  utm?: SubmissionUTM;
  page?: string;
  referrer?: string;
  status: SubmissionStatus;
  person_id?: string;
  company_id?: string;
  deal_id?: string;
  reviews?: Review[];
  origin?: string;
  spam_reason?: string;
  note?: string;
  form_slug?: string;
  form_title?: string;
  my_review: Review | null;
  stats: ReviewStats;
  blind: boolean;
  reviewing: boolean;
  person?: string;
  company?: string;
  deal?: string;
}

export interface SubmissionQuery {
  form?: string;
  status?: SubmissionStatus | "";
  q?: string;
  since?: string;
  sort?: "new" | "score";
  limit?: number;
}

// ---- deals (the CFP shortlist moves a submission's deal) ----

export interface ShortlistDeal {
  id: string;
  title: string;
  pipeline_id?: string;
  stage_id?: string;
  stage_name?: string;
  status: string;
}

export interface DealOption {
  id: string;
  title: string;
  company_id?: string;
  stage_name?: string;
  pipeline_name?: string;
  status: string;
}

export const formsApi = {
  config: () => request<CRMConfigView>("GET", "/api/crm/config"),

  forms: () => request<FormView[]>("GET", "/api/crm/forms"),
  form: (ref: string) => request<FormView>("GET", `/api/crm/forms/${enc(ref)}`),
  createForm: (f: Form) => request<FormView>("POST", "/api/crm/forms", formBody(f)),
  saveForm: (id: string, f: Form) => request<FormView>("PUT", `/api/crm/forms/${enc(id)}`, formBody(f)),
  deleteForm: (id: string) => request<unknown>("DELETE", `/api/crm/forms/${enc(id)}`),
  previewForm: (f: Form) => request<{ html: string }>("POST", "/api/crm/forms/preview", formBody(f)),

  submissions: (q: SubmissionQuery) => request<Submission[]>("GET", `/api/crm/submissions${qs({ ...q })}`),
  submission: (id: string) => request<Submission>("GET", `/api/crm/submissions/${enc(id)}`),
  setSubmissionStatus: (id: string, status: SubmissionStatus) => request<Submission>("POST", `/api/crm/submissions/${enc(id)}/status`, { status }),
  review: (id: string, score: number, comment: string) => request<Submission>("POST", `/api/crm/submissions/${enc(id)}/review`, { score, comment }),

  deal: (id: string) => request<ShortlistDeal>("GET", `/api/crm/deals/${enc(id)}`),
  deals: (q: { q?: string; company_id?: string; status?: string; limit?: number }) => request<DealOption[]>("GET", `/api/crm/deals${qs(q)}`),
  moveDeal: (id: string, stage_id: string, pipeline_id?: string) => request<ShortlistDeal>("POST", `/api/crm/deals/${enc(id)}/move`, { stage_id, pipeline_id }),
};
