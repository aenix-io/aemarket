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
  /** files: the data files the item is about. */
  files?: string[];
}

export interface OpsStatus {
  red: boolean;
  items: StatusItem[];
}

export interface UndoEntry {
  id: string;
  kind: "delete" | "bulk" | "import" | "merge";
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

/** trashEntryFor picks the Trash entry of a record's delete: the newest
 *  one for that entity and id that is not reverted yet. Pure. */
export function trashEntryFor(entries: readonly UndoEntry[], entity: string, id: string): UndoEntry | undefined {
  return entries
    .filter((e) => e.kind === "delete" && e.entity === entity && e.record_id === id && !e.reverted_at)
    .sort((a, b) => (a.at < b.at ? 1 : a.at > b.at ? -1 : a.id < b.id ? 1 : -1))[0];
}

/** restoreDeleted puts a deleted record back from the server Trash: what
 *  the Undo of a soft delete does once its DELETE has gone out. */
export async function restoreDeleted(entity: string, id: string): Promise<void> {
  const e = trashEntryFor(await opsApi.trash(), entity, id);
  if (!e) {
    throw new Error("it is no longer in the Trash");
  }
  await opsApi.revert(e.id);
}
