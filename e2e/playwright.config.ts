import { readdirSync, readFileSync } from "node:fs";

import { defineConfig } from "@playwright/test";

import { specIds } from "./lib/spec.ts";

const CI = !!process.env.CI;

// Every text of spec/scenarios is played by a test: one without a test
// would look approved and prove nothing.
const tests = new URL("./tests/", import.meta.url);
const played = new Set(
  readdirSync(tests).filter((f) => f.endsWith(".spec.ts")).flatMap((f) => [...readFileSync(new URL(f, tests), "utf8").matchAll(/^scenario\("([^"]+)"/gm)].map((m) => m[1])),
);
const unplayed = specIds().filter((id) => !played.has(id));
if (unplayed.length > 0) {
  throw new Error(`no test plays spec/scenarios: ${unplayed.join(", ")}`);
}

export default defineConfig({
  testDir: "tests",
  outputDir: "results",
  snapshotPathTemplate: "tests/controls/{projectName}/{arg}{ext}",
  fullyParallel: true,
  workers: Number(process.env.E2E_WORKERS ?? 4),
  // A scenario that passes only at the second try is reported as flaky, not
  // hidden: there is no retry.
  retries: 0,
  forbidOnly: CI,
  timeout: 60_000,
  expect: { timeout: 10_000 },
  reporter: [["list"], ["html", { open: "never", outputFolder: "report" }], ["json", { outputFile: "report/results.json" }]],
  use: {
    browserName: "chromium",
    locale: "en-GB",
    timezoneId: "UTC",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    contextOptions: { ignoreHTTPSErrors: true, reducedMotion: "reduce" },
    // The .test names of the scenarios live on this machine.
    launchOptions: { args: ["--host-resolver-rules=MAP *.test 127.0.0.1"] },
  },
  projects: [
    { name: "computer", use: { viewport: { width: 1280, height: 800 } } },
    { name: "phone", use: { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true } },
  ],
});
