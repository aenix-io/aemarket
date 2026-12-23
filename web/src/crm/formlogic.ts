// The form builder's and the CFP review's rules (crm-ux.md section 9): the
// field palette, field keys, the CRM fields a question may fill, the
// server's validation problems placed on their fields, the embed snippet,
// the reviewer's order and the blind view. Pure.

import type { FieldDef, IconName, Option } from "../ui";
import type { Form, FormField, FormFieldType, Submission, TargetKind } from "./formsApi";

export interface PaletteItem {
  id: string;
  group: "Contact" | "Company" | "Choice" | "Text" | "Special";
  label: string;
  icon: IconName;
  field: Omit<FormField, "key">;
  keywords?: string[];
}

/** PALETTE: what the builder inserts; the Contact and Company items come mapped. */
export const PALETTE: readonly PaletteItem[] = [
  { id: "name", group: "Contact", label: "Name", icon: "person", field: { label: "Name", type: "text", maps_to: "person.name" }, keywords: ["full name"] },
  { id: "first_name", group: "Contact", label: "First name", icon: "person", field: { label: "First name", type: "text", maps_to: "person.first_name" } },
  { id: "last_name", group: "Contact", label: "Last name", icon: "person", field: { label: "Last name", type: "text", maps_to: "person.last_name" } },
  { id: "email", group: "Contact", label: "Email", icon: "email", field: { label: "Work email", type: "email", required: true, maps_to: "person.email" }, keywords: ["mail"] },
  { id: "phone", group: "Contact", label: "Phone", icon: "phone", field: { label: "Phone", type: "phone", maps_to: "person.phone" } },
  { id: "linkedin", group: "Contact", label: "LinkedIn", icon: "linkedin", field: { label: "LinkedIn profile", type: "url", maps_to: "person.linkedin" } },
  { id: "job_title", group: "Contact", label: "Job title", icon: "tag", field: { label: "Job title", type: "text", maps_to: "person.title" }, keywords: ["role", "position"] },
  { id: "company", group: "Company", label: "Company", icon: "company", field: { label: "Company", type: "text", maps_to: "company.name" } },
  { id: "website", group: "Company", label: "Website", icon: "globe", field: { label: "Company website", type: "url", maps_to: "company.website" } },
  { id: "country", group: "Company", label: "Country", icon: "globe", field: { label: "Country", type: "text", maps_to: "company.country" } },
  { id: "select", group: "Choice", label: "Single choice", icon: "select", field: { label: "Choose one", type: "select", options: [{ value: "Option 1", label: "Option 1" }, { value: "Option 2", label: "Option 2" }] }, keywords: ["dropdown", "select"] },
  { id: "multiselect", group: "Choice", label: "Multiple choice", icon: "multiselect", field: { label: "Choose any", type: "multiselect", options: [{ value: "Option 1", label: "Option 1" }, { value: "Option 2", label: "Option 2" }] }, keywords: ["checkboxes"] },
  { id: "checkbox", group: "Choice", label: "Yes or no", icon: "checkbox", field: { label: "Yes or no", type: "checkbox" }, keywords: ["checkbox"] },
  { id: "text", group: "Text", label: "Short text", icon: "text", field: { label: "Question", type: "text" } },
  { id: "textarea", group: "Text", label: "Long text", icon: "textarea", field: { label: "Tell us more", type: "textarea" }, keywords: ["paragraph", "message"] },
  { id: "number", group: "Text", label: "Number", icon: "number", field: { label: "Number", type: "number" } },
  { id: "date", group: "Text", label: "Date", icon: "calendar", field: { label: "Date", type: "date" } },
  { id: "url", group: "Text", label: "Link", icon: "url", field: { label: "Link", type: "url" } },
  { id: "consent", group: "Special", label: "Consent", icon: "check", field: { label: "I agree to the privacy policy", type: "consent", required: true }, keywords: ["gdpr", "privacy", "agree"] },
  { id: "marketing_consent", group: "Special", label: "Newsletter consent", icon: "mail", field: { label: "Send me the Ænix newsletter", type: "consent" }, keywords: ["marketing", "newsletter"] },
  { id: "co_speakers", group: "Special", label: "Co-speakers", icon: "people", field: { label: "Co-speakers", type: "speakers", help: "Up to four people who give the talk with you." }, keywords: ["cfp", "panel", "speaker"] },
  { id: "hidden", group: "Special", label: "Hidden value", icon: "eye-off", field: { label: "", type: "hidden", default: "" }, keywords: ["utm", "routing"] },
];

