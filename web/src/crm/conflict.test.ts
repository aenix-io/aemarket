import { describe, expect, it } from "vitest";

import { problemOf, SalesError } from "../api";
import { conflictOf, conflictText, withBase } from "./conflict";

const body409 = JSON.stringify({
  type: "about:blank",
  title: "Conflict",
  status: 409,
  code: "recordChanged",
  detail: "kate changed this deal after you opened it. Reload to see their version, or keep yours.",
  by: "kate",
  fields: ["next_step"],
  version: "abc",
  current: { id: "d1", title: "Cloud", next_step: "kate's" },
});

describe("conflicts of concurrent edits", () => {
  it("reads a 409 recordChanged with the current record", () => {
    const c = conflictOf<{ id: string; next_step: string }>(problemOf(409, "Conflict", body409));
    expect(c).toEqual({ by: "kate", fields: ["next_step"], version: "abc", current: { id: "d1", title: "Cloud", next_step: "kate's" } });
  });

  it("is null for any other error", () => {
    expect(conflictOf(problemOf(409, "Conflict", JSON.stringify({ code: "dealNotOpen", detail: "x" })))).toBeNull();
    expect(conflictOf(problemOf(400, "Bad", JSON.stringify({ code: "recordChanged" })))).toBeNull();
    expect(conflictOf(new Error("x"))).toBeNull();
    expect(conflictOf(new SalesError(409, "Conflict", "x", "recordChanged"))).toBeNull();
  });

  it("names who changed the record and what to do", () => {
    expect(conflictText("deal", "kate")).toBe("kate changed this deal. Reload to see their version, or keep yours.");
    expect(conflictText("company", "")).toBe("Someone changed this company. Reload to see their version, or keep yours.");
    expect(conflictText("deal", "kate", (l) => (l === "kate" ? "Kate Lee" : l))).toBe("Kate Lee changed this deal. Reload to see their version, or keep yours.");
  });

  it("adds the version to an edit only when the page has one", () => {
    expect(withBase({ title: "x" }, "v1")).toEqual({ title: "x", base_version: "v1" });
    expect(withBase({ title: "x" }, undefined)).toEqual({ title: "x" });
  });
});
