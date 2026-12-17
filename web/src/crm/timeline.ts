// A deal's timeline as the kit draws it: the server's entries (activities,
// notes, mail, files, touches, campaign messages) and the deal's own stage
// history, each with a prefixed id that says what it is. Pure.

import type { TimelineItem } from "../ui/timeline";
import type { Activity, CrmPipeline, Deal, TimelineEntry } from "./dealsApi";
import { humanize, stageOf, type Names } from "./deals";
import { userName } from "../users";
import { privateThreadTitle } from "./records";

/** The id prefixes: which record a timeline item stands for. */
export type ItemRef = {
  kind: "activity" | "note" | "mail" | "file" | "touch" | "campaign" | "stage";
  id: string;
};

export function refOf(itemId: string): ItemRef {
  const i = itemId.indexOf(":");
  const p = itemId.slice(0, i);
  const id = itemId.slice(i + 1);
  const kinds: Record<string, ItemRef["kind"]> = {
    a: "activity",
    n: "note",
    m: "mail",
    f: "file",
    t: "touch",
    c: "campaign",
    s: "stage",
  };
  return { kind: kinds[p] ?? "activity", id };
}

function activityAt(a: Activity): string {
  if (!a.done && a.due) {
    return a.due_time ? `${a.due}T${a.due_time}:00` : a.due;
  }
  return a.done_at ?? a.created_at ?? (a.due ? `${a.due}T00:00:00` : "");
}

function activityKind(a: Activity): TimelineItem["kind"] {
  switch (a.kind) {
    case "call":
      return "call";
    case "meeting":
    case "lunch":
      return "meeting";
    case "email":
      return "mail";
    default:
      return "task";
  }
}

export function firstLine(text: string): { title: string; rest: string } {
  const t = text.trim();
  const nl = t.indexOf("\n");
  const line = (nl < 0 ? t : t.slice(0, nl)).replace(/^#+\s*/, "");
  const title = line.length > 120 ? `${line.slice(0, 117)}…` : line;
  return {
    title,
    rest: nl < 0 ? (line.length > 120 ? t : "") : t.slice(nl + 1).trim() || (line.length > 120 ? t : ""),
  };
}

/** timelineItems: everything on the deal, newest first. */
export function timelineItems(entries: TimelineEntry[], deal: Deal, names: Names, pipelines: CrmPipeline[]): TimelineItem[] {
  const out: TimelineItem[] = [];
  const who = (ids?: string[]) => (ids ?? []).map((id) => names.person(id)?.name).filter(Boolean) as string[];
  for (const e of entries) {
    if (e.activity) {
      const a = e.activity;
      const what = a.kind === "task" ? "" : `${humanize(a.kind)}`;
      out.push({
        id: `a:${a.id}`,
        kind: activityKind(a),
        at: activityAt(a),
        title: a.subject,
        body: a.note,
        by: a.owner,
        done: a.kind === "task" || a.kind === "deadline" ? !!a.done : a.done,
        tags: who(a.person_ids),
        meta: [what, a.duration_min ? `${a.duration_min} min` : "", a.due_time && !a.done ? a.due_time : "", a.owner ? `by ${userName(a.owner)}` : ""].filter(Boolean).join(" · "),
      });
    } else if (e.note) {
      const n = e.note;
      const { title, rest } = firstLine(n.body);
      out.push({
        id: `n:${n.id}`,
        kind: "note",
        at: n.at,
        title,
        body: rest || undefined,
        by: n.by,
        pinned: n.pinned,
        meta: n.by ? `Note · by ${n.by}` : "Note",
      });
    } else if (e.mail?.private) {
      const m = e.mail;
      out.push({ id: `m:${m.id}`, kind: "mail", at: m.at, title: privateThreadTitle(m.owner) });
    } else if (e.mail) {
      const m = e.mail;
      const last = m.messages[m.messages.length - 1];
      const excerpt = last?.body_text?.replace(/\s+/g, " ").trim().slice(0, 240);
      out.push({
        id: `m:${m.id}`,
        kind: "mail",
        at: m.at,
        title: m.subject || "(no subject)",
        body: last ? `${last.from}: ${excerpt ?? ""}` : undefined,
        meta: `${m.messages.length} ${m.messages.length === 1 ? "message" : "messages"}`,
      });
    } else if (e.file) {
      const f = e.file;
      out.push({
        id: `f:${f.id}`,
        kind: "system",
        at: f.at,
        title: `File: ${f.name}`,
        by: f.by,
        meta: [formatSize(f.size), f.by ? `by ${f.by}` : ""].filter(Boolean).join(" · "),
      });
    } else if (e.touch) {
      const t = e.touch;
      out.push({
        id: `t:${t.id}`,
        kind: "touch",
        at: t.at,
        title: humanize(t.kind),
        body: t.note,
        by: t.by,
        tags: who(t.person_id ? [t.person_id] : []),
      });
    } else if (e.campaign) {
      const c = e.campaign;
      out.push({
        id: `c:${c.campaign_id}:${c.email}`,
        kind: "system",
        at: c.at,
        title: `Campaign: ${c.name}`,
        body: c.subject,
        meta: `${humanize(c.status)} · ${c.email}`,
      });
    }
  }
  (deal.stage_history ?? []).forEach((h, i) => {
    const at = stageOf(pipelines, h.stage_id);
    out.push({
      id: `s:${i}`,
      kind: "stage",
      at: h.at,
      title: i === 0 ? `Entered ${at?.stage.name ?? "a stage"}` : `Moved to ${at?.stage.name ?? "a stage"}`,
      by: h.by,
      meta: [at?.pipeline.name, h.by ? `by ${h.by}` : ""].filter(Boolean).join(" · "),
    });
  });
  out.sort((a, b) => (a.at < b.at ? 1 : a.at > b.at ? -1 : 0));
  return out;
}

export function formatSize(n: number): string {
  if (n < 1024) {
    return `${n} B`;
  }
  if (n < 1024 * 1024) {
    return `${Math.round(n / 1024)} KB`;
  }
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

/** counts: the record's tab counts from its timeline. */
export function tabCounts(entries: TimelineEntry[]): {
  mail: number;
  tasks: number;
  notes: number;
  files: number;
} {
  let mail = 0;
  let tasks = 0;
  let notes = 0;
  let files = 0;
  for (const e of entries) {
    if (e.mail) mail++;
    else if (e.note) notes++;
    else if (e.file) files++;
    else if (e.activity && !e.activity.done) tasks++;
  }
  return { mail, tasks, notes, files };
}
