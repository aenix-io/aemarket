import { describe, expect, it } from "vitest";

import type { MailboxView } from "./mailApi";
import { firstReadText, syncedText } from "./maillogic";

const box = (mine: boolean, backfill?: MailboxView["sync"]["backfill"]) => ({ mine, sync: { mailbox_id: "m", backfill } }) as MailboxView;
const running = { done: 1200, total: 5000, started_at: "2026-12-01T10:00:00Z" };

describe("the first read of a mailbox", () => {
  it("shows its progress", () => {
    expect(firstReadText(running)).toBe("Reading earlier mail: 1,200 of 5,000 messages");
  });
  it("is not called up to date while it runs", () => {
    expect(syncedText([box(true, running)])).toContain("still being read");
    expect(syncedText([box(true), box(false, running)])).toBe("Mail is up to date.");
  });
});
