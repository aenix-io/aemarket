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
  /** require_consent: absent is true on the server. */
  require_consent?: boolean;
  /** legitimate_interest: also people whose legal basis is a business
   *  relationship; only admins may set it. */
  legitimate_interest?: boolean;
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
  click_tracking?: boolean;
  seeds?: SeedResult[];
}

export interface SeedResult {
  email: string;
  message_id?: string;
  sent_at?: string;
  status: "sent" | "delivered" | "bounced_hard" | "bounced_soft" | "complained" | "failed" | string;
  event_at?: string;
  error?: string;
  clicked?: boolean;
}

export interface CampaignInput {
  name?: string;
  sender_id?: string;
  subject?: string;
  preheader?: string;
  language?: string;
  blocks?: Block[];
  audience?: Audience;
  click_tracking?: boolean;
}

export interface Sender {
  id: string;
  from_name: string;
  from_email: string;
  reply_to?: string;
  postal_address: string;
}

export type SkipReason = "excluded" | "alumni" | "no_email" | "invalid_email" | "suppressed" | "no_consent" | "no_legal_basis" | "duplicate";

export interface AudiencePreview {
  total: number;
  recipients: { person_id: string; name: string; email: string; company_id?: string; basis?: "consent" | "legitimate_interest" | "service" }[];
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
  /** blocking_checks: how many checks block sending (status fail). */
  blocking_checks?: number;
  hold?: SendingHold;
  settings?: CampaignSettings;
}

export interface HoldWindow {
  sent: number;
  bounced: number;
  complained: number;
  bounce_rate: number;
  complaint_rate: number;
}

/** SendingHold: whether the sender loop holds every campaign because the
 *  bounce or complaint rate passed its limit. */
export interface SendingHold {
  held: boolean;
  held_at?: string;
  reason?: string;
  warn?: boolean;
  warn_reason?: string;
  resumed_at?: string;
  resumed_by?: string;
  window?: HoldWindow;
}

export interface HoldSettings {
  window_sends?: number;
  warn_bounce_rate?: number;
  hold_bounce_rate?: number;
  warn_complaint_rate?: number;
  hold_complaint_rate?: number;
}

/** CampaignSettings: the campaigns part of the settings (sales.yaml). */
export interface CampaignSettings {
  sending_domain: string;
  main_domain: string;
  return_path_domain?: string;
  dkim_selectors?: string[] | null;
  relay_spf_include?: string;
  unsubscribe_base_url?: string;
  unsubscribe_mailbox?: string;
  ramp: RampSettings;
  provider_per_hour?: Record<string, number> | null;
  engaged_days: number;
  click_tracking: boolean;
  click_tracking_host?: string;
  postal_address?: string;
  privacy_url?: string;
  sequence_footer?: boolean | null;
  sequence_opt_out_line?: string;
  hold?: HoldSettings;
  soft_bounce_limit?: number;
  seed_addresses?: string[] | null;
  state?: Record<string, string>;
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
  /** unsuppress: takes an address off the list; the entry stays as history
   *  with who removed it, when and why. */
  unsuppress: (email: string, reason: string) => request<unknown>("DELETE", `/api/crm/suppressions/${enc(email)}`, { reason, confirm: true }),
  deliverability: (refresh = false) => request<Deliverability>("GET", `/api/crm/deliverability${refresh ? "?refresh=1" : ""}`),
  resumeSending: (reason: string) => request<Deliverability>("POST", "/api/crm/deliverability/resume", { reason }),
  seedTest: (id: string) => request<{ seeds: SeedResult[] }>("POST", `/api/crm/campaigns/${enc(id)}/seed-test`),
  saveCampaignSettings: (campaigns: CampaignSettings) => request<unknown>("PATCH", "/api/settings", { campaigns }),
};
