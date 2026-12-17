// The CRM field model as the UI kit sees it: the JSON shapes of FieldDef,
// Option, LayoutSection and Layout from pkg/sales/crm.go. Kept here so the
// kit has no dependency on the screens' types.

/** FieldType mirrors pkg/sales/crm.go FieldTypes (custom field types). */
export type FieldType =
  | "text"
  | "textarea"
  | "number"
  | "money"
  | "percent"
  | "date"
  | "select"
  | "multiselect"
  | "checkbox"
  | "url"
  | "email"
  | "phone"
  | "company"
  | "person";

/** FIELD_TYPES in the order of crm.go FieldTypes. */
export const FIELD_TYPES: readonly FieldType[] = [
  "text",
  "textarea",
  "number",
  "money",
  "percent",
  "date",
  "select",
  "multiselect",
  "checkbox",
  "url",
  "email",
  "phone",
  "company",
  "person",
];

/** The eight option hues of crm-ux.md section 2.4. */
export type Hue = "gray" | "blue" | "teal" | "green" | "yellow" | "orange" | "red" | "purple";

export const HUES: readonly Hue[] = ["gray", "blue", "teal", "green", "yellow", "orange", "red", "purple"];

export interface Option {
  value: string;
  label: string;
  color?: string;
  /** hint: one line under the label saying what the option means. */
  hint?: string;
}

export type FieldEntity = "company" | "person" | "deal";

export interface FieldDef {
  key: string;
  entity: FieldEntity;
  label: string;
  type: FieldType;
  options?: Option[];
  required?: boolean;
  help?: string;
  archived?: boolean;
  pipedrive_key?: string;
  created_at?: string;
  created_by?: string;
}

export interface LayoutSection {
  title: string;
  collapsed?: boolean;
  fields: string[];
  hidden?: string[];
}

export interface Layout {
  entity: FieldEntity;
  sections: LayoutSection[];
}

/** Money is an amount in minor-free decimal units with an ISO currency. */
export interface Money {
  amount: number | null;
  currency: string;
}

/** A related record shown as a chip (company or person fields). */
export interface RecordRef {
  id: string;
  name: string;
  kind: "company" | "person" | "deal";
}

/** FieldValue is any value a field of one of the types can hold. */
export type FieldValue = string | number | boolean | string[] | Money | null | undefined;

/** fieldKey makes a stable key from a label, like crm.go FieldKey. */
export function fieldKey(label: string): string {
  let k = label
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "");
  if (k.length > 40) {
    k = k.slice(0, 40).replace(/_+$/, "");
  }
  return k || "field";
}

/** hueOf reads an option color as one of the eight hues, gray otherwise. */
export function hueOf(color: string | undefined): Hue {
  return (HUES as readonly string[]).includes(color ?? "") ? (color as Hue) : "gray";
}
