// The Conferences section's rules (crm-ux.md 9.9): a talk's state, the
// talks as table rows, what a bulk action may touch, the days and the free
// places of the schedule, and whether a speaker confirmed. Pure.

import type { Column, FieldValue, Option, Row } from "../ui";
import type { Conference, ConferenceStatus, Session, Slot, Speaker, Track } from "./conferencesApi";
import type { FormView, Submission } from "./formsApi";
import { speakerLabels, talkFacet, titleOf } from "./formlogic";

export const CONFERENCE_STATUS: Record<ConferenceStatus, { label: string; hue: string }> = {
  planned: { label: "Planned", hue: "blue" },
  announced: { label: "Announced", hue: "green" },
  over: { label: "Over", hue: "gray" },
  cancelled: { label: "Cancelled", hue: "red" },
};

export type TalkState = "held" | "review" | "undecided" | "accepted" | "waitlisted" | "rejected";

export const TALK_STATES: Option[] = [
  { value: "review", label: "In review", color: "blue" },
  { value: "undecided", label: "Undecided", color: "gray" },
  { value: "accepted", label: "Accepted", color: "green" },
  { value: "waitlisted", label: "Waiting list", color: "yellow" },
  { value: "rejected", label: "Rejected", color: "red" },
  { value: "held", label: "Held", color: "orange" },
];

export const RECEIPT_STATES: Option[] = [
  { value: "sent", label: "Sent", color: "green" },
  { value: "waiting", label: "On its way", color: "blue" },
  { value: "failed", label: "Failed", color: "red" },
  { value: "none", label: "Not sent", color: "gray" },
];

/** talkState: held before the committee sees it, in review while the review
 *  is open, then the decision or undecided. */
export function talkState(s: Submission): TalkState {
  if (s.status === "held") {
    return "held";
  }
  if (s.decision) {
    return s.decision;
  }
  return s.reviewing && !s.review_closed ? "review" : "undecided";
}

/** speakerCell: the speaker by name, or "Speaker 3" while the review hides them. */
export function speakerCell(form: FormView | undefined, s: Submission, label: string, name: (f: FormView, s: Submission) => string): string {
  return s.speakers_hidden || !form ? label : name(form, s);
}

function options(values: Iterable<string>): Option[] {
  return [...new Set(values)].filter(Boolean).sort().map((v) => ({ value: v, label: v, color: "blue" }));
}

/** talkTable: the columns and the rows of a conference's talks. */
export function talkTable(subs: readonly Submission[], forms: readonly FormView[], name: (f: FormView, s: Submission) => string): { columns: Column[]; rows: Row[]; titles: Map<string, string> } {
  const byForm = new Map(forms.map((f) => [f.id, f]));
  const labels = new Map<string, string>();
  for (const f of forms) {
    speakerLabels(subs.filter((s) => s.form_id === f.id)).forEach((v, k) => labels.set(k, v));
  }
  const titles = new Map<string, string>();
  const facts = subs.map((s) => {
    const form = byForm.get(s.form_id);
    const facet = (k: "track" | "format" | "topics") => (form ? talkFacet(form, s, k) : "");
    titles.set(s.id, form ? titleOf(form, s) : s.id);
    return { s, form, track: facet("track"), format: facet("format"), topics: facet("topics") };
  });
  const receipts = subs.some((s) => s.receipt);
  const col = (key: string, label: string, type: Column["type"], width: number, extra: Partial<Column> = {}): Column => ({ key, label, type, width, readOnly: true, ...extra });
  const columns: Column[] = [
    col("title", "Talk", "text", 280),
    col("speaker", "Speaker", "text", 160, { readOnlyHint: "Hidden until the review is closed" }),
    col("state", "State", "select", 120, { options: TALK_STATES }),
    col("average", "Average", "number", 125, { readOnlyHint: "Shown once you have scored the talk yourself, or the review is closed" }),
    col("scores", "Scores", "number", 110),
    col("spread", "Spread", "number", 115, { readOnlyHint: "The standard deviation of the scores; from 1 the committee disagrees" }),
    ...(receipts ? [col("receipt", "Receipt", "select", 110, { options: RECEIPT_STATES, readOnlyHint: "The mail that tells the speaker the proposal arrived" })] : []),
    ...(facts.some((x) => x.track) ? [col("track", "Track", "select", 150, { options: options(facts.map((x) => x.track)) })] : []),
    ...(facts.some((x) => x.format) ? [col("format", "Format", "select", 190, { options: options(facts.map((x) => x.format)) })] : []),
    ...(facts.some((x) => x.topics) ? [col("topics", "Topics", "text", 200)] : []),
    ...(forms.length > 1 ? [col("form", "Call for papers", "select", 180, { options: options(forms.map((f) => f.title)) })] : []),
    col("at", "Submitted", "date", 120),
  ];
  const rows = facts.map(({ s, form, track, format, topics }) => {
    const values: Record<string, FieldValue> = {
      title: titles.get(s.id) ?? "",
      speaker: speakerCell(form, s, labels.get(s.id) ?? "", name),
      track,
      format,
      topics,
      state: talkState(s),
      average: s.blind ? null : s.stats.average,
      scores: s.stats.count,
      spread: s.blind ? null : s.stats.stdev,
      receipt: s.receipt ?? "",
      form: form?.title ?? "",
      at: s.at.slice(0, 10),
    };
    return { id: s.id, values };
  });
  return { columns, rows, titles };
}