export const PALETTE_GROUPS: readonly PaletteItem["group"][] = ["Contact", "Company", "Choice", "Text", "Special"];

/** filterPalette: the items a "/" query names, by label, id and keywords. */
export function filterPalette(query: string): PaletteItem[] {
  const q = query.trim().toLowerCase().replace(/^\//, "");
  if (!q) {
    return [...PALETTE];
  }
  const starts: PaletteItem[] = [];
  const contains: PaletteItem[] = [];
  for (const it of PALETTE) {
    const words = [it.label.toLowerCase(), it.id, ...(it.keywords ?? [])];
    if (words.some((w) => w.startsWith(q))) {
      starts.push(it);
    } else if (words.some((w) => w.includes(q))) {
      contains.push(it);
    }
  }
  return [...starts, ...contains];
}

/** fieldKey: a key for a label (lower-case letters, digits, underscores,
 *  starting with a letter), unique among the taken ones. */
export function formFieldKey(label: string, taken: Iterable<string>): string {
  const used = new Set(taken);
  let base = translit(label)
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .slice(0, 40);
  if (!/^[a-z]/.test(base)) {
    base = `field${base ? `_${base}` : ""}`;
  }
  let key = base;
  for (let i = 2; used.has(key); i++) {
    key = `${base}_${i}`;
  }
  return key;
}

const CYR: Record<string, string> = {
  а: "a", б: "b", в: "v", г: "g", д: "d", е: "e", ё: "e", ж: "zh", з: "z", и: "i", й: "y", к: "k", л: "l", м: "m", н: "n", о: "o", п: "p",
  р: "r", с: "s", т: "t", у: "u", ф: "f", х: "kh", ц: "ts", ч: "ch", ш: "sh", щ: "shch", ъ: "", ы: "y", ь: "", э: "e", ю: "yu", я: "ya", ß: "ss",
};

/** translit: Cyrillic letters and ß in Latin, for keys (like crm.go Transliterate). */
export function translit(s: string): string {
  return [...s.toLowerCase()].map((c) => CYR[c] ?? c).join("");
}

/** newField: a palette item as a field of the form, its key unique and
 *  its mapping dropped when another field already fills that target. */
export function newField(item: PaletteItem, fields: readonly FormField[]): FormField {
  const keys = fields.map((f) => f.key);
  const wanted = item.id === "marketing_consent" ? "marketing_consent" : item.field.maps_to ? item.id : item.field.label || item.id;
  const key = formFieldKey(wanted, keys);
  const taken = new Set(fields.map((f) => f.maps_to).filter(Boolean));
  const f: FormField = { ...item.field, key, options: item.field.options?.map((o) => ({ ...o })) };
  if (f.maps_to && taken.has(f.maps_to)) {
    delete f.maps_to;
  }
  return f;
}

/** insertAt: fields with one added after index (at the end for -1). */
export function insertAt(fields: readonly FormField[], f: FormField, after: number): FormField[] {
  const i = after < 0 || after >= fields.length ? fields.length : after + 1;
  return [...fields.slice(0, i), f, ...fields.slice(i)];
}

/** duplicate: a copy of the field at i right after it, with a new key and no mapping. */
export function duplicate(fields: readonly FormField[], i: number): FormField[] {
  const src = fields[i];
  const copy: FormField = { ...src, key: formFieldKey(src.key, fields.map((f) => f.key)), options: src.options?.map((o) => ({ ...o })) };
  delete copy.maps_to;
  return insertAt(fields, copy, i);
}

/** BUILTIN_TARGETS: the record fields every form may fill, with the types
 *  each accepts (pkg/sales/forms.go builtinMapsTo and builtinMapsToTypes;
 *  no entry is any type that holds text). */
export const BUILTIN_TARGETS: readonly { value: string; label: string; types?: FormFieldType[] }[] = [
  { value: "person.name", label: "Person: full name" },
  { value: "person.first_name", label: "Person: first name" },
  { value: "person.last_name", label: "Person: last name" },
  { value: "person.email", label: "Person: email", types: ["email", "hidden"] },
  { value: "person.title", label: "Person: job title" },
  { value: "person.linkedin", label: "Person: LinkedIn", types: ["url", "text", "hidden"] },
  { value: "person.phone", label: "Person: phone", types: ["phone", "text", "hidden"] },
  { value: "company.name", label: "Company: name" },
  { value: "company.website", label: "Company: website", types: ["url", "text", "hidden"] },
  { value: "company.country", label: "Company: country", types: ["text", "select", "hidden"] },
  { value: "deal.title", label: "Deal: title" },
];

const NOT_TEXT: readonly FormFieldType[] = ["consent", "checkbox", "multiselect"];

/** customAccepts mirrors pkg/sales customTypeAccepts: may a question of
 *  type ft fill a custom field of type ct. */
export function customAccepts(ct: string, ft: FormFieldType): boolean {
  if (ct === ft || ft === "hidden") {
    return ct !== "company" && ct !== "person";
  }
  switch (ct) {
    case "textarea":
      return ft === "text";
    case "text":
      return ft === "select" || ft === "url" || ft === "email" || ft === "phone";
    case "checkbox":
      return ft === "consent";
    case "money":
    case "percent":
      return ft === "number";
    case "multiselect":
      return ft === "select" || ft === "checkbox" || ft === "consent";
    case "select":
      // A tick fills a select of a single option (such as "Yes").
      return ft === "checkbox" || ft === "consent";
  }
  return false;
}

const ENTITY_LABEL: Record<string, string> = { person: "Person", company: "Company", deal: "Deal" };

/** mapsToOptions: the CRM fields a question of this type may fill on a
 *  form of this target; deal fields only when the form creates a deal or
 *  a lead, archived fields never. The current value stays listed. */
/** mapsToLabel: what a field fills in, as people read it ("Person: First
 *  name"), the stored key when it is unknown. */
export function mapsToLabel(value: string, defs: readonly FieldDef[]): string {
  const b = BUILTIN_TARGETS.find((x) => x.value === value);
  if (b) {
    return b.label;
  }
  const [entity, key] = value.split(".");
  const d = defs.find((x) => x.entity === entity && x.key === key);
  return d ? `${ENTITY_LABEL[d.entity] ?? d.entity}: ${d.label}` : value;
}

export function mapsToOptions(type: FormFieldType, defs: readonly FieldDef[], target: TargetKind, current?: string): Option[] {
  const out: Option[] = [];
  if (type === "speakers") {
    // Co-speakers become people of the deal; they fill no field.
    return out;
  }
  const deals = target === "deal" || target === "lead";
  for (const b of BUILTIN_TARGETS) {
    if (b.value.startsWith("deal.") && !deals) {
      continue;
    }
    if (b.types ? !b.types.includes(type) : NOT_TEXT.includes(type)) {
      continue;
    }
    out.push({ value: b.value, label: b.label });
  }
  for (const d of defs) {
    if (d.archived || (d.entity === "deal" && !deals) || !customAccepts(d.type, type)) {
      continue;
    }
    // A tick fills a select only when it has a single option (such as "Yes").
    if ((type === "checkbox" || type === "consent") && (d.type === "select" || d.type === "multiselect") && (d.options ?? []).length !== 1) {
      continue;
    }
    out.push({ value: `${d.entity}.${d.key}`, label: `${ENTITY_LABEL[d.entity] ?? d.entity}: ${d.label}` });
  }
  if (current && !out.some((o) => o.value === current)) {
    out.push({ value: current, label: current });
  }
  return out;
}

/** FormProblems: the server's validation problems, placed. */
export interface FormProblems {
  fields: Record<string, string[]>;
  target: string[];
  general: string[];
}

const FIELD_RE = /^field (\d+) \(([^)]*)\): (.+)$/;

