// The campaign editor's and the sending setup's rules (crm-ux.md section
// 11): blocks, the prompt for Claude, the preview variants, the pre-send
// checklist, the ramp plan and the zone file. Pure.

import type { IconName } from "../ui";
import type { Audience, Block, BlockType, Campaign, CampaignCheck, DaySend, DnsCheck, DnsRecord, LintIssue, RampSettings, SkipReason } from "./campaignsApi";
import type { Suppression } from "./types";
import { count, formatNumber } from "../ui/format";

export const BLOCK_KINDS: readonly { type: BlockType; label: string; icon: IconName; keywords: string[] }[] = [
  { type: "heading", label: "Heading", icon: "text", keywords: ["title", "h1", "h2"] },
  { type: "text", label: "Text", icon: "textarea", keywords: ["paragraph", "body"] },
  { type: "image", label: "Image", icon: "file", keywords: ["picture", "photo"] },
  { type: "button", label: "Button", icon: "link", keywords: ["cta", "action"] },
  { type: "columns", label: "Two columns", icon: "columns", keywords: ["side by side", "grid"] },
  { type: "quote", label: "Quote", icon: "note", keywords: ["testimonial", "cite"] },
  { type: "divider", label: "Divider", icon: "minus", keywords: ["line", "rule", "hr"] },
  { type: "spacer", label: "Spacer", icon: "expand", keywords: ["space", "gap"] },
];

export function blockLabel(t: BlockType): string {
  return BLOCK_KINDS.find((k) => k.type === t)?.label ?? t;
}

