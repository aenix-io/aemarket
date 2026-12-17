// Editing a record card's layout in place (crm-ux.md 6.3, 6.5): moving fields
// within and between sections, moving sections, hiding and showing fields,
// adding, renaming and deleting sections, and adding a field by name. Every
// function returns a new Layout (pkg/sales/crm.go Layout). Pure.

import { fieldKey, type FieldDef, type FieldEntity, type FieldType, type Layout, type LayoutSection, type Option } from "./types";

function clone(l: Layout): Layout {
  return { ...l, sections: l.sections.map((s) => ({ ...s, fields: s.fields.slice(), hidden: s.hidden?.slice() })) };
}

/** locate: the section and index of a field, or null. */
export function locate(l: Layout, key: string): { section: number; index: number } | null {
  for (let s = 0; s < l.sections.length; s++) {
    const i = l.sections[s].fields.indexOf(key);
    if (i >= 0) {
      return { section: s, index: i };
    }
  }
  return null;
}

/** moveField puts a field into a section at an index counted without the
 *  field itself (what a drop reports). */
export function moveField(l: Layout, key: string, section: number, index: number): Layout {
  const out = clone(l);
  const at = locate(out, key);
  if (!at || !out.sections[section]) {
    return l;
  }
  out.sections[at.section].fields.splice(at.index, 1);
  const dest = out.sections[section].fields;
  dest.splice(Math.max(0, Math.min(index, dest.length)), 0, key);
  return out;
}

/** nudgeField: ⌥↑ / ⌥↓ moves a field one row within its section. */
export function nudgeField(l: Layout, key: string, delta: -1 | 1): Layout {
  const at = locate(l, key);
  if (!at) {
    return l;
  }
  const n = l.sections[at.section].fields.length;
  const to = at.index + delta;
  if (to < 0 || to >= n) {
    return l;
  }
  return moveField(l, key, at.section, to);
}

/** hopField: ⌥⇧↑ moves a field to the end of the previous section, ⌥⇧↓ to
 *  the start of the next one. */
export function hopField(l: Layout, key: string, delta: -1 | 1): Layout {
  const at = locate(l, key);
  if (!at) {
    return l;
  }
  const to = at.section + delta;
  if (to < 0 || to >= l.sections.length) {
    return l;
  }
  return moveField(l, key, to, delta < 0 ? l.sections[to].fields.length : 0);
}

export function moveSection(l: Layout, from: number, to: number): Layout {
  const out = clone(l);
  const [s] = out.sections.splice(from, 1);
  out.sections.splice(Math.max(0, Math.min(to, out.sections.length)), 0, s);
  return out;
}

/** hideField removes a field from its section's rows and keeps it in the
 *  section's hidden list, so "Show in layout" puts it back there. */
export function hideField(l: Layout, key: string): Layout {
  const at = locate(l, key);
  if (!at) {
    return l;
  }
  const out = clone(l);
  const s = out.sections[at.section];
  s.fields.splice(at.index, 1);
  s.hidden = [...(s.hidden ?? []), key];
  return out;
}

/** showField moves a hidden field back to the end of the section that hid
 *  it, or of the last section. */
export function showField(l: Layout, key: string): Layout {
  const out = clone(l);
  let target = out.sections.findIndex((s) => s.hidden?.includes(key));
  if (target >= 0) {
    out.sections[target].hidden = out.sections[target].hidden?.filter((k) => k !== key);
  } else {
    target = out.sections.length - 1;
  }
  if (target < 0 || locate(out, key)) {
    return out;
  }
  out.sections[target].fields.push(key);
  return out;
}

/** hiddenFields: every hidden field of the layout, in section order. */
export function hiddenFields(l: Layout): string[] {
  return l.sections.flatMap((s) => s.hidden ?? []);
}

export function addSection(l: Layout, at: number, title: string): Layout {
  const out = clone(l);
  out.sections.splice(Math.max(0, Math.min(at, out.sections.length)), 0, { title, fields: [] });
  return out;
}

export function renameSection(l: Layout, i: number, title: string): Layout {
  const out = clone(l);
  if (out.sections[i]) {
    out.sections[i].title = title;
  }
  return out;
}

export function toggleCollapsed(l: Layout, i: number): Layout {
  const out = clone(l);
  if (out.sections[i]) {
    out.sections[i].collapsed = !out.sections[i].collapsed;
  }
  return out;
}

/** deleteSection: its fields (shown and hidden) move to the section above, or
 *  below for the first one; the last section cannot be deleted. */
export function deleteSection(l: Layout, i: number): Layout {
  if (l.sections.length < 2 || !l.sections[i]) {
    return l;
  }
  const out = clone(l);
  const [gone] = out.sections.splice(i, 1);
  const to: LayoutSection = out.sections[i === 0 ? 0 : i - 1];
  if (i === 0) {
    to.fields = [...gone.fields, ...to.fields];
  } else {
    to.fields = [...to.fields, ...gone.fields];
  }
  if (gone.hidden?.length) {
    to.hidden = [...(to.hidden ?? []), ...gone.hidden];
  }
  return out;
}

/** uniqueKey: fieldKey of the label, with _2, _3… when taken. */
export function uniqueKey(label: string, taken: Iterable<string>): string {
  const used = new Set(taken);
  const base = fieldKey(label);
  if (!used.has(base)) {
    return base;
  }
  for (let n = 2; ; n++) {
    const k = `${base}_${n}`;
    if (!used.has(k)) {
      return k;
    }
  }
}

export interface NewField {
  label: string;
  type: FieldType;
  options?: Option[];
  help?: string;
  required?: boolean;
  section: number;
  /** index: the position in the section; the end when omitted. */
  index?: number;
}

/** addField makes the FieldDef and places it in the layout. */
export function addField(l: Layout, defs: FieldDef[], entity: FieldEntity, nf: NewField): { layout: Layout; def: FieldDef } {
  const key = uniqueKey(nf.label, [...defs.map((d) => d.key), ...l.sections.flatMap((s) => [...s.fields, ...(s.hidden ?? [])])]);
  const def: FieldDef = { key, entity, label: nf.label.trim(), type: nf.type };
  if (nf.options?.length) {
    def.options = nf.options;
  }
  if (nf.help?.trim()) {
    def.help = nf.help.trim();
  }
  if (nf.required) {
    def.required = true;
  }
  const out = clone(l);
  if (out.sections.length === 0) {
    out.sections.push({ title: "Details", fields: [] });
  }
  const s = out.sections[Math.max(0, Math.min(nf.section, out.sections.length - 1))];
  s.fields.splice(nf.index === undefined ? s.fields.length : Math.max(0, Math.min(nf.index, s.fields.length)), 0, key);
  return { layout: out, def };
}

/** optionsFromText: pasted lines become options, one per non-empty line,
 *  with the eight hues in turn; duplicates are dropped. */
export function optionsFromText(text: string, existing: Option[] = []): Option[] {
  const hues = ["blue", "teal", "green", "yellow", "orange", "red", "purple", "gray"];
  const out = existing.slice();
  for (const line of text.split(/\r?\n/)) {
    const label = line.trim();
    if (!label || out.some((o) => o.label.toLowerCase() === label.toLowerCase())) {
      continue;
    }
    out.push({ value: uniqueKey(label, out.map((o) => o.value)), label, color: hues[out.length % hues.length] });
  }
  return out;
}
