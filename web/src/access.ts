/** portal: decide what guests of the client and partner portals see.
 *  review: score the calls for papers that list the visitor among their
 *  reviewers, and nothing else (the built-in role "reviewer").
 *  strategy:read and strategy:write: see the company's strategy and its
 *  dashboard, and enter its facts and change its plan; only a custom role
 *  or an administrator has them. */
export type Verb = "view" | "edit" | "admin" | "review" | "portal" | "strategy:read" | "strategy:write";

/** builtInRoles: the roles every policy has; the rest are its own. */
export const builtInRoles = ["viewer", "editor", "portal", "reviewer"];

/** builtIn: whether a role of this policy is a built-in one. A policy that
 *  had its own role "portal" before there was a built-in one keeps it. */
export function builtIn(policy: Policy | undefined, role: string): boolean {
  return (
    builtInRoles.includes(role) &&
    !(role === "portal" && policy?.roles.portal !== undefined)
  );
}

/** allRoles: every role of a policy, the built-in ones first. */
export function allRoles(policy: Policy): string[] {
  return [
    ...builtInRoles.filter((r) => builtIn(policy, r)),
    ...Object.keys(policy.roles).filter((r) => !builtIn(policy, r)),
  ];
}
export interface AccessUser {
  /** name: how the interface shows the person; empty shows the sign-in name. */
  name?: string;
  github?: string;
  emails?: string[];
}
export interface Binding {
  role: string;
  users?: string[];
  groups?: string[];
}
export interface Policy {
  users: Record<string, AccessUser>;
  admins: string[];
  bindings: Binding[];
  roles: Record<string, { verbs: Verb[] }>;
}
export interface Principal {
  principal: string;
  user: string;
  view: boolean;
  edit: boolean;
  admin: boolean;
  review?: boolean;
  portal?: boolean;
  strategy_read?: boolean;
  strategy_write?: boolean;
  bootstrap: boolean;
}
export interface Review {
  principals: Principal[];
  bootstrap_admins: string[];
}
export interface PolicyProblem {
  path: string;
  detail: string;
}
export const emptyPolicy = (): Policy => ({
  users: {},
  admins: [],
  bindings: [],
  roles: {},
});
export function normalizePolicy(p: Policy): Policy {
  return {
    users: p.users ?? {},
    admins: p.admins ?? [],
    roles: p.roles ?? {},
    bindings: (p.bindings ?? []).flatMap((b) => [
      ...(b.users ?? []).map((user) => ({ role: b.role, users: [user] })),
      ...(b.groups ?? []).map((group) => ({ role: b.role, groups: [group] })),
    ]),
  };
}
export function userRoles(p: Policy, id: string): string[] {
  return [
    ...(p.admins.includes(id) ? ["admin"] : []),
    ...new Set(
      p.bindings.filter((b) => b.users?.includes(id)).map((b) => b.role),
    ),
  ];
}
export function setUserRole(
  p: Policy,
  id: string,
  role: string,
  custom = false,
): Policy {
  const fullAdmin = role === "admin" && !custom;
  return {
    ...p,
    admins: [...p.admins.filter((x) => x !== id), ...(fullAdmin ? [id] : [])],
    bindings: [
      ...p.bindings
        .map((b) => ({ ...b, users: b.users?.filter((x) => x !== id) }))
        .filter((b) => b.users?.length || b.groups?.length),
      ...(role && !fullAdmin ? [{ role, users: [id] }] : []),
    ],
  };
}
export function removeUser(p: Policy, id: string): Policy {
  const next = setUserRole(p, id, "");
  const users = { ...next.users };
  delete users[id];
  return { ...next, users };
}
export function addIdentity(user: AccessUser, identity: string): AccessUser {
  const value = identity
    .trim()
    .replace(/^github:/i, "")
    .toLowerCase();
  if (!value) throw new Error("Enter a GitHub login or email.");
  if (value.includes("@"))
    return { ...user, emails: [...new Set([...(user.emails ?? []), value])] };
  if (user.github) throw new Error("Remove the current GitHub login first.");
  return { ...user, github: value };
}
export function rowProblems(
  problems: PolicyProblem[],
  p: Policy,
  path: string,
): string[] {
  return problems
    .filter(
      (problem) =>
        problem.path === path ||
        (path.startsWith("users/") &&
          problem.path.startsWith("bindings/") &&
          p.bindings[Number(problem.path.split("/")[1])]?.users?.includes(
            path.slice(6),
          )),
    )
    .map((x) => x.detail);
}
