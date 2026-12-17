// The typed client of the email campaign routes: campaigns, senders,
// suppressions and deliverability (docs/design/crm.md, "REST").

import { request } from "../api";
import type { Suppression } from "./types";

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
  /** unknown: messages that were being sent when the server stopped; never sent again. */
  unknown?: number;
  clicked: number;
  replied: number;
}

export interface Campaign {
  id: string;
  name: string;
  sender_id: string;
  subject: string;
  preheader?: string;
  /** language: what the campaign is written in (en, de, ru); the footer
   *  and the unsubscribe page follow it. Empty is English. */
  language?: string;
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
  language?: string;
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
  /** hint: for administrators, the server setting that fixes the issue. */
  hint?: string;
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

export const campaignsApi = {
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
};
