import { describe, expect, it } from "vitest";

import { importReady } from "../screens/Import";
import { erasureSummary } from "./PersonCompliance";

describe("data subject requests and legal basis", () => {
  it("says what an erasure removed", () => {
    expect(erasureSummary("Eve Example", { person_id: "p1", submissions: 2, recipients: 1, notes: 0 })).toBe(
      "Eve Example is erased with 2 form submissions, 1 campaign recipient entry. The address stays only as a hash on the suppression list, so it is never mailed again.",
    );
    expect(erasureSummary("Eve", { person_id: "p1" })).toMatch(/^Eve is erased\. /);
  });

  it("imports only with a legal basis and its source", () => {
    expect(importReady("", "")).toBe(false);
    expect(importReady("legitimate_interest", " ")).toBe(false);
    expect(importReady("legitimate_interest", "KubeCon booth")).toBe(true);
    expect(importReady("none", "")).toBe(true);
  });
});
