import { describe, expect, it } from "vitest";

import type { Deal, TimelineEntry as DealEntry } from "./dealsApi";
import { privateThreadTitle, timelineItems } from "./records";
import { timelineItems as dealItems } from "./timeline";
import type { TimelineEntry } from "./types";

// Someone else's private thread comes from the server without its subject
// and messages (pkg/sales RedactThread); the timelines say whose it is.
const hidden = { id: "t1", subject: "", at: "2026-12-01T10:00:00Z", messages: [], owner: "kvaps", private: true };

describe("a private mail thread on a timeline", () => {
  it("names its owner and nothing of its content", () => {
    expect(privateThreadTitle("kvaps")).toBe("A private email thread of kvaps");
    expect(privateThreadTitle()).toBe("A private email thread");
    const entries: TimelineEntry[] = [{ kind: "mail", at: hidden.at, mail: hidden }];
    const [item] = timelineItems(entries, { people: new Map(), deals: new Map() }, false);
    expect(item).toMatchObject({ id: "m:t1", kind: "mail", at: hidden.at, title: "A private email thread of kvaps" });
    expect(item.body).toBeUndefined();
  });

  it("reads the same on a deal", () => {
    const entries: DealEntry[] = [{ kind: "mail", at: hidden.at, mail: hidden }];
    const names = { person: () => undefined, company: () => undefined } as unknown as Parameters<typeof dealItems>[2];
    const deal = { id: "d1", title: "Deal", stage_history: [] } as unknown as Deal;
    const items = dealItems(entries, deal, names, []);
    const mail = items.find((i) => i.id === "m:t1");
    expect(mail?.title).toBe("A private email thread of kvaps");
    expect(mail?.body).toBeUndefined();
  });
});
