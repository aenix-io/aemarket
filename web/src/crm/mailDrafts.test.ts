import { beforeEach, describe, expect, it } from "vitest";

import { clearDraft, loadDraft, saveDraft, settleOutcome, threadDraftKey } from "./mailDrafts";

// The tests run without a browser: a Map stands in for localStorage.
function memoryStorage(): Storage {
  const m = new Map<string, string>();
  return {
    get length() {
      return m.size;
    },
    clear: () => m.clear(),
    getItem: (k) => m.get(k) ?? null,
    key: (i) => [...m.keys()][i] ?? null,
    removeItem: (k) => void m.delete(k),
    setItem: (k, v) => void m.set(k, String(v)),
  };
}

describe("mail drafts", () => {
  beforeEach(() => {
    (globalThis as { window?: unknown }).window = { localStorage: memoryStorage() };
  });

  it("keeps a draft until it is cleared", () => {
    const key = threadDraftKey("t1", "reply");
    saveDraft(key, { from: "mb1", to: "anna@acme.com", cc: "", subject: "Re: Pricing", body: "Here it is" });
    expect(loadDraft(key)).toEqual({ from: "mb1", to: "anna@acme.com", cc: "", subject: "Re: Pricing", body: "Here it is" });
    clearDraft(key);
    expect(loadDraft(key)).toBeNull();
  });

  it("drops an empty draft and survives junk", () => {
    saveDraft("new", { from: "mb1", to: "x@y.z", cc: "", subject: " ", body: "" });
    expect(loadDraft("new")).toBeNull();
    window.localStorage.setItem("aemarket:mail-draft:new", "{not json");
    expect(loadDraft("new")).toBeNull();
  });

  it("reads the outcome of the status polls", () => {
    expect(settleOutcome(["pending", "sending", "sent"])).toBe("sent");
    expect(settleOutcome(["pending", "failed"])).toBe("failed");
    expect(settleOutcome(["pending", null, null])).toBe("unknown");
  });
});
