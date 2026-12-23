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
  | "hidden"
  | "speakers";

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
  /** double_opt_in: absent or null is on; marketing consent then counts
   *  only after the confirmation link. */
  double_opt_in?: boolean | null;
  pipedrive_id?: string;
  created_at?: string;
  created_by?: string;
  /** deadline closes the form (RFC 3339; a call for papers states it in AoE). */
  deadline?: string;
  closed_message?: string;
  review_closed_at?: string;
  review_closed_by?: string;
  decision_mail?: DecisionMail;
  /** confirmation_mail: the mail to whoever sent the form; {name}, {form},
   *  {edit_link} and the field keys are filled in. */
  confirmation_mail?: MailText;
  /** reply_to: where the answers to the form's mails go. */
  reply_to?: string;
  /** source_pipeline_id: a pipeline whose new deals become submissions by themselves. */
  source_pipeline_id?: string;
}

export interface MailText {
  subject?: string;
  body?: string;
}

/** DecisionMail: the mails of a call for papers' decisions; {name}, {talk} and {form} are filled in. */
export interface DecisionMail {
  accept: MailText;
  reject: MailText;
  waitlist: MailText;
}

/** FormView: a form with its address and counts. */
export interface FormView extends Form {
  id: string;
  path: string;
  submissions: number;
  new: number;
  spam: number;
  /** held: submissions that wait for a person to look at them. */
  held: number;
  /** warnings: problems that do not stop the form, such as options a CRM field lacks. */
  warnings?: string[] | null;
  closed?: boolean;
  /** proposals: the deals of the source pipeline that are no submission yet. */
  proposals?: number;
}

/** formBody: the definition alone, as POST and PUT take it (they refuse unknown keys). */
export function formBody(f: Form | FormView): Form {
  const { id: _id, created_at: _c, created_by: _b, review_closed_at: _rc, review_closed_by: _rb, ...rest } = f as FormView;
  const out: Form & Partial<Pick<FormView, "path" | "submissions" | "new" | "spam" | "held" | "warnings" | "closed" | "proposals">> = { ...rest };
  delete out.path;
  delete out.submissions;
  delete out.new;
  delete out.spam;
  delete out.held;
  delete out.warnings;
  delete out.closed;
  delete out.proposals;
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
  abstain?: boolean;
  at: string;
}

export interface ReviewStats {
  count: number;
  average: number | null;
  stdev: number | null;
  median: number | null;
  split: boolean;
  abstained: number;
}

/** SubmissionStatus: held waits for a person to look at it (too fast, a disposable address). */
export type SubmissionStatus = "new" | "processed" | "spam" | "held";

export type Decision = "accepted" | "rejected" | "waitlisted";

export type Confirmation = "confirmed" | "declined";

export type Receipt = "sent" | "waiting" | "failed" | "none";

/** ReceiptView: the form's mail as it would go to a submission that has had none. */
export interface ReceiptView {
  submission_id: string;
  talk: string;
  to?: string;
  speakers_hidden?: boolean;
  subject: string;
  body: string;
  problem?: string;
  last_error?: string;
  /** already_sent_at: the CRM's mail holds this mail to this address on the talk's deal. */
  already_sent_at?: string;
}

/** ProposalItem: what bringing one deal into a form does. */
export interface ProposalItem {
  deal_id: string;
  title: string;
  at?: string;
  action: "create" | "hold" | "skip";
  submission_id?: string;
  missing?: string[];
  suspect?: string[];
  warnings?: string[];
}

export interface ProposalImport {
  dry_run: boolean;
  created: number;
  held: number;
  skipped: number;
  items: ProposalItem[];
}

export interface CoSpeaker {
  name: string;
  email?: string;
  bio?: string;
}

export interface Conflict {
  by: string;
  reason?: string;
  at?: string;
  auto?: boolean;
}

