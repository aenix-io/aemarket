// Field values by type (pkg/sales/crm.go FieldTypes): reading typed text into
// a value with a plain-English reason when it does not fit, the text shown
// for a value, emptiness, and the order used by sorting. Pure.

import { formatDate, parseDate, relativeDate } from "./dates";
import { formatMoney, formatNumber, parseAmount } from "./money";
import type { FieldDef, FieldType, FieldValue, Money, Option, RecordRef } from "./types";

export const TYPE_LABEL: Record<FieldType, string> = {
  text: "Text",
  textarea: "Long text",
  number: "Number",
  money: "Money",
  percent: "Percent",
  date: "Date",
  select: "Select",
  multiselect: "Multi-select",
  checkbox: "Checkbox",
  url: "URL",
  email: "Email",
  phone: "Phone",
  company: "Company",
  person: "Person",
};

export type Parsed = { ok: true; value: FieldValue } | { ok: false; reason: string };

const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/** parseInput reads what was typed into a text-like editor. An empty input
 *  is an empty value (null) for every type. */
export function parseInput(type: FieldType, text: string, today: string): Parsed {
  const s = text.trim();
  if (s === "") {
    return { ok: true, value: null };
  }
  switch (type) {
    case "text":
    case "textarea":
      return { ok: true, value: type === "text" ? s : text };
    case "number": {
      const n = parseAmount(s);
      return n === null ? { ok: false, reason: "Type a number, such as 12 or 1.5k." } : { ok: true, value: n };
    }
    case "percent": {
      const n = parseAmount(s.replace(/%$/, ""));
      if (n === null) {
        return { ok: false, reason: "Type a percentage, such as 40 or 40%." };
      }
      return n < 0 || n > 100 ? { ok: false, reason: "A percentage is between 0 and 100." } : { ok: true, value: n };
    }
    case "money": {
      const n = parseAmount(s);
      return n === null ? { ok: false, reason: "Type an amount, such as 24000 or 24k." } : { ok: true, value: n };
    }
    case "date": {
      const d = parseDate(s, today);
      return d === null ? { ok: false, reason: "This date is not clear. Try “15 Jan”, “15.01” or “next fri”." } : { ok: true, value: d };
    }
    case "email":
      return EMAIL.test(s) ? { ok: true, value: s.toLowerCase() } : { ok: false, reason: "An email address looks like name@company.com." };
    case "url": {
      const url = /^[a-z][a-z0-9+.-]*:\/\//i.test(s) ? s : `https://${s}`;
      try {
        const u = new URL(url);
        return u.hostname.includes(".") ? { ok: true, value: url } : { ok: false, reason: "A web address needs a domain, such as acme.com." };
      } catch {
        return { ok: false, reason: "A web address needs a domain, such as acme.com." };
      }
    }
    case "phone": {
      const digits = s.replace(/\D/g, "");
      return /^[+\d\s().-]+$/.test(s) && digits.length >= 5 ? { ok: true, value: s } : { ok: false, reason: "A phone number has digits, spaces and an optional +." };
    }
    case "checkbox":
      return { ok: true, value: /^(1|y|yes|true|on|x|✓)$/i.test(s) };
    case "select":
    case "multiselect":
    case "company":
    case "person":
      return { ok: true, value: s };
  }
}

export function isEmpty(v: FieldValue): boolean {
  if (v === null || v === undefined || v === "") {
    return true;
  }
  if (Array.isArray(v)) {
    return v.length === 0;
  }
  if (typeof v === "object") {
    return (v as Money).amount === null;
  }
  return false;
}

export interface FieldEnv {
  today: string;
  currency: string;
  /** records: the companies and people relation fields pick from. */
  records: RecordRef[];
  /** recordHref: where a related record's chip links to; chips are plain
   *  without it. */
  recordHref?: (ref: RecordRef) => string;
}

function optionLabel(options: Option[] | undefined, v: string): string {
  return options?.find((o) => o.value === v)?.label ?? v;
}

/** displayText: the value as plain text (cells, copy, the sheet's TSV). */
export function displayText(def: Pick<FieldDef, "type" | "options">, v: FieldValue, env: FieldEnv, relative = false): string {
  if (isEmpty(v) && def.type !== "checkbox") {
    return "";
  }
  switch (def.type) {
    case "money": {
      const m = typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Money) : { amount: Number(v), currency: env.currency };
      return formatMoney(m.amount, m.currency);
    }
    case "number":
      return formatNumber(Number(v));
    case "percent":
      return `${formatNumber(Number(v))}%`;
    case "date":
      return relative ? relativeDate(String(v), env.today) : formatDate(String(v), env.today);
    case "checkbox":
      return v ? "Yes" : "No";
    case "select":
      return optionLabel(def.options, String(v));
    case "multiselect":
      return (v as string[]).map((x) => optionLabel(def.options, x)).join(", ");
    case "company":
    case "person":
      // a list of related records (an article's people) reads as names
      return (Array.isArray(v) ? v : [String(v)]).map((x) => env.records.find((r) => r.id === x)?.name ?? x).join(", ");
    default:
      return String(v);
  }
}

/** editText: the text an editor starts with for a value. */
export function editText(type: FieldType, v: FieldValue): string {
  if (isEmpty(v)) {
    return "";
  }
  if (type === "money") {
    const m = v as Money;
    return typeof v === "number" ? String(v) : m.amount === null ? "" : String(m.amount);
  }
  return String(v);
}

/** compareValues orders two values of a field for sorting; empty values
 *  always sort last, whatever the direction (the caller flips only the
 *  non-empty comparison). */
export function compareValues(def: Pick<FieldDef, "type" | "options">, a: FieldValue, b: FieldValue, env: FieldEnv): number {
  switch (def.type) {
    case "number":
    case "percent":
      return Number(a) - Number(b);
    case "money": {
      const x = typeof a === "object" && a !== null ? (a as Money).amount ?? 0 : Number(a);
      const y = typeof b === "object" && b !== null ? (b as Money).amount ?? 0 : Number(b);
      return x - y;
    }
    case "checkbox":
      return Number(!!a) - Number(!!b);
    case "date":
      // ISO days order as strings; the shown "29 Aug" would not.
      return String(a).localeCompare(String(b));
    case "select": {
      const i = def.options?.findIndex((o) => o.value === a) ?? -1;
      const j = def.options?.findIndex((o) => o.value === b) ?? -1;
      return i - j;
    }
    default:
      return displayText(def, a, env).localeCompare(displayText(def, b, env), undefined, { numeric: true, sensitivity: "base" });
  }
}