/** parseProblems splits a 400 invalidForm detail ("field 2 (email): …",
 *  "target: …", one per line) onto the fields it names. */
export function parseProblems(detail: string): FormProblems {
  const out: FormProblems = { fields: {}, target: [], general: [] };
  for (const raw of detail.split("\n")) {
    const line = raw.trim();
    if (!line) {
      continue;
    }
    const m = FIELD_RE.exec(line);
    if (m) {
      const key = m[2] || `#${m[1]}`;
      (out.fields[key] ??= []).push(capital(m[3]));
    } else if (line.startsWith("target: ")) {
      out.target.push(capital(line.slice(8)));
    } else {
      out.general.push(capital(line));
    }
  }
  return out;
}

function capital(s: string): string {
  const t = s.trim().replace(/[.]$/, "");
  return `${t.charAt(0).toUpperCase()}${t.slice(1)}.`;
}

/** problemCount: how many problems there are. */
export function problemCount(p: FormProblems): number {
  return Object.values(p.fields).reduce((n, xs) => n + xs.length, 0) + p.target.length + p.general.length;
}

/** embedSnippet: the two lines a site pastes to show the form. */
export function embedSnippet(origin: string, slug: string): string {
  const base = origin.replace(/\/+$/, "");
  return `<div data-aemarket-form="${slug}"></div>\n<script src="${base}/f/${slug}.js" async></script>`;
}

