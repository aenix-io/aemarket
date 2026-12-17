import { describe, expect, it } from "vitest";

import { CODE_TEXT, humanError, looksTechnical, sentence } from "./errors";

describe("error sentences (R9-8, R9-9)", () => {
  it("maps codes whose detail is not for people", () => {
    for (const code of Object.keys(CODE_TEXT)) {
      const text = humanError(400, code, "set AEMARKET_SMTP_HOST on the server");
      expect(text).toBe(CODE_TEXT[code]);
      expect(text).toMatch(/^[A-Z].*\.$/);
      expect(text).not.toMatch(/AEMARKET_|!/);
    }
  });

  it("turns a server fragment into a sentence", () => {
    expect(humanError(400, "invalid", "only a won or lost deal is reopened")).toBe("Only a won or lost deal is reopened.");
    expect(sentence("Amount must be a number.")).toBe("Amount must be a number.");
    expect(sentence("")).toBe("");
  });

  it("hides technical details behind a plain sentence", () => {
    expect(looksTechnical("json: cannot unmarshal string into Go struct field DealInput.amount of type float64")).toBe(true);
    expect(looksTechnical("Amount must be a number.")).toBe(false);
    expect(humanError(400, "invalid", "set AEMARKET_PUBLIC_URL or campaigns.unsubscribe_base_url in sales.yaml")).not.toContain("AEMARKET");
    expect(humanError(404, "x", "")).toBe("This was not found. It may have been deleted.");
    expect(humanError(503, "x", "dial tcp 10.0.0.1: refused")).toBe(CODE_TEXT.internal);
    expect(humanError(0, "", "")).toBe(CODE_TEXT.network);
  });
});
