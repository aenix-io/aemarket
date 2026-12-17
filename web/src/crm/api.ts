// Typed clients for the CRM routes (docs/design/crm.md, "REST"). Screens
// read the CRM through these small calls, never through /api/state.

import { request } from "../api";
import type { FieldDef, Option } from "../ui";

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

// ---- configuration ----

export interface Stage {
  id: string;
  name: string;
  probability?: number;
  rotting_days?: number;
  kind?: "open" | "won" | "lost" | "";
}

export interface Pipeline {
  id: string;
  name: string;
  order?: number;
  archived?: boolean;
  stages: Stage[];
}

export interface Lists {
  lost_reasons: string[];
  deal_types: string[];
  sources: string[];
  products: { name: string; price?: number; currency?: string; billing?: string }[];
}

export interface CRMConfig {
  pipelines: Pipeline[] | null;
  fields: FieldDef[] | null;
  lists: Lists;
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

export interface UTM {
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
  utm?: UTM;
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

export interface DealView {
  id: string;
  title: string;
  pipeline_id?: string;
  stage_id?: string;
  stage_name?: string;
  status: string;
}

// ---- campaigns ----

export type BlockType = "heading" | "text" | "image" | "button" | "columns" | "quote" | "divider" | "spacer";

export interface Block {
  type: BlockType;
  text?: string;
  level?: number;
  url?: string;
  alt?: string;
  width?: number;
  link?: string;
  label?: string;
  columns?: Block[][];
  cite?: string;
  height?: number;
}

export interface Audience {
  segments?: string[];
  tags?: string[];
  person_ids?: string[];
  form_ids?: string[];
  require_consent?: boolean;
}

export type CampaignStatus = "draft" | "test" | "scheduled" | "sending" | "sent" | "cancelled";

export interface CampaignStats {
  recipients: number;
  queued: number;
  sent: number;
  delivered: number;
  bounced_hard: number;
  bounced_soft: number;
  complained: number;
  unsubscribed: number;
  failed: number;
  clicked: number;
  replied: number;
}

export interface Campaign {
  id: string;
  name: string;
  sender_id: string;
  subject: string;
  preheader?: string;
  blocks: Block[] | null;
  audience: Audience;
  scheduled_at?: string;
  status: CampaignStatus;
  stats: CampaignStats;
  sent_at?: string;
  created_at?: string;
  created_by?: string;
  updated_at?: string;
  sender_name?: string;
}

export interface CampaignInput {
  name?: string;
  sender_id?: string;
  subject?: string;
  preheader?: string;
  blocks?: Block[];
  audience?: Audience;
}

export interface Sender {
  id: string;
  from_name: string;
  from_email: string;
  reply_to?: string;
  postal_address: string;
}

export interface Suppression {
  email: string;
  reason: string;
  at: string;
  source?: string;
}

export type SkipReason = "excluded" | "alumni" | "no_email" | "invalid_email" | "suppressed" | "no_consent" | "duplicate";

export interface AudiencePreview {
  total: number;
  recipients: { person_id: string; name: string; email: string; company_id?: string }[];
  skipped: { person_id: string; name?: string; email?: string; reason: SkipReason; detail?: string }[];
  skipped_by: Partial<Record<SkipReason, number>>;
  providers: Record<string, number>;
  days: number[];
}

export interface CampaignPreview {
  from: string;
  reply_to?: string;
  subject: string;
  preheader?: string;
  html: string;
  text: string;
}

export interface LintIssue {
  code: string;
  severity: "error" | "warning" | "info";
  message: string;
}

export interface CampaignCheck {
  issues: LintIssue[];
  blocking: boolean;
}

export interface Recipient {
  person_id?: string;
  email: string;
  status: string;
  at?: string;
  clicked?: boolean;
  replied?: boolean;
  error?: string;
  provider?: string;
  event_at?: string;
}

export interface TestSendResult {
  email: string;
  message_id?: string;
  error?: string;
}

export interface DnsRecord {
  type: string;
  name: string;
  value: string;
}

export interface DnsCheck {
  id: string;
  title: string;
  status: "ok" | "warn" | "fail";
  explanation: string;
  record?: DnsRecord;
  found?: DnsRecord;
}

export interface RampSettings {
  start: number;
  growth: number;
  max_bounce_rate: number;
  max_complaint_rate: number;
  max?: number;
}

export interface DaySend {
  day: string;
  sent: number;
  bounced: number;
  complained: number;
}

export interface Deliverability {
  sending_domain: string;
  main_domain: string;
  checked_at: string;
  blocking: boolean;
  checks: DnsCheck[];
  allowance: number;
  sent_today: number;
  history: DaySend[] | null;
  suppressed: number;
  relay: boolean;
  bounce_hook: boolean;
  ramp: RampSettings;
}

// ---- mail ----

export interface MailboxSync {
  mailbox_id: string;
  history_id?: string;
  last_sync?: string;
  error?: string;
}

export interface CrmMailbox {
  id: string;
  email: string;
  name?: string;
  owner: string;
  mine: boolean;
  scopes: string[];
  can_read: boolean;
  can_send: boolean;
  needs_reconsent: boolean;
  sync: MailboxSync;
}

export interface ThreadBrief {
  id: string;
  subject: string;
  participants: string[];
  at: string;
  messages: number;
  from?: string;
  excerpt?: string;
  sent?: boolean;
  attachments: number;
  deal_id?: string;
  deal?: string;
  company_id?: string;
  company?: string;
  person_ids: string[];
  people: string[];
  mailbox_id?: string;
}

export interface ThreadPage {
  total: number;
  threads: ThreadBrief[];
}

export interface ThreadQuery {
  q?: string;
  deal_id?: string;
  company_id?: string;
  person_id?: string;
  mailbox_id?: string;
  mine?: boolean;
  link?: "" | "linked" | "unlinked";
  offset?: number;
  limit?: number;
}

export interface MailMessage {
  from: string;
  to?: string[];
  cc?: string[];
  at: string;
  subject?: string;
  body_html?: string;
  body_text?: string;
  file_ids?: string[];
  sent?: boolean;
  message_id?: string;
}

export interface MailThread {
  id: string;
  subject: string;
  participants?: string[];
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
  at: string;
  messages: MailMessage[];
  mailbox_id?: string;
  /** files: the attachments of the thread's messages (GET thread only). */
  files?: FileMeta[];
  /** deal, company, people: names of the linked records, in the order of
   *  the ids (GET thread only). */
  deal?: string;
  company?: string;
  people?: string[];
}

export interface FileMeta {
  id: string;
  name: string;
  size: number;
  type?: string;
  inline?: boolean;
}

export interface MailSendInput {
  mailbox_id: string;
  to: string[];
  cc?: string[];
  subject?: string;
  body_html?: string;
  body_text?: string;
  thread_id?: string;
  in_reply_to?: string;
  deal_id?: string;
}

export interface PendingMail {
  pending_id: string;
  status: "pending" | "sent" | "failed" | "cancelled";
  send_at: string;
  thread_id?: string;
  error?: string;
}

export interface DealOption {
  id: string;
  title: string;
  company_id?: string;
  stage_name?: string;
  pipeline_name?: string;
  status: string;
}

export const crmApi = {
  config: () => request<CRMConfig>("GET", "/api/crm/config"),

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

  deal: (id: string) => request<DealView>("GET", `/api/crm/deals/${enc(id)}`),
  deals: (q: { q?: string; company_id?: string; status?: string; limit?: number }) => request<DealOption[]>("GET", `/api/crm/deals${qs(q)}`),
  moveDeal: (id: string, stage_id: string, pipeline_id?: string) => request<DealView>("POST", `/api/crm/deals/${enc(id)}/move`, { stage_id, pipeline_id }),

  campaigns: () => request<Campaign[]>("GET", "/api/crm/campaigns"),
  campaign: (id: string) => request<Campaign>("GET", `/api/crm/campaigns/${enc(id)}`),
  createCampaign: (in_: CampaignInput) => request<Campaign>("POST", "/api/crm/campaigns", in_),
  updateCampaign: (id: string, in_: CampaignInput) => request<Campaign>("PATCH", `/api/crm/campaigns/${enc(id)}`, in_),
  deleteCampaign: (id: string) => request<unknown>("DELETE", `/api/crm/campaigns/${enc(id)}`),
  setBlocks: (id: string, blocks: Block[], subject?: string, preheader?: string) =>
    request<CampaignPreview>("PUT", `/api/crm/campaigns/${enc(id)}/blocks`, { blocks, subject, preheader }),
  campaignPreview: (id: string) => request<CampaignPreview>("GET", `/api/crm/campaigns/${enc(id)}/preview`),
  campaignAudience: (id: string) => request<AudiencePreview>("GET", `/api/crm/campaigns/${enc(id)}/audience`),
  previewAudience: (a: Audience) => request<AudiencePreview>("POST", "/api/crm/campaigns/audience", a),
  lint: (id: string) => request<CampaignCheck>("GET", `/api/crm/campaigns/${enc(id)}/lint`),
  testSend: (id: string, to: string[]) => request<TestSendResult[]>("POST", `/api/crm/campaigns/${enc(id)}/test`, { to }),
  schedule: (id: string, at?: string) => request<Campaign>("POST", `/api/crm/campaigns/${enc(id)}/schedule`, at ? { at } : {}),
  cancel: (id: string) => request<Campaign>("POST", `/api/crm/campaigns/${enc(id)}/cancel`),
  recipients: (id: string, q: { status?: string; offset?: number; limit?: number }) =>
    request<{ total: number; recipients: Recipient[] }>("GET", `/api/crm/campaigns/${enc(id)}/recipients${qs(q)}`),

  senders: () => request<Sender[]>("GET", "/api/crm/senders"),
  putSender: (s: Sender) => (s.id ? request<Sender>("PUT", `/api/crm/senders/${enc(s.id)}`, s) : request<Sender>("POST", "/api/crm/senders", s)),
  deleteSender: (id: string) => request<unknown>("DELETE", `/api/crm/senders/${enc(id)}`),
  suppressions: () => request<Suppression[]>("GET", "/api/crm/suppressions"),
  suppress: (email: string) => request<Suppression>("POST", "/api/crm/suppressions", { email }),
  unsuppress: (email: string) => request<unknown>("DELETE", `/api/crm/suppressions/${enc(email)}`),
  deliverability: (refresh = false) => request<Deliverability>("GET", `/api/crm/deliverability${refresh ? "?refresh=1" : ""}`),

  mailboxes: () => request<CrmMailbox[]>("GET", "/api/crm/mail/mailboxes"),
  connectMailbox: (email: string) => request<{ url: string }>("POST", "/api/mailboxes/connect", { email }),
  reconsent: (id: string) => request<{ url: string }>("POST", `/api/crm/mail/mailboxes/${enc(id)}/reconsent`),
  syncMail: () => request<CrmMailbox[]>("POST", "/api/crm/mail/sync"),
  threads: (q: ThreadQuery) => request<ThreadPage>("GET", `/api/crm/mail/threads${qs({ ...q })}`),
  thread: (id: string) => request<MailThread>("GET", `/api/crm/mail/threads/${enc(id)}`),
  linkThread: (id: string, deal_id: string) => request<MailThread>("PATCH", `/api/crm/mail/threads/${enc(id)}`, { deal_id }),
  sendMail: (m: MailSendInput) => request<PendingMail>("POST", "/api/crm/mail/send", m),
  pendingMail: (id: string) => request<PendingMail>("GET", `/api/crm/mail/${enc(id)}`),
  cancelMail: (id: string) => request<PendingMail>("POST", `/api/crm/mail/${enc(id)}/cancel`),
};
