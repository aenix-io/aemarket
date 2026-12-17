import { describe, expect, it } from "vitest";

import { CODE_FALLBACK, CODE_TEXT, humanError, looksTechnical, sentence } from "./errors";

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

describe("the reliability codes", () => {
  it("say what happened without server internals", () => {
    expect(humanError(503, "mailNotHeld", "mail journal: open /var/x: permission denied")).toBe("The server could not keep the message for sending, so nothing was sent. Try again.");
    expect(humanError(503, "noStateDir", "the server keeps no state directory")).toMatch(/^The server has no place/);
    expect(humanError(410, "undoExpired", "This change is older than 7 days and can no longer be undone.")).toBe("This change is older than 7 days and can no longer be undone.");
  });
});

describe("sending and data subject request codes", () => {
  it("keep the server's sentence and fall back to their own", () => {
    expect(humanError(409, "sendingHeld", "Sending is on hold because complaints are at 50%. An admin resumes it on the Deliverability screen.")).toContain("complaints are at 50%");
    expect(humanError(409, "sendingHeld", "")).toBe(CODE_FALLBACK.sendingHeld);
    expect(humanError(403, "adminRequired", "")).toBe(CODE_FALLBACK.adminRequired);
    expect(humanError(409, "notHeld", "sending is not on hold")).toBe(CODE_TEXT.notHeld);
    for (const t of [...Object.values(CODE_FALLBACK), CODE_TEXT.noSeeds, CODE_TEXT.erased]) {
      expect(t).toBe(sentence(t));
    }
  });
});