/** STYLE_VARS: the CSS variables a site sets to restyle an embedded form
 *  (internal/forms FormCSS) with their defaults. */
export const STYLE_VARS: readonly [string, string][] = [
  ["--aemarket-form-font", "Lato, \"Helvetica Neue\", Arial, sans-serif"],
  ["--aemarket-form-text", "#1a1f36"],
  ["--aemarket-form-muted", "#5b6275"],
  ["--aemarket-form-bg", "#fff"],
  ["--aemarket-form-field-bg", "#fff"],
  ["--aemarket-form-border", "#c9cfdb"],
  ["--aemarket-form-accent", "#0971EB"],
  ["--aemarket-form-accent-text", "#fff"],
  ["--aemarket-form-error", "#c62828"],
  ["--aemarket-form-radius", "8px"],
  ["--aemarket-form-gap", "16px"],
  ["--aemarket-form-max-width", "560px"],
];

/** styleSnippet: the variables as a CSS rule to copy. */
export function styleSnippet(): string {
  return `.my-form-wrapper {\n${STYLE_VARS.map(([k, v]) => `  ${k}: ${v};`).join("\n")}\n}`;
}

/** DARK_FORM_CSS: the site's dark scheme for the preview's Dark toggle. */
export const DARK_FORM_CSS =
  "body{--aemarket-form-page-bg:#0f1115;--aemarket-form-bg:#1c2029;--aemarket-form-field-bg:#171a21;--aemarket-form-text:#e6e8ec;--aemarket-form-muted:#9ba3b0;--aemarket-form-border:#3a4250;--aemarket-form-accent:#3b8cf0}";

/** previewDoc: the rendered page for the sandboxed preview iframe, with
 *  the dark scheme when asked; links do not navigate the builder. */
export function previewDoc(html: string, dark: boolean): string {
  const extra = `<base target="_blank"><style>${dark ? DARK_FORM_CSS : ""}</style>`;
  return html.includes("</head>") ? html.replace("</head>", `${extra}</head>`) : extra + html;
}

/** emptyForm: a new form's starting definition. */
export function emptyForm(title: string, language = "en"): Form {
  const slug = slugOf(title);
  return {
    slug,
    title,
    language,
    active: false,
    target: { kind: "lead" },
    fields: [
      { key: "name", label: "Name", type: "text", required: true, maps_to: "person.name" },
      { key: "email", label: "Work email", type: "email", required: true, maps_to: "person.email" },
      { key: "company", label: "Company", type: "text", maps_to: "company.name" },
    ],
  };
}

