// One-to-one email templates: the client, and filling a template's merge
// fields from the deal or person it is written to. Pure apart from the
// client, for tests.

import { useEffect, useState } from "react";

import { request } from "../api";

export interface MailTemplate {
  id: string;
  name: string;
  subject?: string;
  body: string;
  pipedrive_id?: number;
  created_by?: string;
  updated_at?: string;
}

/** TEMPLATE_FIELDS: the merge fields, with what each becomes. */
export const TEMPLATE_FIELDS: { key: string; label: string }[] = [
  { key: "first_name", label: "the person's first name" },
  { key: "name", label: "the person's full name" },
  { key: "company", label: "the company" },
  { key: "deal", label: "the deal" },
  { key: "my_name", label: "your name" },
];

export interface TemplateVars {
  first_name?: string;
  name?: string;
  company?: string;
  deal?: string;
  my_name?: string;
}

/** varsFor: the merge values for a person at a company on a deal. */
export function varsFor(p: { person?: string; company?: string; deal?: string; me?: string }): TemplateVars {
  const name = (p.person ?? "").trim();
  return { first_name: name.split(/\s+/)[0] || undefined, name: name || undefined, company: p.company || undefined, deal: p.deal || undefined, my_name: p.me || undefined };
}

/** fillTemplate puts the values into {{field}} (spaces inside the braces
 *  allowed); a field without a value, or one it does not know, stays as
 *  written so the gap shows before the email goes. */
export function fillTemplate(text: string, vars: TemplateVars): string {
  return text.replace(/\{\{\s*([a-z_]+)\s*\}\}/g, (m, k: string) => {
    const v = (vars as Record<string, string | undefined>)[k];
    return v && v.trim() ? v.trim() : m;
  });
}

/** unfilled: the merge fields a text still has, so the sender sees them. */
export function unfilled(text: string): string[] {
  const out: string[] = [];
  for (const m of text.matchAll(/\{\{\s*([a-z_]+)\s*\}\}/g)) {
    if (!out.includes(m[1])) {
      out.push(m[1]);
    }
  }
  return out;
}

const enc = encodeURIComponent;

export const templatesApi = {
  list: () => request<MailTemplate[]>("GET", "/api/crm/mail-templates"),
  create: (t: Omit<MailTemplate, "id">) => request<MailTemplate>("POST", "/api/crm/mail-templates", t),
  update: (t: MailTemplate) => request<MailTemplate>("PUT", `/api/crm/mail-templates/${enc(t.id)}`, t),
  remove: (id: string) => request<void>("DELETE", `/api/crm/mail-templates/${enc(id)}`),
  importPipedrive: () => request<{ added: number; already: number }>("POST", "/api/crm/mail-templates/import-pipedrive"),
};

// The list is read once per page and shared by every composer on it.
let cached: Promise<MailTemplate[]> | null = null;

/** forgetTemplates: the next useTemplates reads the list again (after an
 *  edit in the settings). */
export function forgetTemplates() {
  cached = null;
}

/** useTemplates: the templates, [] until they arrive or when they cannot be
 *  read (a composer works without them). */
export function useTemplates(): MailTemplate[] {
  const [list, setList] = useState<MailTemplate[]>([]);
  useEffect(() => {
    let live = true;
    cached ??= templatesApi.list().catch(() => {
      cached = null;
      return [];
    });
    void cached.then((xs) => live && setList(xs));
    return () => {
      live = false;
    };
  }, []);
  return list;
}

/** filled: the templates with their merge fields filled. */
export function filled(list: readonly MailTemplate[], vars: TemplateVars): MailTemplate[] {
  return list.map((t) => ({ ...t, subject: t.subject ? fillTemplate(t.subject, vars) : t.subject, body: fillTemplate(t.body, vars) }));
}