/** filterBlockKinds: the block kinds a "/" query names. */
export function filterBlockKinds(query: string): (typeof BLOCK_KINDS)[number][] {
  const q = query.trim().toLowerCase().replace(/^\//, "");
  if (!q) {
    return [...BLOCK_KINDS];
  }
  return BLOCK_KINDS.filter((k) => k.label.toLowerCase().includes(q) || k.type.includes(q) || k.keywords.some((w) => w.includes(q)));
}

/** newBlock: a block of the kind with content to replace. */
export function newBlock(t: BlockType): Block {
  switch (t) {
    case "heading":
      return { type: t, level: 2, text: "A heading" };
    case "text":
      return { type: t, text: "Write the paragraph here." };
    case "image":
      return { type: t, url: "https://", alt: "", width: 0 };
    case "button":
      return { type: t, label: "Read more", url: "https://" };
    case "columns":
      return { type: t, columns: [[{ type: "text", text: "Left column" }], [{ type: "text", text: "Right column" }]] };
    case "quote":
      return { type: t, text: "What they said.", cite: "" };
    case "divider":
      return { type: t };
    case "spacer":
      return { type: t, height: 24 };
  }
}

/** moveBlock: the list with the block at from moved to index to. */
export function moveBlock(blocks: readonly Block[], from: number, to: number): Block[] {
  const out = [...blocks];
  const [b] = out.splice(from, 1);
  out.splice(Math.max(0, Math.min(to, out.length)), 0, b);
  return out;
}

/** blockSummary: one line that names a block in lists and the outline. */
export function blockSummary(b: Block): string {
  switch (b.type) {
    case "heading":
    case "text":
    case "quote":
      return (b.text ?? "").replace(/[*_#[\]]/g, "").split("\n").find((l) => l.trim()) ?? "";
    case "image":
      return b.alt || b.url || "";
    case "button":
      return b.label ?? "";
    case "columns":
      return (b.columns ?? []).map((c) => c.map(blockSummary).filter(Boolean).join(" ")).join(" | ");
    case "spacer":
      return `${b.height || 24} px`;
    default:
      return "";
  }
}

/** blocksKey: a fingerprint to notice that the blocks changed elsewhere (by Claude over MCP). */
export function blocksKey(blocks: readonly Block[] | null | undefined, subject?: string, preheader?: string): string {
  return JSON.stringify([blocks ?? [], subject ?? "", preheader ?? ""]);
}

/** claudePrompt: the ready instruction "Ask Claude" copies: Claude works
 *  over our MCP server, composes blocks in the design system and stores
 *  them; the editor picks them up. */
export function claudePrompt(c: Pick<Campaign, "id" | "name" | "subject">, brief: string, tone: string, length: string, selected?: { index: number; block: Block; action: string }): string {
  const lines = [
    `Use the aemarket MCP server to work on the campaign "${c.name}" (campaign_id ${c.id}).`,
    "",
    `1. Call crm_campaign_draft with campaign_id ${c.id}. Read the design system, the rules, the example and the audience it returns.`,
  ];
  if (selected) {
    lines.push(
      `2. Change only block ${selected.index + 1} (${blockLabel(selected.block.type)}): ${selected.action}. Keep every other block exactly as it is.`,
      `   The block now: ${JSON.stringify(selected.block)}`,
    );
  } else {
    lines.push(`2. Write the whole email as blocks for this brief: ${brief.trim() || "(describe what the email should say)"}`, `   Tone: ${tone}. Length: ${length}.`);
  }
  lines.push(
    `3. Store the result with crm_campaign_set_blocks (campaign_id ${c.id}), with a subject of at most 60 characters and a preheader of 40 to 100 characters${c.subject ? ` (the current subject is "${c.subject}")` : ""}.`,
    "4. Call crm_campaign_lint and fix every error and warning it reports with crm_campaign_set_blocks again.",
    "Return blocks only, never HTML. Do not schedule or send the campaign.",
  );
  return lines.join("\n");
}

/** subjectPrompt: the instruction for five subject lines to choose from. */
export function subjectPrompt(c: Pick<Campaign, "id" | "name">): string {
  return [
    `Use the aemarket MCP server. Call crm_campaign_draft with campaign_id ${c.id} and read the campaign "${c.name}".`,
    "Suggest five subject lines of at most 60 characters each, plain and specific, without spam words, capitals for emphasis or exclamation marks, each with its character count.",
    "Do not change the campaign.",
  ].join("\n");
}

/** imagesOff: the email as a client that blocks images shows it: each
 *  image replaced by its alt text in a grey box. */
export function imagesOff(html: string): string {
  return html.replace(/<img\b[^>]*>/gi, (tag) => {
    const alt = /\balt\s*=\s*"([^"]*)"/i.exec(tag)?.[1] ?? /\balt\s*=\s*'([^']*)'/i.exec(tag)?.[1] ?? "";
    const w = /\bwidth\s*=\s*"?(\d+)/i.exec(tag)?.[1];
    const style = `display:inline-block;box-sizing:border-box;${w ? `width:${w}px;max-width:100%;` : ""}padding:12px;border:1px dashed #9ba3b0;color:#5b6270;font:13px/18px sans-serif;background:#f1f3f6`;
    return alt ? `<span style="${style}">${alt}</span>` : `<span style="${style}">(image without alt text)</span>`;
  });
}

/** emailDoc: the server's rendered email for the sandboxed preview frame.
 *  The renderer writes its dark colours under prefers-color-scheme: dark;
 *  the Dark toggle applies them and Light keeps them off whatever the
 *  app's theme is. Images off shows the alt texts; links open a new tab. */
export function emailDoc(html: string, opts: { dark: boolean; images: boolean }): string {
  let doc = opts.images ? html : imagesOff(html);
  doc = doc.replace(/@media\s*\(prefers-color-scheme:\s*dark\)/gi, opts.dark ? "@media all" : "@media not all");
  const extra = `<base target="_blank"><style>html{background:${opts.dark ? "#121212" : "#ffffff"}}</style>`;
  return doc.includes("</head>") ? doc.replace("</head>", `${extra}</head>`) : extra + doc;
}

export const SKIP_LABEL: Record<SkipReason, string> = {
  no_consent: "without marketing consent",
  no_legal_basis: "with no legal basis to mail them",
  suppressed: "unsubscribed or suppressed",
  no_email: "without an email address",
  invalid_email: "with an invalid address",
  excluded: "excluded from outreach",
  alumni: "left their company",
  duplicate: "the same address twice",
};

/** SKIP_ORDER: the order of the waterfall. */
export const SKIP_ORDER: readonly SkipReason[] = ["no_consent", "no_legal_basis", "suppressed", "no_email", "invalid_email", "excluded", "alumni", "duplicate"];

export type CheckState = "pass" | "warn" | "fail";

export interface ChecklistLine {
  id: string;
  label: string;
  state: CheckState;
  messages: string[];
  /** fix: where the Fix link goes. */
  fix?: "subject" | "preheader" | "content" | "sender" | "audience" | "setup" | "test";
}

interface Group {
  id: string;
  label: string;
  codes: string[];
  prefix?: string;
  fix?: ChecklistLine["fix"];
}

const GROUPS: readonly Group[] = [
  { id: "dns", label: "Sending domain: SPF, DKIM, DMARC and MX pass", codes: ["deliverability"], fix: "setup" },
  { id: "sender", label: "Sender on the sending domain with a postal address", codes: ["no_sender", "sender"], fix: "sender" },
  { id: "relay", label: "Outgoing mail server connected", codes: ["no_relay"], fix: "setup" },
  { id: "unsubscribe", label: "Unsubscribe: one-click header and a visible link", codes: ["no_unsubscribe", "no_unsubscribe_secret", "no_unsubscribe_url"], fix: "setup" },
  { id: "subject", label: "Subject line", codes: [], prefix: "subject_", fix: "subject" },
  { id: "preheader", label: "Preheader", codes: ["preheader_empty"], fix: "preheader" },
  { id: "content", label: "Content renders, with enough text for its images", codes: ["blocks_invalid", "render", "no_body", "image_only", "low_text_ratio", "no_text"], fix: "content" },
  { id: "links", label: "Links: https, no shorteners, not too many", codes: ["too_many_links", "url_shortener", "http_links"], fix: "content" },
  { id: "plain", label: "Plain-text version generated", codes: ["no_plain_text"], fix: "content" },
  { id: "audience", label: "Audience selects someone who can receive it", codes: ["no_audience", "empty_audience"], fix: "audience" },
];

function groupOf(i: LintIssue): Group | undefined {
  return GROUPS.find((g) => g.codes.includes(i.code) || (g.prefix && i.code.startsWith(g.prefix)));
}

/** checklist: the pre-send checklist: every check as a line, passed ones
 *  included; an error blocks, a warning does not. Volume and the test send
 *  are added from what the screen knows. */
/** SERVER_CODES: issues only a server setting fixes; their lines offer no
 *  Fix, and administrators see the setting instead. */
const SERVER_CODES = new Set(["no_relay", "no_unsubscribe_secret", "no_unsubscribe_url"]);

export function checklist(check: CampaignCheck, extra: { recipients: number; allowanceLeft: number; tested: boolean; admin?: boolean }): ChecklistLine[] {
  const lines: ChecklistLine[] = GROUPS.map((g) => ({ id: g.id, label: g.label, state: "pass" as CheckState, messages: [], fix: g.fix }));
  const other: ChecklistLine = { id: "other", label: "Other checks", state: "pass", messages: [] };
  for (const i of check.issues) {
    const g = groupOf(i);
    const line = g ? lines.find((l) => l.id === g.id) ?? other : other;
    line.messages.push(extra.admin && i.hint ? `${i.message} Server setting: ${i.hint}.` : i.message);
    if (SERVER_CODES.has(i.code)) {
      line.fix = undefined;
    }
    if (i.severity === "error") {
      line.state = "fail";
    } else if (i.severity === "warning" && line.state === "pass") {
      line.state = "warn";
    }
  }
  if (other.messages.length > 0) {
    lines.push(other);
  }
  const vol: ChecklistLine = { id: "volume", label: `Volume fits today's allowance`, state: "pass", messages: [] };
  if (extra.recipients > extra.allowanceLeft) {
    vol.state = "warn";
    vol.messages.push(
      `The campaign has ${count(extra.recipients, "recipient")} and today's allowance has ${count(Math.max(0, extra.allowanceLeft), "email")} left, so the warm-up spreads the campaign over several days.`,
    );
  } else {
    vol.label = `${count(extra.recipients, "recipient")} fit today's allowance of ${count(Math.max(0, extra.allowanceLeft), "email")}`;
  }
  lines.push(vol);
  lines.push({
    id: "test",
    label: "Test send",
    state: extra.tested ? "pass" : "warn",
    messages: extra.tested ? [] : ["Send a test to yourself and read it on a phone before sending to everyone."],
    fix: "test",
  });
  return lines;
}

/** blocked: whether a line of the checklist stops sending. */
export function blocked(lines: readonly ChecklistLine[]): boolean {
  return lines.some((l) => l.state === "fail");
}

/** rampPlan: today's allowance and the next days' if every day stays
 *  clean (×growth per day, up to the cap), as the warm-up chart draws it. */
export function rampPlan(allowance: number, ramp: RampSettings, days: number): number[] {
  const out: number[] = [];
  let a = Math.max(allowance, 0);
  for (let i = 0; i < days; i++) {
    out.push(Math.round(a));
    a = a * (ramp.growth > 1 ? ramp.growth : 1.5);
    if (ramp.max && ramp.max > 0) {
      a = Math.min(a, ramp.max);
    }
  }
  return out;
}

/** rates: the bounce and complaint rates of the sent history. */
export function rates(history: readonly DaySend[]): { bounce: number; complaint: number } {
  const sent = history.reduce((n, d) => n + d.sent, 0);
  if (sent === 0) {
    return { bounce: 0, complaint: 0 };
  }
  return { bounce: history.reduce((n, d) => n + d.bounced, 0) / sent, complaint: history.reduce((n, d) => n + d.complained, 0) / sent };
}

export interface DnsRow {
  check: DnsCheck;
  type: string;
  name: string;
  /** value: the value to publish (the record asked for, or what is there when it passes). */
  value: string;
  found?: string;
  state: "ok" | "pending" | "wrong";
}

/** dnsRows: every DNS record of the setup with its live state: verified,
 *  not found yet, or a wrong value (with the value found). Checks without
 *  a record (alignment, the main domain) are not rows. */
export function dnsRows(checks: readonly DnsCheck[]): DnsRow[] {
  const rows: DnsRow[] = [];
  const seen = new Set<string>();
  for (const c of checks) {
    const rec = c.record ?? c.found;
    if (!rec) {
      continue;
    }
    const key = `${rec.type}|${rec.name}|${c.record ? c.record.value : ""}`;
    if (seen.has(key)) {
      const prev = rows.find((r) => `${r.type}|${r.name}|${r.check.record ? r.check.record.value : ""}` === key);
      if (prev && c.status !== "ok" && prev.state === "ok") {
        prev.state = c.found ? "wrong" : "pending";
        prev.check = c;
      }
      continue;
    }
    seen.add(key);
    const state: DnsRow["state"] = c.status === "ok" ? "ok" : c.found ? "wrong" : "pending";
    rows.push({ check: c, type: rec.type, name: rec.name, value: c.record?.value ?? rec.value, found: c.found?.value, state });
  }
  return rows;
}

/** dnsSummary: the count the DNS step shows. Every check counts, the ones
 *  without a record to publish (a DKIM selector not entered yet, alignment)
 *  included; a failed check is never verified, a warning does not block.
 *  failing is the server's blocking_checks when it gives it. */
export function dnsSummary(checks: readonly DnsCheck[], blockingChecks?: number): { passing: number; total: number; failing: number } {
  const counted = checks.filter((c) => c.status === "fail").length;
  const failing = blockingChecks ?? counted;
  const total = checks.length;
  return { passing: Math.max(0, total - failing), total, failing };
}

/** consentRequired: the audience's consent box. The server treats an
 *  absent require_consent as true, so only an explicit false unchecks it. */
export function consentRequired(a: Audience): boolean {
  return a.require_consent !== false;
}

export type SuppressionView = "active" | "history";

/** suppressionRows: the entries a view of the list shows, newest first:
 *  the active ones (not removed), or the removed ones with who removed them.
 *  The search matches the address, the source and the note. */
export function suppressionRows(list: readonly Suppression[], view: SuppressionView, q = ""): Suppression[] {
  const needle = q.trim().toLowerCase();
  return list
    .filter((s) => (view === "active" ? !s.removed : !!s.removed))
    .filter((s) => !needle || (s.email ?? "").toLowerCase().includes(needle) || (s.source ?? "").toLowerCase().includes(needle) || (s.note ?? "").toLowerCase().includes(needle))
    .sort((a, b) => ((view === "history" ? (b.removed?.at ?? "") > (a.removed?.at ?? "") : b.at > a.at) ? 1 : -1));
}

/** removable: an entry an admin may take off the list; an erased person's
 *  hash stays for good. */
export function removable(s: Suppression): boolean {
  return !s.removed && s.reason !== "erased";
}

/** SUPPRESSION_REASON: the suppression reasons as the list says them. */
export const SUPPRESSION_REASON: Record<string, string> = {
  unsubscribed: "Unsubscribed",
  hard_bounce: "Bounced",
  soft_bounce: "Bounced repeatedly (mailbox full or unavailable)",
  complaint: "Complained",
  reply_opt_out: "Asked to stop in a reply",
  erased: "Erased on request",
  manual: "Added by hand",
};

/** ratePct: a rate (0–1) as a percentage with up to two decimals, in
 *  the workspace's number format. */
export function ratePct(r: number | undefined): string {
  return `${formatNumber((r ?? 0) * 100, 2)}%`;
}

/** zoneFile: the records to publish in BIND zone file syntax, for the DNS
 *  provider's import. Placeholders the relay fills in stay as comments. */
export function zoneFile(records: readonly DnsRecord[], domain: string): string {
  const lines = [`; DNS records for sending campaigns from ${domain}`, `; Generated by aemarket on ${new Date().toISOString().slice(0, 10)}`, ""];
  for (const r of records) {
    const name = r.name.endsWith(".") ? r.name : `${r.name}.`;
    const type = r.type.split(" ")[0];
    if (/<[^>]+>/.test(r.value) || r.value.startsWith("the value")) {
      lines.push(`; ${name} ${r.type}: ${r.value}`);
      continue;
    }
    if (type === "TXT") {
      const chunks = r.value.match(/.{1,255}/g) ?? [""];
      lines.push(`${name}\t3600\tIN\tTXT\t${chunks.map((c) => `"${c.replace(/"/g, '\\"')}"`).join(" ")}`);
    } else if (type === "MX") {
      for (const v of r.value.split(",").map((s) => s.trim())) {
        const [pref, host] = v.split(/\s+/);
        lines.push(`${name}\t3600\tIN\tMX\t${pref} ${host?.endsWith(".") ? host : `${host}.`}`);
      }
    } else {
      lines.push(`${name}\t3600\tIN\t${type}\t${r.value}`);
    }
  }
  return `${lines.join("\n")}\n`;
}

