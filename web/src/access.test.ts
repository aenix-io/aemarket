import { describe, expect, it } from "vitest";
import {
  addIdentity,
  allRoles,
  emptyPolicy,
  normalizePolicy,
  removeUser,
  rowProblems,
  setUserRole,
  userRoles,
  type Policy,
} from "./access";
import { roleHint, roleWords } from "./screens/Access";

describe("access editor", () => {
  it("normalizes an empty server policy without null text", () => {
    expect(
      normalizePolicy({
        users: null,
        admins: null,
        bindings: null,
        roles: null,
      } as unknown as Policy),
    ).toEqual(emptyPolicy());
  });
  it("splits compound bindings without losing additive grants", () => {
    const p = normalizePolicy({
      ...emptyPolicy(),
      bindings: [
        {
          role: "editor",
          users: ["a", "b"],
          groups: ["domain:team.test", "github-org:team"],
        },
        { role: "reviewer", users: ["a"] },
      ],
    });
    expect(p.bindings).toHaveLength(5);
    expect(userRoles(p, "a")).toEqual(["editor", "reviewer"]);
    const changed = setUserRole(p, "a", "viewer");
    expect(userRoles(changed, "a")).toEqual(["viewer"]);
    expect(userRoles(changed, "b")).toEqual(["editor"]);
    expect(changed.bindings.filter((b) => b.groups)).toHaveLength(2);
    expect(userRoles(p, "a")).toEqual(["editor", "reviewer"]);
  });
  it("removes users from admin and all bindings, preserving groups", () => {
    const p: Policy = {
      ...emptyPolicy(),
      users: { a: { github: "alice" }, b: { emails: ["b@test.com"] } },
      admins: ["a"],
      bindings: [
        { role: "editor", users: ["a", "b"], groups: ["domain:test.com"] },
      ],
    };
    const next = removeUser(p, "a");
    expect(next.users).toEqual({ b: { emails: ["b@test.com"] } });
    expect(next.admins).toEqual([]);
    expect(next.bindings).toEqual([
      { role: "editor", users: ["b"], groups: ["domain:test.com"] },
    ]);
    expect(p.admins).toEqual(["a"]);
  });
  it("switches admin to custom role and can clear permissions", () => {
    const admin = setUserRole(emptyPolicy(), "a", "admin");
    expect(admin.admins).toEqual(["a"]);
    const custom = setUserRole(admin, "a", "reviewer");
    expect(custom.admins).toEqual([]);
    expect(userRoles(custom, "a")).toEqual(["reviewer"]);
    expect(setUserRole(custom, "a", "").bindings).toEqual([]);
  });
  it("distinguishes a custom role named admin from full administration", () => {
    const custom = setUserRole(emptyPolicy(), "a", "admin", true);
    expect(custom.admins).toEqual([]);
    expect(custom.bindings).toEqual([{ role: "admin", users: ["a"] }]);
  });
  it("keeps a policy's own role named portal apart from the built-in one", () => {
    expect(allRoles(emptyPolicy())).toEqual(["viewer", "editor", "portal", "reviewer"]);
    const own = { ...emptyPolicy(), roles: { portal: { verbs: ["view" as const] }, gate: { verbs: ["portal" as const] } } };
    expect(allRoles(own)).toEqual(["viewer", "editor", "reviewer", "portal", "gate"]);
    expect(roleWords("portal", own)).toBe("portal");
    expect(roleHint("portal", own)).toBe("A custom role: view.");
    expect(roleWords("portal", emptyPolicy())).toBe("Editor and portals");
  });
  it("normalizes identities and does not silently overwrite GitHub", () => {
    const user = addIdentity({}, " GitHub:Alice ");
    expect(user.github).toBe("alice");
    expect(() => addIdentity(user, "bob")).toThrow(
      "Remove the current GitHub login first",
    );
    expect(
      addIdentity(addIdentity(user, "A@EXAMPLE.COM"), "a@example.com").emails,
    ).toEqual(["a@example.com"]);
    expect(() => addIdentity({}, " ")).toThrow();
  });
  it("places server problems on users, group bindings and custom roles", () => {
    const p = {
      ...emptyPolicy(),
      bindings: [
        { role: "missing", users: ["alice"] },
        { role: "viewer", groups: ["bad"] },
      ],
    };
    const errors = [
      { path: "bindings/0", detail: "unknown role" },
      { path: "bindings/1", detail: "invalid group" },
      { path: "users/bob", detail: "duplicate identity" },
      { path: "roles/custom", detail: "unknown verb" },
    ];
    expect(rowProblems(errors, p, "users/alice")).toEqual(["unknown role"]);
    expect(rowProblems(errors, p, "users/bob")).toEqual(["duplicate identity"]);
    expect(rowProblems(errors, p, "bindings/1")).toEqual(["invalid group"]);
    expect(rowProblems(errors, p, "roles/custom")).toEqual(["unknown verb"]);
  });
});
