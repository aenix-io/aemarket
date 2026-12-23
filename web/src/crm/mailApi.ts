// The typed client of the CRM mail routes: mailboxes, threads and sending
// with undo (docs/design/crm.md, "REST").

import { request } from "../api";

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

// ---- mail ----

export interface MailboxSync {
  mailbox_id: string;
  synced_at?: string;
  error?: string;
  /** backfill: the messages of the first read, until it is finished. */
  backfill?: { done: number; total: number; started_at: string };
}

export interface MailboxView {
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
  /** share_threads: the threads synced from now on are shared with the team (else private to the owner). */
  share_threads: boolean;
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
  /** owner: whose thread it is; shared: the team reads it, else only its owner and admins. */
  owner?: string;
  shared: boolean;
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

export interface ThreadMessage {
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

export interface ThreadDetail {
  id: string;
  subject: string;
  participants?: string[];
  deal_id?: string;
  company_id?: string;
  person_ids?: string[];
  at: string;
  messages: ThreadMessage[];
  mailbox_id?: string;
  owner?: string;
  shared?: boolean;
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

export interface PendingSend {
  pending_id: string;
  status: "pending" | "sent" | "failed" | "cancelled";
  send_at: string;
  thread_id?: string;
  error?: string;
}

export const mailApi = {
  mailboxes: () => request<MailboxView[]>("GET", "/api/crm/mail/mailboxes"),
  connectMailbox: (email: string) => request<{ url: string }>("POST", "/api/mailboxes/connect", { email }),
  reconsent: (id: string) => request<{ url: string }>("POST", `/api/crm/mail/mailboxes/${enc(id)}/reconsent`),
  syncMail: () => request<MailboxView[]>("POST", "/api/crm/mail/sync"),
  threads: (q: ThreadQuery) => request<ThreadPage>("GET", `/api/crm/mail/threads${qs({ ...q })}`),
  thread: (id: string) => request<ThreadDetail>("GET", `/api/crm/mail/threads/${enc(id)}`),
  linkThread: (id: string, deal_id: string) => request<ThreadDetail>("PATCH", `/api/crm/mail/threads/${enc(id)}`, { deal_id }),
  shareThread: (id: string, shared: boolean) => request<ThreadDetail>("PATCH", `/api/crm/mail/threads/${enc(id)}`, { shared }),
  /** shareByDefault: whether the threads synced from a mailbox from now on are shared with the team. */
  shareByDefault: (id: string, share: boolean) => request<unknown>("PATCH", `/api/mailboxes/${enc(id)}`, { share_threads: share }),
  sendMail: (m: MailSendInput) => request<PendingSend>("POST", "/api/crm/mail/send", m),
  pendingMail: (id: string) => request<PendingSend>("GET", `/api/crm/mail/${enc(id)}`),
  cancelMail: (id: string) => request<PendingSend>("POST", `/api/crm/mail/${enc(id)}/cancel`),

};