/** decidable splits the picked talks into those a decision may be made on
 *  and those whose review is still open or that are held. */
export function decidable(subs: readonly Submission[], ids: readonly string[]): { yes: Submission[]; no: Submission[] } {
  const picked = subs.filter((s) => ids.includes(s.id));
  const ok = (s: Submission) => s.reviewing && !!s.review_closed && s.status !== "held" && s.status !== "spam";
  return { yes: picked.filter(ok), no: picked.filter((s) => !ok(s)) };
}

/** receiptable: the talks the form's mail can still be sent to. */
export function receiptable(subs: readonly Submission[], ids?: readonly string[]): Submission[] {
  return subs.filter((s) => (s.receipt === "none" || s.receipt === "failed") && s.status !== "held" && s.status !== "spam" && (!ids || ids.includes(s.id)));
}

/** receiptLine: where a talk's receipt stands, in words: when it was sent,
 *  or who recorded by hand that it was, or why it failed. */
export function receiptLine(s: Pick<Submission, "receipt" | "mailed_at" | "mail_error" | "mail_marked_by">, when: (at: string) => string): string {
  const label = RECEIPT_STATES.find((o) => o.value === s.receipt)?.label ?? "";
  const at = s.mailed_at ? ` ${when(s.mailed_at)}` : "";
  if (s.mail_marked_by) {
    return `${label}${at}, not by aemarket: recorded by hand by ${s.mail_marked_by}`;
  }
  return `${label}${at}${s.mail_error ? `: ${s.mail_error}` : ""}`;
}

/** conferenceDays: the days of a conference; those its slots name when it has no dates. */
export function conferenceDays(c: Pick<Conference, "starts" | "ends">, slots: readonly Pick<Slot, "day">[]): string[] {
  const days = new Set(slots.map((s) => s.day));
  if (c.starts) {
    const last = c.ends || c.starts;
    const d = new Date(`${c.starts}T00:00:00Z`);
    for (let i = 0; i < 60; i++) {
      const iso = d.toISOString().slice(0, 10);
      if (iso > last) {
        break;
      }
      days.add(iso);
      d.setUTCDate(d.getUTCDate() + 1);
    }
  }
  return [...days].sort();
}

/** endOf: the end of a slot as HH:MM, past midnight wrapped. */
export function endOf(start: string, minutes: number): string {
  const [h, m] = start.split(":").map(Number);
  const t = (h * 60 + m + minutes) % (24 * 60);
  return `${String(Math.floor(t / 60)).padStart(2, "0")}:${String(t % 60).padStart(2, "0")}`;
}

/** nextStart: when the next slot of a track may begin: at the end of its
 *  last one that day (slots for every track count too), 09:00 on an empty day. */
export function nextStart(slots: readonly Slot[], day: string, track: string): string {
  let at = "";
  for (const s of slots) {
    if (s.day === day && (!s.track_id || !track || s.track_id === track)) {
      const end = endOf(s.start, s.minutes);
      if (end > at) {
        at = end;
      }
    }
  }
  return at || "09:00";
}

/** slotOf: the stored part of a session. */
export function slotOf(s: Session): Slot {
  return { id: s.id, track_id: s.track_id || undefined, day: s.day, start: s.start, minutes: s.minutes, submission_id: s.submission_id, title: s.submission_id ? undefined : s.title };
}

/** freshId: an id no slot or track has yet. */
export function freshId(taken: readonly { id: string }[], prefix: string): string {
  let n = taken.length + 1;
  while (taken.some((x) => x.id === `${prefix}${n}`)) {
    n++;
  }
  return `${prefix}${n}`;
}

/** trackColumns: the sessions of a day by track, those of every track first in each column's order. */
export function trackColumns(sessions: readonly Session[], tracks: readonly Track[], day: string): { track: Track | null; sessions: Session[] }[] {
  const ofDay = sessions.filter((s) => s.day === day);
  const all = ofDay.filter((s) => !s.track_id);
  const by = (xs: Session[]) => xs.sort((a, b) => (a.start < b.start ? -1 : a.start > b.start ? 1 : 0));
  if (tracks.length === 0) {
    return [{ track: null, sessions: by([...ofDay]) }];
  }
  return tracks.map((t) => ({ track: t, sessions: by([...all, ...ofDay.filter((s) => s.track_id === t.id)]) }));
}

export type Confirmed = "yes" | "no" | "waiting" | "";

/** speakerConfirmed: over a speaker's accepted talks: declined when they
 *  declined any, confirmed when they confirmed all, waiting otherwise; ""
 *  without an accepted talk. */
export function speakerConfirmed(sp: Speaker): Confirmed {
  const accepted = sp.talks.filter((t) => t.decision === "accepted");
  if (accepted.length === 0) {
    return "";
  }
  if (accepted.some((t) => t.confirmation === "declined")) {
    return "no";
  }
  return accepted.every((t) => t.confirmation === "confirmed") ? "yes" : "waiting";
}
