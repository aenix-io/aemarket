// Words for the sequences: statuses, the kinds of a plan's items and of a
// sequence's history, and a playbook step read aloud for the editor's
// preview. Pure; the server decides every state these words name.

import type { Company, Condition, Playbook, SeqPersonStatus, SequenceStatus, Step } from "./types";

const STATUS: Record<SequenceStatus, string> = {
  active: "Running",
  paused: "Paused",
  stopped: "Stopped",
  done: "Finished",
};

export function sequenceStatusLabel(s: SequenceStatus | string): string {
  return STATUS[s as SequenceStatus] ?? s;
}

const EVENT: Record<string, string> = {
  start: "Started",
  manual: "Started by hand",
  draft: "Draft made",
  skip: "Step skipped",
  switch: "Switched person",
  restart: "Restarted on news",
  stopped: "Stopped",
  done: "Finished",
  pause: "Paused",
  resume: "Resumed",
  reply: "Replied",
  negative: "Declined",
  bounce: "Bounced",
  out_of_office: "Out of office",
  note: "Note",
  choose: "Chosen",
  branch: "Branch taken",
  task: "Task done",
  end: "Finished with the person",
  left: "Left the company",
  create_deal: "Deal asked for",
};

/** eventLabel: a history entry's kind in words. */
export function eventLabel(kind: string): string {
  return EVENT[kind] ?? kind;
}

const PLAN: Record<string, string> = {
  email: "Email",
  task: "LinkedIn task",
  switch: "Switch",
  start: "Start",
  skip: "Skip",
  done: "Finish",
  restart: "Restart",
  note: "Note",
  stopped: "Stop",
  choose: "Choose",
  branch: "Branch",
  end: "Person done",
  left: "Left",
  bounce: "Bounced",
  create_deal: "Deal",
};

export function planKindLabel(kind: string): string {
  return PLAN[kind] ?? kind;
}

/** conditionWords: a step's when/unless read aloud. */
export function conditionWords(c: Condition | undefined): string {
  if (!c) {
    return "";
  }
  const parts: string[] = [];
  if (c.stage_at_least) {
    parts.push(`the person is ${c.stage_at_least.replace("_", " ")} or further`);
  }
  if (c.replied !== undefined) {
    parts.push(c.replied ? "they replied" : "they have not replied");
  }
  if (c.no_reply_after) {
    parts.push(`no reply ${c.no_reply_after} after our email`);
  }
  if (c.bounced) {
    parts.push("the address bounced");
  }
  if (c.person_left) {
    parts.push("the person left");
  }
  for (const a of c.all ?? []) {
    parts.push(conditionWords(a));
  }
  if (c.connected !== undefined) {
    parts.push(c.connected ? "we are connected" : "we are not connected");
  }
  if (c.accepted !== undefined) {
    parts.push(c.accepted ? "they accepted the request" : "they have not accepted the request");
  }
  if (c.opened_profile !== undefined) {
    parts.push(c.opened_profile ? "they opened our profile" : "they have not opened our profile");
  }
  if (c.no_change_after) {
    parts.push(`nothing changed for ${c.no_change_after}`);
  }
  if (c.signal) {
    parts.push(`news of relevance ${c.signal} or more`);
  }
  if (c.not) {
    parts.push(`not (${conditionWords(c.not)})`);
  }
  if (c.any?.length) {
    parts.push(c.any.map(conditionWords).join(" or "));
  }
  return parts.join(" and ") || "always";
}

export type StepKind = "email" | "linkedin_task" | "wait" | "note" | "switch" | "linkedin" | "task" | "branch" | "goto";

/** isGraph: a graph playbook (version 2), as the server decides it. */
export function isGraph(pb: Playbook): boolean {
  return (
    (pb.version ?? 0) >= 2 ||
    !!pb.people ||
    !!pb.schedule ||
    !!pb.on_account ||
    pb.steps.some((s) => s.linkedin || s.email || s.variants?.length || s.branch?.length || s.goto || s.next || s.after || s.thread)
  );
}

export function stepKind(s: Step): StepKind {
  if (s.linkedin) {
    return "linkedin";
  }
  if (s.email || s.variants?.length) {
    return "email";
  }
  if (s.branch?.length) {
    return "branch";
  }
  if (s.goto) {
    return "goto";
  }
  if (s.wait) {
    return "wait";
  }
  if (s.switch) {
    return "switch";
  }
  if (s.task && !s.send) {
    return "task";
  }
  if (s.send === "linkedin_task" || s.send === "note") {
    return s.send;
  }
  return "email";
}

const LINKEDIN: Record<string, string> = {
  view_profile: "view the profile",
  comment_post: "comment on a post",
  connect: "send a connection request",
  message: "send a message",
  inmail: "send an InMail",
};

/** targetWords: where a goto, a next or a branch arm leads. */
export function targetWords(t: string): string {
  if (t === "end") {
    return "the person is done";
  }
  if (t === "switch") {
    return "the next person takes over";
  }
  return `go to “${t}”`;
}

const PERSON_STATUS: Record<SeqPersonStatus, string> = {
  scheduled: "Starts later",
  active: "In the work",
  done: "Done",
  switched: "Switched",
  stopped: "Stopped",
  bounced: "Bounced",
  left: "Left",
  declined: "Declined",
};

