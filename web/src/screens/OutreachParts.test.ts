import { describe, expect, it } from "vitest";

import type { Answer } from "../types";
import { enrolFilter, filterAnswers } from "./OutreachParts";

const a = (kind: Answer["kind"]): Answer => ({ at: "2026-12-10", kind, company_id: "c", person_id: "p", playbook: "x" });

describe("the replies inbox", () => {
  it("keeps to answer only what a person waits on us for", () => {
    const all = [a("reply"), a("negative"), a("out_of_office"), a("bounce"), a("logged")];
    expect(filterAnswers(all, "answer").map((x) => x.kind)).toEqual(["reply", "logged"]);
    expect(filterAnswers(all, "all")).toHaveLength(5);
  });
});

describe("enrolling a list", () => {
  it("sends only the chosen parts of the CRM list's filter", () => {
    expect(enrolFilter("dream100", "1", " banks ", "")).toEqual({ segment: "dream100", tier: "1", tag: "banks" });
    expect(enrolFilter("", "", "", "")).toEqual({});
  });
});
