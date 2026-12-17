// The operations status, the Trash and the activity log (admins only):
// GET /api/status, GET /api/crm/trash, GET /api/crm/activity-log and
// POST /api/crm/undo/{id}/revert.

import { request } from "../api";
import { count } from "../ui/format";

export type StatusState = "ok" | "warn" | "red";

export interface StatusItem {
  key: string;
  title: string;
  state: StatusState;
  detail: string;
  at?: string;
}

export interface OpsStatus {
  red: boolean;
  items: StatusItem[];
}

export interface UndoEntry {
  id: string;
  kind: "delete" | "bulk";
  entity?: string;
  record_id?: string;
  title?: string;
  summary: string;
  at: string;
  by: string;
  count: number;
  reverted_at?: string;
  reverted_by?: string;
  expires: string;
  reversible: boolean;
}

export interface RevertResult {
  restored: number;
  skipped: string[];
}

export const opsApi = {
  status: () => request<OpsStatus>("GET", "/api/status"),
  trash: () => request<UndoEntry[]>("GET", "/api/crm/trash"),
  activityLog: () => request<UndoEntry[]>("GET", "/api/crm/activity-log"),
  revert: (id: string) => request<RevertResult>("POST", `/api/crm/undo/${encodeURIComponent(id)}/revert`),
};

/** ENTITY_LABEL names what a Trash entry was. */
export const ENTITY_LABEL: Record<string, string> = {
  company: "Company",
  person: "Person",
  deal: "Deal",
  activity: "Activity",
  note: "Note",
  file: "File",
  signal: "Signal",
};

/** bannerText is the admins' banner line for a status with red items, or
 * "" when nothing is red. */
export function bannerText(s: OpsStatus | null | undefined): string {
  if (!s || !s.red) {
    return "";
  }
  const red = s.items.filter((i) => i.state === "red").map((i) => i.title);
  if (red.length === 0) {
    return "";
  }
  return `Needs attention: ${red.join("; ")}.`;
}

/** revertText says what a restore or a revert did. */
export function revertText(r: RevertResult, verb: "Restored" | "Undone"): string {
  const lead = verb === "Restored" ? "Restored" : "Undid the change on";
  const n = count(r.restored, "record");
  if (r.skipped.length === 0) {
    return `${lead} ${n}.`;
  }
  return `${lead} ${n}. Left as they are, because they changed since: ${r.skipped.join("; ")}.`;
}

/** daysLeft: whole days until an ISO time, at least 0. */
export function daysLeft(iso: string, now: Date): number {
  const ms = new Date(iso).getTime() - now.getTime();
  return Math.max(0, Math.ceil(ms / 86_400_000));
}
