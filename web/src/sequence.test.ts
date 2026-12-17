import { describe, expect, it } from "vitest";

import { conditionWords, eventLabel, sequenceStatusLabel, stepKind, stepWords, templateOptOutMissing } from "./sequence";

describe("sequence words", () => {
  it("reads the design's switch condition aloud", () => {
    expect(conditionWords({ any: [{ no_reply_after: "10d" }, { bounced: true }, { person_left: true }] })).toBe(
      "no reply 10d after our email or the address bounced or the person left",
    );
    expect(conditionWords({ stage_at_least: "connected" })).toBe("the person is connected or further");
    expect(conditionWords({ replied: true })).toBe("they replied");
    expect(conditionWords(undefined)).toBe("");
  });

  it("names step kinds as the server does", () => {
    expect(stepKind({ id: "a", wait: "5d" })).toBe("wait");
    expect(stepKind({ id: "a", switch: "next_role" })).toBe("switch");
    expect(stepKind({ id: "a", send: "linkedin_task" })).toBe("linkedin_task");
    expect(stepKind({ id: "a", send: "email", template: "intro" })).toBe("email");
    expect(stepWords({ id: "a", send: "email", template: "intro", auto: true })).toContain("without approval");
  });

  it("labels statuses and history", () => {
    expect(sequenceStatusLabel("active")).toBe("Running");
    expect(eventLabel("bounce")).toBe("Bounced");
    expect(eventLabel("custom")).toBe("custom");
  });
});

describe("template opt-out rule", () => {
  it("warns only when the footer is off and the body says nothing about stopping", () => {
    const bare = "Hi {{first_name}},\n\n{{personal}}\n\nBest,\n{{sender_name}}";
    expect(templateOptOutMissing(bare, undefined)).toBe(false);
    expect(templateOptOutMissing(bare, null)).toBe(false);
    expect(templateOptOutMissing(bare, true)).toBe(false);
    expect(templateOptOutMissing(bare, false)).toBe(true);
    expect(templateOptOutMissing(`${bare}\n\nReply "unsubscribe" and I will not write again.`, false)).toBe(false);
    expect(templateOptOutMissing(`${bare}\n{{unsubscribe_url}}`, false)).toBe(false);
    expect(templateOptOutMissing(`${bare}\nЕсли не хотите получать письма, отпишитесь.`, false)).toBe(false);
  });
});
