// Drafts of the Mail screen kept in the browser: what the user typed
// survives a reload, a lost connection or a server restart, and is
// removed only when the server confirms the email went (or the user
// discards it).

const PREFIX = "aemarket:mail-draft:";

export interface StoredDraft {
  from: string;
  to: string;
  cc: string;
  subject: string;
  body: string;
}

function storage(): Storage | null {
  try {
    return typeof window !== "undefined" ? window.localStorage : null;
  } catch {
    return null;
  }
}

/** loadDraft: the draft kept under the key, if any has text. */
export function loadDraft(key: string): StoredDraft | null {
  const s = storage();
  const raw = s?.getItem(PREFIX + key);
  if (!raw) {
    return null;
  }
  try {
    const d = JSON.parse(raw) as Partial<StoredDraft>;
    if (typeof d !== "object" || d === null) {
      return null;
    }
    return { from: d.from ?? "", to: d.to ?? "", cc: d.cc ?? "", subject: d.subject ?? "", body: d.body ?? "" };
  } catch {
    return null;
  }
}

/** saveDraft keeps a draft; one with no body and no subject is removed. */
export function saveDraft(key: string, d: StoredDraft): void {
  const s = storage();
  if (!s) {
    return;
  }
  try {
    if (!d.body.trim() && !d.subject.trim()) {
      s.removeItem(PREFIX + key);
      return;
    }
    s.setItem(PREFIX + key, JSON.stringify(d));
  } catch {
    // a full or blocked storage: the draft lives in the page only
  }
}

/** clearDraft forgets the draft under the key. */
export function clearDraft(key: string): void {
  try {
    storage()?.removeItem(PREFIX + key);
  } catch {
    // nothing to forget
  }
}

/** threadDraftKey is the key of a reply or forward in a thread. */
export function threadDraftKey(threadId: string, mode: string): string {
  return `thread:${threadId}:${mode}`;
}

/** NEW_DRAFT_KEY is the key of the "New email" dialog's draft. */
export const NEW_DRAFT_KEY = "new";

/** settleOutcome reads the status polls of a held message: "sent",
 * "failed" (with the server's reason), "cancelled", or "unknown" when the
 * server never said within the polls (gone, restarted, unreachable). */
export function settleOutcome(statuses: (string | null)[]): "sent" | "failed" | "cancelled" | "unknown" {
  for (const s of statuses) {
    if (s === "sent" || s === "failed" || s === "cancelled") {
      return s;
    }
  }
  return "unknown";
}