/** STATUS_LABEL: the campaign statuses as the list says them. */
export const STATUS_LABEL: Record<string, string> = {
  draft: "Draft",
  test: "Tested",
  scheduled: "Scheduled",
  sending: "Sending",
  sent: "Sent",
  cancelled: "Cancelled",
};

export const RECIPIENT_LABEL: Record<string, string> = {
  queued: "Queued",
  sent: "Sent",
  delivered: "Delivered",
  bounced_hard: "Bounced",
  bounced_soft: "Soft bounce",
  complained: "Complained",
  unsubscribed: "Unsubscribed",
  failed: "Failed",
  sending: "Sending",
  unknown: "May have gone",
};

/** pct: a share as a percentage with one decimal, "–" without a base. */
export function pct(n: number, of: number): string {
  if (!of) {
    return "–";
  }
  const p = (n / of) * 100;
  return `${p < 10 && p > 0 ? p.toFixed(1) : Math.round(p)}%`;
}

/** postalAddressHint: what the footer's postal address still lacks; the
 *  server checks the same before it saves (street, city and country lines,
 *  the country last). Empty when it looks complete. */
export function postalAddressHint(addr: string): string {
  const lines = addr
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);
  if (lines.length === 0) {
    return "The footer needs the postal address the law asks for.";
  }
  if (lines.length < 3) {
    return "Write the street, the city with its postal code and the country, each on its own line.";
  }
  return "";
}

/** listLines: a list typed one item per line or separated by commas. */
export function listLines(text: string): string[] {
  return text
    .split(/[\n,]+/)
    .map((x) => x.trim())
    .filter(Boolean);
}
