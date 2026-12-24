// The texts of the scenarios (spec/scenarios/*.yaml). A test plays the
// lines of its file and nothing else: the text a person approves and the
// test that runs cannot drift apart.
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { parse } from "yaml";

export const PARTS = ["given", "when", "then"] as const;
export type Part = (typeof PARTS)[number];

interface Text {
  en: string;
  ru: string;
}

export interface Spec extends Record<Part, Text[]> {
  id: string;
  title: Text;
  /** criterion: what the owner expects, in the owner's words. */
  criterion: Text;
}

const DIR = resolve(dirname(fileURLToPath(import.meta.url)), "../../spec/scenarios");

const text = (v: unknown): v is Text => typeof v === "object" && v !== null && ["en", "ru"].every((l) => typeof (v as Record<string, unknown>)[l] === "string" && (v as Record<string, string>)[l]?.trim() !== "");

export function readSpec(id: string): Spec {
  const spec = parse(readFileSync(join(DIR, `${id}.yaml`), "utf8")) as Spec;
  if (spec.id !== id) {
    throw new Error(`spec/scenarios/${id}.yaml has the id ${String(spec.id)}`);
  }
  if (!text(spec.title) || !text(spec.criterion) || !PARTS.every((p) => Array.isArray(spec[p]) && spec[p].length > 0 && spec[p].every(text))) {
    throw new Error(`spec/scenarios/${id}.yaml needs a title, a criterion and given, when and then lines, each in en and ru`);
  }
  return spec;
}

export function specIds(): string[] {
  return readdirSync(DIR).filter((f) => f.endsWith(".yaml")).map((f) => f.slice(0, -".yaml".length)).sort();
}