export function personStatusLabel(s: SeqPersonStatus | string): string {
  return PERSON_STATUS[s as SeqPersonStatus] ?? s;
}

/** stepWords: what a step does, for the playbook's preview. */
export function stepWords(s: Step): string {
  switch (stepKind(s)) {
    case "linkedin":
      return `LinkedIn: ${LINKEDIN[s.linkedin ?? ""] ?? s.linkedin}${s.template ? ` with the text of “${s.template}”` : s.note ? `: “${s.note}”` : ""}`;
    case "task":
      return `Task: ${s.task}${s.note ? ` — ${s.note}` : ""}`;
    case "branch":
      return "Branch: the first that holds, waiting while none does";
    case "goto":
      return targetWords(s.goto ?? "");
    case "wait":
      return `Wait ${s.wait}`;
    case "switch":
      return "Switch to the next person by role, then seniority";
    case "note":
      return `Note: ${s.note ?? ""}`;
    case "linkedin_task":
      return `LinkedIn task: ${s.task || "write to them"}`;
    default:
      if (s.variants?.length) {
        return `Email, A/B: ${s.variants.map((v) => `“${v}”`).join(" or ")}, split evenly${s.thread ? `, in the thread of “${s.thread}”` : ""}`;
      }
      return `Email from the template “${s.template ?? s.email}”${s.thread ? `, in the thread of “${s.thread}”` : ""}${s.auto ? ", sent without approval once the template is approved" : ""}`;
  }
}

/** OPT_OUT_WORDS: phrases that tell a reader how to stop the emails, in
 *  English, Russian and German. */
const OPT_OUT_WORDS = [
  "{{unsubscribe_url}}",
  "unsubscribe",
  "opt out",
  "opt-out",
  "reply stop",
  'reply "stop"',
  "rather not hear",
  "no longer hear",
  "stop hearing",
  "отписаться",
  "отпишитесь",
  "отписка",
  "не хотите получать",
  "abmelden",
  "abbestellen",
];

/** templateOptOutMissing: a template needs its own opt-out line when the
 *  settings turned the sequence footer off (null or absent is on) and the
 *  body has neither the unsubscribe link nor a line saying how to stop. The
 *  server's sales.TemplateOptOutMissing is the same rule. */
export function templateOptOutMissing(body: string, footerOn: boolean | null | undefined): boolean {
  if (footerOn !== false) {
    return false;
  }
  const b = body.toLowerCase();
  return !OPT_OUT_WORDS.some((w) => b.includes(w));
}

/** stopsOn: whether a reply and a meeting stop a playbook's sequence for
 *  the whole company, the way the server reads it (Advance's stopped and
 *  the graph's accountReaction): a linear playbook stops unless its `on`
 *  entry says stop: false; a graph playbook takes its on_account entry
 *  (stop_all, on by default), else the linear `on` entry. */
export function stopsOn(pb: Playbook): { replied: boolean; meeting: boolean } {
  const linear = (r: Playbook["on"]["replied"]) => (r ? !!r.stop : true);
  if (!isGraph(pb)) {
    return { replied: linear(pb.on?.replied), meeting: linear(pb.on?.meeting) };
  }
  const graph = (event: "replied" | "meeting") => {
    const r = pb.on_account?.[event];
    if (r) {
      return r.stop_all ?? true;
    }
    return linear(pb.on?.[event]);
  };
  return { replied: graph("replied"), meeting: graph("meeting") };
}

/** stopWords: what stops a playbook's sequence, said next to "Start a
 *  sequence" so nobody has to look it up. */
export function stopWords(pb: Playbook): string {
  const { replied, meeting } = stopsOn(pb);
  const stops = [
    replied && "anyone there replies (an automatic out-of-office reply does not count)",
    meeting && "a meeting or a commercial answer is logged",
  ].filter(Boolean);
  const first = stops.length
    ? `The sequence stops for the whole company when ${stops.join(", or when ")}.`
    : "Neither a reply nor a meeting stops this playbook; pause the sequence by hand.";
  const kept = [!replied && "A reply does not stop it.", stops.length && !meeting && "A meeting does not stop it."].filter(Boolean);
  return [first, ...kept, "A person whose address bounces or who leaves the company is skipped, and you can pause the sequence at any time."].join(" ");
}

/** startChoices: the companies a sequence can start at, one per name: of
 *  records with the same name (imports leave duplicates) the one with the
 *  most people, then the one with a domain, stays. Sorted by name. */
export function startChoices(companies: Pick<Company, "id" | "name" | "domain" | "people_count">[]): { value: string; label: string }[] {
  const best = new Map<string, Pick<Company, "id" | "name" | "domain" | "people_count">>();
  for (const c of companies) {
    const key = c.name.trim().toLowerCase();
    if (!key) {
      continue;
    }
    const cur = best.get(key);
    if (!cur || c.people_count > cur.people_count || (c.people_count === cur.people_count && !!c.domain && !cur.domain)) {
      best.set(key, c);
    }
  }
  return [...best.values()].sort((a, b) => a.name.localeCompare(b.name)).map((c) => ({ value: c.id, label: c.name.trim() }));
}
