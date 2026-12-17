import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { HELP, HELP_PAGE } from "./help";
import { HELP as HELP_EN } from "./help.en";
import { HELP_PAGE as HELP_PAGE_EN } from "./help-page.en";
import { HELP_PAGE as HELP_PAGE_RU } from "./help-page.ru";
import { HELP as HELP_RU } from "./help.ru";

/** The keys built at run time rather than written out: one per action group. */
const ACTION_KINDS = ["act_now", "cfp", "push", "deal_due", "deal_stale", "approve", "linkedin_task", "sequence_task", "write", "connect", "invite_guest", "share", "ping", "engage", "start", "news", "update"];
const PEOPLE_ROWS = ["role", "stage", "touches", "next", "quiet", "act"];

const CYRILLIC = /[\u0400-\u04FF]/;

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) {
      return sources(path);
    }
    return /\.tsx?$/.test(name) && !/\.test\.tsx?$/.test(name) && !name.startsWith("help") ? [path] : [];
  });
}

/** placedKeys: the literal ids of HelpTip, of help props and of legend items. */
function placedKeys(): Set<string> {
  const used = new Set<string>();
  for (const file of sources(join(__dirname))) {
    const text = readFileSync(file, "utf8");
    for (const m of text.matchAll(/\b(?:id|help)(?:=|:\s*)"([a-z0-9_]+(?:\.[a-z0-9_]+)+)"/g)) {
      used.add(m[1]);
    }
  }
  return used;
}

/** usedKeys: every key of the table written out as a string anywhere in the interface (a numField passes its key positionally), and the built ones. */
function usedKeys(table: Readonly<Record<string, string>>): Set<string> {
  const used = new Set<string>();
  const all = sources(join(__dirname))
    .map((f) => readFileSync(f, "utf8"))
    .join("\n");
  for (const k of Object.keys(table)) {
    if (all.includes(`"${k}"`)) {
      used.add(k);
    }
  }
  for (const k of ACTION_KINDS) {
    used.add(`actions.group.${k}`);
  }
  for (const k of PEOPLE_ROWS) {
    used.add(`company.people.col.${k}`);
  }
  return used;
}

describe("the help keys", () => {
  const keys = Object.keys(HELP);

  it("are the English texts", () => {
    expect(HELP).toBe(HELP_EN);
    expect(HELP_PAGE).toBe(HELP_PAGE_EN);
  });

  it("has a text slot for every mark the interface places", () => {
    expect([...placedKeys()].filter((k) => !(k in HELP))).toEqual([]);
  });

  it("places a mark for every key", () => {
    const used = usedKeys(HELP);
    expect(keys.filter((k) => !used.has(k))).toEqual([]);
  });

  it("are dotted lower-case ids", () => {
    expect(keys.filter((k) => !/^[a-z0-9_]+(\.[a-z0-9_]+)+$/.test(k))).toEqual([]);
  });
});

describe("the English help", () => {
  it("has every key of the Russian help, and adds only keys the interface uses", () => {
    expect(Object.keys(HELP_RU).filter((k) => !(k in HELP_EN))).toEqual([]);
    const used = usedKeys(HELP_EN);
    expect(Object.keys(HELP_EN).filter((k) => !(k in HELP_RU) && !used.has(k))).toEqual([]);
  });

  it("writes every mark in English: no Cyrillic, no empty text, full sentences", () => {
    for (const [k, text] of Object.entries(HELP_EN)) {
      expect(CYRILLIC.test(text), k).toBe(false);
      expect(text.trim(), k).not.toBe("");
      expect(text.trim(), k).toMatch(/^[A-Z0-9“"[{]/);
      expect(text.trim(), k).toMatch(/[.”]$/);
      expect(text, k).not.toMatch(/!/);
    }
  });

  it("hands companies over to the CRM, not to Pipedrive", () => {
    expect(HELP_EN["company.push"]).toContain("CRM");
    expect(HELP_EN["company.push"]).toContain("Where deals start");
    expect(HELP_EN["company.push"]).not.toContain("Pipedrive");
    expect(HELP_EN["actions.group.push"]).toContain("Create deal");
    expect(HELP_EN["nav.pipeline"]).toContain("CRM");
    expect(HELP_EN["nav.pipeline"]).not.toContain("Pipedrive");
  });

  it("uses the interface's words: Rotting, Gone quiet, and no module called sales", () => {
    expect(HELP_EN["actions.group.deal_stale"]).toMatch(/rotting/i);
    expect(HELP_EN["actions.group.ping"]).toMatch(/gone quiet/i);
    for (const [k, text] of Object.entries(HELP_EN)) {
      expect(text, k).not.toMatch(/\bactivities\b|\bsales module\b|\bsilently\b/i);
    }
  });
});

describe("the English Help page", () => {
  const ids = HELP_PAGE_EN.map((s) => s.id);

  it("has unique ids and every section of the Russian guide", () => {
    expect(new Set(ids).size).toBe(ids.length);
    expect(HELP_PAGE_RU.map((s) => s.id).filter((id) => !ids.includes(id))).toEqual([]);
  });

  it("covers the CRM and the other sections of the sidebar", () => {
    for (const id of ["deals", "crm-records", "tasks", "mail", "dashboards", "crm-settings", "sequences", "mailboxes", "campaigns", "forms", "content", "k8s-blog"]) {
      expect(ids).toContain(id);
    }
  });

  it("is written in English, with every section titled and filled", () => {
    for (const s of HELP_PAGE_EN) {
      expect(CYRILLIC.test(s.title + s.body), s.id).toBe(false);
      expect(s.title.trim(), s.id).not.toBe("");
      expect(s.body.trim(), s.id).toMatch(/\.$/);
      expect(s.body, s.id).not.toMatch(/!|\bactivities\b|\bsilently\b/i);
    }
  });

  it("says where deals go: into the CRM, with Pipedrive only read for the import", () => {
    const body = (id: string) => HELP_PAGE_EN.find((s) => s.id === id)?.body ?? "";
    expect(body("company")).toContain("Where deals start");
    expect(body("company")).not.toContain("Pipedrive");
    expect(body("pipeline")).toContain("CRM");
    expect(body("pipeline")).not.toContain("Pipedrive");
    expect(body("sources")).toMatch(/Pipedrive is only read/);
    expect(body("deals")).toMatch(/rotting/);
    expect(body("tasks")).toContain("time zone");
  });
});