/** slugOf: a form address from a title. */
export function slugOf(title: string): string {
  return (
    title
      .normalize("NFKD")
      .replace(/[\u0300-\u036f]/g, "")
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "")
      .slice(0, 60) || "form"
  );
}

/** sameForm: whether two definitions are equal (the draft has unpublished changes otherwise). */
export function sameForm(a: Form, b: Form): boolean {
  return JSON.stringify(normalize(a)) === JSON.stringify(normalize(b));
}

function normalize(f: Form): unknown {
  const clean = (o: Record<string, unknown>): Record<string, unknown> => {
    const out: Record<string, unknown> = {};
    for (const k of Object.keys(o).sort()) {
      const v = o[k];
      if (v === undefined || v === "" || v === false || (Array.isArray(v) && v.length === 0)) {
        continue;
      }
      out[k] = Array.isArray(v) ? v.map((x) => (x && typeof x === "object" ? clean(x as Record<string, unknown>) : x)) : v && typeof v === "object" ? clean(v as Record<string, unknown>) : v;
    }
    return out;
  };
  const { id: _i, created_at: _c, created_by: _b, ...rest } = f as Form & { path?: string; submissions?: number; new?: number; spam?: number };
  const r = rest as Record<string, unknown>;
  delete r.path;
  delete r.submissions;
  delete r.new;
  delete r.spam;
  // What the server counts and records, not the definition.
  delete r.held;
  delete r.warnings;
  delete r.closed;
  delete r.proposals;
  delete r.review_closed_at;
  delete r.review_closed_by;
  return clean(r);
}

/** answerText: an answer as one line of text. */
export function answerText(v: unknown): string {
  if (v === null || v === undefined) {
    return "";
  }
  if (Array.isArray(v)) {
    return v.map(answerText).filter(Boolean).join(", ");
  }
  if (typeof v === "boolean") {
    return v ? "Yes" : "No";
  }
  if (typeof v === "object") {
    // A co-speaker: { name, email, bio }.
    const o = v as Record<string, unknown>;
    if (typeof o.name === "string") {
      return typeof o.email === "string" && o.email ? `${o.name} (${o.email})` : o.name;
    }
    return JSON.stringify(v);
  }
  return String(v);
}

// ---- CFP review ----

/** hash32: a small stable string hash (FNV-1a). */
function hash32(s: string): number {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return h >>> 0;
}

/** reviewOrder: the submissions in an order of their own for each
 *  reviewer, so early ones do not get all the attention; stable across
 *  reloads. */
export function reviewOrder(ids: readonly string[], reviewer: string): string[] {
  return [...ids].sort((a, b) => hash32(`${reviewer}:${a}`) - hash32(`${reviewer}:${b}`) || (a < b ? -1 : 1));
}

/** nextUnscored: the first id after `from` (wrapping) the reviewer has not scored. */
export function nextUnscored(order: readonly string[], scored: ReadonlySet<string>, from: string | null): string | null {
  const n = order.length;
  const start = from ? order.indexOf(from) : -1;
  for (let k = 1; k <= n; k++) {
    const id = order[(start + k + n) % n];
    if (!scored.has(id)) {
      return id;
    }
  }
  return null;
}

/** IDENTITY_TARGETS: what blind review hides from reviewers. */
const IDENTITY_PREFIXES = ["person.", "company."];

/** isIdentityField: a question that tells who the speaker is (name,
 *  email, company, links, phone), hidden in blind review. */
export function isIdentityField(f: FormField): boolean {
  if (f.maps_to && IDENTITY_PREFIXES.some((p) => f.maps_to?.startsWith(p))) {
    return true;
  }
  if (f.type === "email" || f.type === "phone" || f.type === "speakers") {
    return true;
  }
  return /(name|email|linkedin|company|bio|twitter|github|phone|previous|speaker|co_speaker)/.test(f.key);
}

/** speakerLabels: "Speaker N" per submission, numbered by submission time. */
export function speakerLabels(subs: readonly Pick<Submission, "id" | "at">[]): Map<string, string> {
  const sorted = [...subs].sort((a, b) => (a.at < b.at ? -1 : a.at > b.at ? 1 : a.id < b.id ? -1 : 1));
  return new Map(sorted.map((s, i) => [s.id, `Speaker ${i + 1}`]));
}