/** SubmissionCreated: what processing the submission created, so marking it spam can undo it. */
export interface SubmissionCreated {
  person?: boolean;
  company?: boolean;
  deal?: boolean;
  touch_id?: string;
  note_id?: string;
  co_speakers?: string[];
  options?: string[];
}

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
  applied_at?: string;
  created?: SubmissionCreated;
  repeat_of?: string;
  edited_at?: string;
  conflicts?: Conflict[];
  decision?: Decision;
  decision_by?: string;
  decision_at?: string;
  decision_sent?: Decision;
  decision_sent_at?: string;
  decision_mail_error?: string;
  /** confirmation: whether the speakers of an accepted talk come. */
  confirmation?: Confirmation;
  /** from_deal: made of a deal; it created nothing. */
  from_deal?: boolean;
  /** receipt: where the form's mail to the sender stands; absent when the form sends none. */
  receipt?: Receipt;
  mailed_at?: string;
  /** mail_marked_by: who recorded by hand that the mail had gone some other way. */
  mail_marked_by?: string;
  mail_error?: string;
  /** speakers_hidden: the answers that tell who sent the talk are left out (a blind review). */
  speakers_hidden?: boolean;
  review_closed?: boolean;
  my_conflict?: Conflict;
  /** excluded: reviews left out of the statistics for a conflict of interest. */
  excluded?: number;
}

export interface UndoItem {
  kind: "deal" | "lead" | "person" | "company" | "touch" | "note";
  id: string;
  name: string;
  remove: boolean;
  why?: string;
}

export interface DecisionMailView {
  submission_id: string;
  decision: Decision;
  to: string[];
  name: string;
  talk: string;
  subject: string;
  body: string;
  problem?: string;
}

export interface DecisionSendResult {
  sent: number;
  failed: number;
  errors?: string[];
}

export interface SubmissionQuery {
  form?: string;
  conference?: string;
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
  setSubmissionStatus: (id: string, status: SubmissionStatus, undo = false) =>
    request<Submission>("POST", `/api/crm/submissions/${enc(id)}/status`, undo ? { status, undo } : { status }),
  submissionUndo: (id: string) => request<{ items: UndoItem[] | null }>("GET", `/api/crm/submissions/${enc(id)}/undo`),
  deleteSubmission: (id: string) => request<unknown>("DELETE", `/api/crm/submissions/${enc(id)}`),
  review: (id: string, score: number, comment: string) => request<Submission>("POST", `/api/crm/submissions/${enc(id)}/review`, { score, comment }),
  abstain: (id: string, comment: string) => request<Submission>("POST", `/api/crm/submissions/${enc(id)}/review`, { abstain: true, comment }),
  declareConflict: (id: string, reason: string) => request<unknown>("POST", `/api/crm/submissions/${enc(id)}/conflict`, { reason }),
  withdrawConflict: (id: string) => request<unknown>("DELETE", `/api/crm/submissions/${enc(id)}/conflict`),
  setDecision: (id: string, decision: Decision | "") => request<Submission>("POST", `/api/crm/submissions/${enc(id)}/decision`, { decision }),
  closeReview: (form: string, closed: boolean) => request<FormView>("POST", `/api/crm/forms/${enc(form)}/review`, { closed }),
  decisionMails: (form: string) => request<DecisionMailView[]>("GET", `/api/crm/forms/${enc(form)}/decisions`),
  sendDecisions: (form: string, ids?: string[]) => request<DecisionSendResult>("POST", `/api/crm/forms/${enc(form)}/decisions/send`, ids && ids.length ? { ids } : {}),
  setConfirmation: (id: string, confirmation: Confirmation | "") => request<Submission>("POST", `/api/crm/submissions/${enc(id)}/confirmation`, { confirmation }),
  receipts: (form: string) => request<ReceiptView[]>("GET", `/api/crm/forms/${enc(form)}/receipts`),
  sendReceipts: (form: string, ids: string[]) => request<{ queued: number; skipped: number }>("POST", `/api/crm/forms/${enc(form)}/receipts/send`, { ids }),
  markReceipts: (form: string, b: { ids: string[]; date?: string; undo?: boolean }) => request<{ marked: number; skipped: number }>("POST", `/api/crm/forms/${enc(form)}/receipts/mark`, b),
  importProposals: (form: string, b: { pipeline_id?: string; deal_ids?: string[]; dry_run?: boolean }) => request<ProposalImport>("POST", `/api/crm/forms/${enc(form)}/import-deals`, b),
  promoteWaitlist: (form: string) => request<Submission>("POST", `/api/crm/forms/${enc(form)}/waitlist/promote`, {}),

  deal: (id: string) => request<ShortlistDeal>("GET", `/api/crm/deals/${enc(id)}`),
  deals: (q: { q?: string; company_id?: string; pipeline_id?: string; status?: string; limit?: number }) => request<DealOption[]>("GET", `/api/crm/deals${qs(q)}`),
  moveDeal: (id: string, stage_id: string, pipeline_id?: string) => request<ShortlistDeal>("POST", `/api/crm/deals/${enc(id)}/move`, { stage_id, pipeline_id }),
};
