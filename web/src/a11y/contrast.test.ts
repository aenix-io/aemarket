// Contrast of the design tokens, light and dark (WCAG 1.4.3 and 1.4.11):
// text 4.5:1 on every surface it sits on, control borders 3:1. The values
// are read from tokens.css itself, so a token change that breaks contrast
// fails here.

import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

const CSS = readFileSync(new URL("../ui/tokens.css", import.meta.url), "utf8");

/** block returns the hex tokens declared in the first rule whose selector
 *  starts with sel. */
function block(sel: string): Record<string, string> {
  const at = CSS.indexOf(sel + " {");
  expect(at, sel).toBeGreaterThanOrEqual(0);
  const body = CSS.slice(at, CSS.indexOf("}", at));
  const out: Record<string, string> = {};
  for (const m of body.matchAll(/(--[\w-]+):\s*(#[0-9a-fA-F]{6})\s*;/g)) {
    out[m[1]] = m[2].toLowerCase();
  }
  return out;
}

function lum(hex: string): number {
  const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
}

function contrast(a: string, b: string): number {
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}

const LIGHT = block(":root");
const DARK = { ...LIGHT, ...block(':root[data-theme="dark"]') };
const SYSTEM_DARK = { ...LIGHT, ...block("  :root:not([data-theme])") };

const SURFACES = ["--bg", "--bg-subtle", "--bg-raised", "--bg-hover"];
const TEXT = ["--fg", "--fg-muted", "--fg-faint", "--accent-fg"];

describe.each([
  ["light", LIGHT],
  ["dark", DARK],
  ["dark by the system setting", SYSTEM_DARK],
])("the %s theme", (_name, t) => {
  it.each(TEXT)("keeps %s at 4.5:1 on every surface", (fg) => {
    for (const bg of SURFACES) {
      expect(contrast(t[fg], t[bg]), `${fg} on ${bg}`).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("keeps control borders at 3:1 on every surface", () => {
    for (const bg of SURFACES) {
      expect(contrast(t["--line-control"], t[bg]), `--line-control on ${bg}`).toBeGreaterThanOrEqual(3);
    }
  });

  it("keeps white text on filled accent, danger and success at 4.5:1", () => {
    expect(contrast(t["--on-accent"], t["--accent-fill"])).toBeGreaterThanOrEqual(4.5);
    const danger = t["--danger-emphasis"] ?? t["--danger"];
    const success = t["--success-emphasis"] ?? t["--success"];
    expect(contrast("#ffffff", danger), "on --danger-emphasis").toBeGreaterThanOrEqual(4.5);
    expect(contrast("#ffffff", success), "on --success-emphasis").toBeGreaterThanOrEqual(4.5);
  });
});

it("gives the dark theme the same values whether chosen or from the system", () => {
  for (const k of ["--fg-faint", "--line-control", "--accent-fill", "--accent-fg", "--fg-muted", "--bg", "--danger-emphasis", "--success-emphasis"]) {
    expect(SYSTEM_DARK[k], k).toBe(DARK[k]);
  }
});