/** titleOf: a submission's headline: the field mapped to the deal title,
 *  a field named like a title, or the form's name. */
export function titleOf(form: Form, s: Pick<Submission, "answers">): string {
  const byMap = form.fields.find((f) => f.maps_to === "deal.title");
  const byKey = form.fields.find((f) => /title/.test(f.key) && !/job/.test(f.key));
  for (const f of [byMap, byKey]) {
    const v = f ? answerText(s.answers[f.key]) : "";
    if (v) {
      return v;
    }
  }
  return form.title;
}

export type TalkFacet = "track" | "format" | "topics";

const FACET: Record<TalkFacet, { target: RegExp; key: RegExp }> = {
  track: { target: /^deal\.track$/, key: /track/ },
  format: { target: /^deal\.session_format$/, key: /format/ },
  topics: { target: /^deal\.topic/, key: /topic/ },
};

/** talkFacet: a talk's track, format or topics: the question that fills the
 *  deal field of that name, else one keyed like it. */
export function talkFacet(form: Form, s: Pick<Submission, "answers">, facet: TalkFacet): string {
  const by = FACET[facet];
  const f = form.fields.find((x) => by.target.test(x.maps_to ?? "")) ?? form.fields.find((x) => by.key.test(x.key));
  return f ? answerText(s.answers[f.key]) : "";
}

/** talkMinutes: the length a format names ("Lightning talk (~10 min)"), 30 without one. */
export function talkMinutes(format: string): number {
  const m = /(\d+)\s*(?:min|мин)/i.exec(format);
  return m ? Number(m[1]) : 30;
}

/** notifyProblem: what is wrong with an entry of the notify list: a login,
 *  or an email address (checkNotify, pkg/sales/forms.go). "" when it is fine. */
export function notifyProblem(entry: string): string {
  const e = entry.trim().replace(/^oidc:/, "");
  if (e.includes("@")) {
    return /^[^\s@<>,;"]+@[^\s@<>,;".]+(\.[^\s@<>,;".]+)+$/.test(e) ? "" : `${entry} is not an email address.`;
  }
  return !e || /[\s<>,;]/.test(e) ? `"${entry}" is neither a login nor an email address.` : "";
}

/** RECEIPT_TEXT: a receipt for a call for papers, to start from. */
export const RECEIPT_TEXT = {
  subject: "{form}: we received your proposal",
  body: "Hello {name},\n\nthank you for your proposal. It has arrived, and the program committee will read it.\n\nYou can change it until the deadline here: {edit_link}\n\nThe program committee",
};

/** SCORE_LABEL: what each score means to a reviewer. */
export const SCORE_LABEL: Record<number, string> = { 1: "Reject", 2: "Weak", 3: "Maybe", 4: "Good", 5: "Must have" };

/** aoeInput: a deadline as the datetime-local value of Anywhere on Earth (UTC−12). */
export function aoeInput(deadline?: string): string {
  if (!deadline) {
    return "";
  }
  if (deadline.endsWith("-12:00")) {
    return deadline.slice(0, 16);
  }
  const t = Date.parse(deadline);
  return Number.isNaN(t) ? "" : new Date(t - 12 * 3600_000).toISOString().slice(0, 16);
}

/** What the Reviewer role allows, how the review is blind and how
 *  conflicts of interest are handled: one sentence each, shown in Settings
 *  and on the Review tab. The conflict rule is ReviewerConflict's
 *  (pkg/sales/forms_screen.go). */
export const REVIEWER_ROLE_TEXT = "Reviewer is a role in Access: a reviewer scores only the calls for papers whose Settings name them and sees nothing else of the CRM.";
export const BLIND_TEXT = "The review is blind: reviewers never see the speakers' names, companies or contacts, and the admins see them only after the review is closed.";
export const CONFLICT_TEXT = "A talk leaves a reviewer's list when they declare a conflict of interest with it, or when a speaker's email is on the reviewer's work domain (free mail domains do not count).";
