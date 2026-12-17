import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { HELP } from "./help.ru";

/** The keys built at run time rather than written out: one per action group. */
const ACTION_KINDS = ["act_now", "cfp", "push", "approve", "linkedin_task", "sequence_task", "write", "connect", "invite_guest", "share", "ping", "engage", "start", "news", "update"];
const PEOPLE_ROWS = ["role", "stage", "touches", "next", "quiet", "act"];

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

/** usedKeys: every key written out as a string anywhere in the interface (a numField passes its key positionally), and the built ones. */
function usedKeys(): Set<string> {
  const used = new Set<string>();
  const all = sources(join(__dirname))
    .map((f) => readFileSync(f, "utf8"))
    .join("\n");
  for (const k of Object.keys(HELP)) {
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
  const used = usedKeys();
  const keys = Object.keys(HELP);

  it("has a text slot for every mark the interface places", () => {
    expect([...placedKeys()].filter((k) => !(k in HELP))).toEqual([]);
  });

  it("places a mark for every key", () => {
    expect(keys.filter((k) => !used.has(k))).toEqual([]);
  });

  it("are dotted lower-case ids", () => {
    expect(keys.filter((k) => !/^[a-z0-9_]+(\.[a-z0-9_]+)+$/.test(k))).toEqual([]);
  });
});
