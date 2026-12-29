import { useEffect, useState } from "react";
import { useSales } from "../context";
import { HelpTip } from "../HelpTip";
import { Select, type Option } from "../ui";
import {
  addIdentity,
  allRoles,
  builtIn,
  emptyPolicy,
  normalizePolicy,
  removeUser,
  rowProblems,
  setUserRole,
  userRoles,
  type AccessUser,
  type Policy,
  type PolicyProblem,
  type Review,
  type Verb,
} from "../access";

/** roleWords: how a role reads in the interface; a custom role keeps its name. */
export function roleWords(role: string, policy?: Policy): string {
  if (role === "viewer") return "Viewer";
  if (role === "editor") return "Editor";
  if (role === "admin") return "Administrator";
  if (role === "reviewer") return "Reviewer";
  if (role === "portal" && builtIn(policy, role)) return "Editor and portals";
  return role;
}

const verbWords: Record<Verb, string> = {
  view: "view",
  edit: "edit",
  admin: "administer",
  review: "review CFP submissions",
  portal: "manage the portals",
  "strategy:read": "read the strategy",
  "strategy:write": "write the strategy",
};

/** canWords: what a person may do, as a phrase: "View and edit". */
export function canWords(verbs: Verb[]): string {
  const words = verbs.map((v) => verbWords[v]);
  if (!words.length) return "No access";
  const text =
    words.length === 1
      ? words[0]
      : `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}`;
  return text[0].toUpperCase() + text.slice(1);
}

/** roleHint: one line on what a role allows, for the role choices. */
export function roleHint(role: string, policy?: Policy): string {
  if (role === "viewer")
    return "Looks at all sales, CRM and content data and changes nothing.";
  if (role === "editor")
    return "Looks at everything and makes changes, but not to settings or access.";
  if (role === "portal" && builtIn(policy, role))
    return "Does what an editor does, and invites clients and partners to their portals.";
  if (role === "reviewer")
    return "Scores only the calls for papers that name them, with the speakers hidden, and sees nothing else.";
  if (role === "admin")
    return "Does everything, including settings, access and mailboxes.";
  const verbs = policy?.roles[role]?.verbs ?? [];
  return `A custom role: ${canWords(verbs).toLowerCase()}.`;
}

/** roleChoices: the roles a new person can get, each with what it allows:
 *  the built-in roles first, then the custom ones. "admin" is the full
 *  administrator; a role of the policy is "role:<name>". */
export function roleChoices(policy: Policy): Option[] {
  const roles = allRoles(policy);
  const custom = roles.filter((r) => !builtIn(policy, r));
  return [
    ...roles.filter((r) => builtIn(policy, r)).map((r) => ({
      value: `role:${r}`,
      label: roleWords(r, policy),
      hint: roleHint(r, policy),
    })),
    { value: "admin", label: "Administrator", hint: roleHint("admin") },
    ...custom.map((r) => ({
      value: `role:${r}`,
      label: r === "admin" ? "Administrator (custom role)" : roleWords(r, policy),
      hint: roleHint(r, policy),
    })),
  ];
}

/** identityWords: how a sign-in identity reads: "GitHub: tym83", or the email. */
export function identityWords(principal: string): string {
  if (principal.startsWith("github:"))
    return `GitHub: ${principal.slice("github:".length)}`;
  if (principal.startsWith("oidc:")) return principal.slice("oidc:".length);
  if (principal.startsWith("email:")) return principal.slice("email:".length);
  return principal;
}

/** groupWords: how a group reads: "Email domain: aenix.io". */
export function groupWords(group: string): string {
  if (group.startsWith("domain:"))
    return `Email domain: ${group.slice("domain:".length)}`;
  if (group.startsWith("github-org:"))
    return `GitHub organization: ${group.slice("github-org:".length)}`;
  return group;
}

function IdentityInput({
  user,
  onChange,
}: {
  user: AccessUser;
  onChange: (u: AccessUser) => void;
}) {
  const [value, setValue] = useState("");
  const [error, setError] = useState("");
  return (
    <>
      <div className="access-chips">
        {user.github && (
          <span className="access-chip">
            GitHub: {user.github}
            <button
              type="button"
              aria-label={`Remove GitHub ${user.github}`}
              onClick={() => onChange({ ...user, github: undefined })}
            >
              ×
            </button>
          </span>
        )}
        {(user.emails ?? []).map((email) => (
          <span className="access-chip" key={email}>
            {email}
            <button
              type="button"
              aria-label={`Remove ${email}`}
              onClick={() =>
                onChange({
                  ...user,
                  emails: user.emails?.filter((e) => e !== email),
                })
              }
            >
              ×
            </button>
          </span>
        ))}
      </div>
      <div className="access-inline">
        <input
          aria-label="GitHub login or email to add"
          placeholder="GitHub login or email"
          value={value}
          onChange={(e) => setValue(e.target.value)}
        />
        <button
          className="btn"
          type="button"
          onClick={() => {
            try {
              onChange(addIdentity(user, value));
              setValue("");
              setError("");
            } catch (e) {
              setError(e instanceof Error ? e.message : String(e));
            }
          }}
        >
          Add sign-in
        </button>
      </div>
      {error && (
        <p className="access-error" role="alert">
          {error}
        </p>
      )}
    </>
  );
}

export function AccessScreen() {
  const { state, route } = useSales();
  const [policy, setPolicy] = useState<Policy>(emptyPolicy);
  const [review, setReview] = useState<Review>({
    principals: [],
    bootstrap_admins: [],
  });
  const [loaded, setLoaded] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [problems, setProblems] = useState<PolicyProblem[]>([]);
  const [confirm, setConfirm] = useState(false);
  const [lost, setLost] = useState(false);
  const [id, setId] = useState("");
  const [name, setName] = useState("");
  const [identity, setIdentity] = useState("");
  // A form's Settings opens Access with ?role=reviewer to add a committee
  // member; otherwise the role is chosen on purpose, never defaulted.
  const [newRole, setNewRole] = useState<string | null>(
    route.query.role ? `role:${route.query.role}` : null,
  );
  const [group, setGroup] = useState("");
  const [groupKind, setGroupKind] = useState("domain");
  const [groupRole, setGroupRole] = useState("viewer");
  const [roleName, setRoleName] = useState("");
  useEffect(() => {
    if (!state.can_admin) return;
    let active = true;
    void Promise.all([fetch("/api/access/policy"), fetch("/api/access/review")])
      .then(async (responses) => {
        if (responses.some((r) => !r.ok))
          throw new Error(
            "The access settings could not be loaded. Reload the page to try again.",
          );
        const p: Policy = await responses[0].json();
        const r: Review = await responses[1].json();
        if (active) {
          setPolicy(normalizePolicy(p));
          setReview(r);
          setLoaded(true);
        }
      })
      .catch((e) => {
        if (active) setMessage(e instanceof Error ? e.message : String(e));
      });
    return () => {
      active = false;
    };
  }, [state.can_admin]);
  const change = (p: Policy) => {
    setPolicy(p);
    setConfirm(false);
    setProblems([]);
    setMessage("");
  };
  const roles = allRoles(policy);
  const options = roles.map((role) => (
    <option key={role} value={role}>
      {roleWords(role, policy)}
    </option>
  ));
  const userOptions = roles.map((role) => (
    <option key={role} value={`role:${role}`}>
      {role === "admin" ? "Administrator (custom role)" : roleWords(role, policy)}
    </option>
  ));
  const errors = (path: string) =>
    rowProblems(problems, policy, path).map((detail, i) => (
      <p key={i} className="access-error" role="alert">
        {detail}
      </p>
    ));
  async function save(confirmed = false) {
    setBusy(true);
    setMessage("");
    setProblems([]);
    let saved = false;
    try {
      const response = await fetch("/api/access/policy", {
        method: "PUT",
        headers: {
          "Content-Type": "application/json",
          ...(confirmed ? { "X-Confirm-Access-Loss": "true" } : {}),
        },
        body: JSON.stringify(policy),
      });
      if (!response.ok) {
        const problem: {
          detail?: string;
          problems?: PolicyProblem[];
          code?: string;
        } = await response.json();
        if (response.status === 409 && problem.code === "confirmAccessLoss") {
          setConfirm(true);
          return;
        }
        setProblems(problem.problems ?? []);
        setMessage(
          problem.detail ??
            "The access settings could not be saved. Try again.",
        );
        return;
      }
      saved = true;
      const p: Policy = await response.json();
      setPolicy(normalizePolicy(p));
      setConfirm(false);
      setMessage("The access settings are saved.");
      const result = await fetch("/api/access/review");
      if (result.ok) {
        const r: Review = await result.json();
        setReview(r);
      } else if (result.status === 403) {
        setLost(true);
        setMessage(
          "The access settings are saved. You are no longer an administrator.",
        );
      } else {
        setMessage(
          "The access settings are saved, but the list of who can do what could not be refreshed. Reload the page to see it.",
        );
      }
    } catch {
      setMessage(
        saved
          ? "The access settings are saved, but the list of who can do what could not be refreshed. Reload the page to see it."
          : "The access settings could not be saved. Check your connection and try again.",
      );
    } finally {
      setBusy(false);
    }
  }
  if (!state.can_admin)
    return <p>Only an administrator can manage access.</p>;
  return (
    <section className="sales-page access-screen" data-fb="access">
      <div className="sales-page-head">
        <h1>
          Access
          <HelpTip id="nav.access" />
        </h1>
        <p className="sales-muted">
          Choose who can sign in and what each person can do.
        </p>
      </div>
      <fieldset
        disabled={!loaded || busy || lost}
        className="access-editor sales-form"
      >
        <h2>
          Users
          <HelpTip id="access.users" />
        </h2>
        <p className="sales-muted">
          A viewer can look at everything, an editor can also make changes,
          and an administrator can also manage settings, access and
          mailboxes. A reviewer sees only the calls for papers whose
          Settings name them and scores those talks with the speakers
          hidden.
        </p>
        <div className="sales-table-wrap">
          <table className="sales-table">
            <thead>
              <tr>
                <th>Sign-in name</th>
                <th>Name</th>
                <th>
                  Signs in with
                  <HelpTip id="access.users.identities" />
                </th>
                <th>
                  Role
                  <HelpTip id="access.users.role" />
                </th>
                <th />
              </tr>
            </thead>
            <tbody>
              {Object.entries(policy.users).map(([userId, user]) => {
                const assigned = userRoles(policy, userId);
                const selected =
                  assigned.length > 1
                    ? "multiple"
                    : policy.admins.includes(userId)
                      ? "admin"
                      : assigned[0]
                        ? `role:${assigned[0]}`
                        : "";
                return (
                  <tr key={userId}>
                    <td>
                      <strong>{userId}</strong>
                      {userId === state.me && (
                        <span className="sales-muted"> (you)</span>
                      )}
                      {errors(`users/${userId}`)}
                    </td>
                    <td>
                      <input
                        aria-label={`Name of ${userId}`}
                        placeholder="Full name"
                        maxLength={80}
                        value={user.name ?? ""}
                        onChange={(e) =>
                          change({
                            ...policy,
                            users: {
                              ...policy.users,
                              [userId]: {
                                ...user,
                                name: e.target.value || undefined,
                              },
                            },
                          })
                        }
                      />
                    </td>
                    <td>
                      <IdentityInput
                        user={user}
                        onChange={(u) =>
                          change({
                            ...policy,
                            users: { ...policy.users, [userId]: u },
                          })
                        }
                      />
                    </td>
                    <td>
                      <select
                        aria-label={`Role for ${userId}`}
                        value={selected}
                        onChange={(e) =>
                          change(
                            setUserRole(
                              policy,
                              userId,
                              e.target.value.replace(/^role:/, ""),
                              e.target.value.startsWith("role:"),
                            ),
                          )
                        }
                      >
                        <option value="">No access</option>
                        {assigned.length > 1 && (
                          <option value="multiple">
                            {assigned.join(" + ")}
                          </option>
                        )}
                        {userOptions}
                        <option value="admin">Administrator</option>
                      </select>
                    </td>
                    <td>
                      <button
                        className="btn"
                        onClick={() => change(removeUser(policy, userId))}
                      >
                        Remove
                      </button>
                    </td>
                  </tr>
                );
              })}
              {!Object.keys(policy.users).length && (
                <tr>
                  <td colSpan={5} className="sales-muted">
                    Nobody is on the list yet. Add a person below.
                  </td>
                </tr>
              )}
              <tr>
                <td>
                  <input
                    aria-label="New person's sign-in name"
                    placeholder="Sign-in name"
                    value={id}
                    onChange={(e) => setId(e.target.value)}
                  />
                </td>
                <td>
                  <input
                    aria-label="New person's name"
                    placeholder="Full name"
                    maxLength={80}
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                  />
                </td>
                <td>
                  <input
                    aria-label="New person's GitHub login or email"
                    placeholder="GitHub login or email"
                    value={identity}
                    onChange={(e) => setIdentity(e.target.value)}
                  />
                </td>
                <td className="access-new-role">
                  <Select
                    label="New person's role"
                    placeholder="Choose a role"
                    options={roleChoices(policy)}
                    value={newRole}
                    onChange={setNewRole}
                  />
                  <p className="sales-muted access-role-hint">
                    {newRole
                      ? roleHint(newRole.replace(/^role:/, ""), policy)
                      : "Choose what the person may do."}
                  </p>
                </td>
                <td>
                  <button
                    className="btn"
                    onClick={() => {
                      const key = id.trim();
                      if (!key || Object.hasOwn(policy.users, key)) {
                        setMessage(
                          "Enter a sign-in name that nobody else on the list has.",
                        );
                        return;
                      }
                      if (!newRole) {
                        setMessage(
                          "Choose the new person's role: Viewer, Editor, Reviewer or Administrator.",
                        );
                        return;
                      }
                      try {
                        change(
                          setUserRole(
                            {
                              ...policy,
                              users: {
                                ...policy.users,
                                [key]: addIdentity(
                                  name.trim() ? { name: name.trim() } : {},
                                  identity,
                                ),
                              },
                            },
                            key,
                            newRole.replace(/^role:/, ""),
                            newRole.startsWith("role:"),
                          ),
                        );
                        setId("");
                        setName("");
                        setIdentity("");
                      } catch (e) {
                        setMessage(e instanceof Error ? e.message : String(e));
                      }
                    }}
                  >
                    Add person
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <h2>
          Groups
          <HelpTip id="access.groups" />
        </h2>
        <p className="sales-muted">
          Give a role to everyone with a verified email address on a domain
          or to everyone in a GitHub organization.
        </p>
        <div className="sales-table-wrap">
          <table className="sales-table">
            <thead>
              <tr>
                <th>Group</th>
                <th>Role</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {policy.bindings.map((binding, index) =>
                binding.groups?.map((g) => (
                  <tr key={`${index}/${g}`}>
                    <td>
                      <span className="access-chip">{groupWords(g)}</span>
                      {errors(`bindings/${index}`)}
                    </td>
                    <td>
                      <select
                        aria-label={`Role for ${groupWords(g)}`}
                        value={binding.role}
                        onChange={(e) =>
                          change({
                            ...policy,
                            bindings: policy.bindings.map((b, i) =>
                              i === index ? { ...b, role: e.target.value } : b,
                            ),
                          })
                        }
                      >
                        {options}
                      </select>
                    </td>
                    <td>
                      <button
                        className="btn"
                        onClick={() =>
                          change({
                            ...policy,
                            bindings: policy.bindings.filter(
                              (_, i) => i !== index,
                            ),
                          })
                        }
                      >
                        Remove group
                      </button>
                    </td>
                  </tr>
                )),
              )}
              {!policy.bindings.some((b) => b.groups?.length) && (
                <tr>
                  <td colSpan={3} className="sales-muted">
                    No group has access.
                  </td>
                </tr>
              )}
              <tr>
                <td>
                  <div className="access-inline">
                    <select
                      aria-label="Group type"
                      value={groupKind}
                      onChange={(e) => setGroupKind(e.target.value)}
                    >
                      <option value="domain">Email domain</option>
                      <option value="github-org">GitHub organization</option>
                    </select>
                    <input
                      aria-label="Group name"
                      placeholder={
                        groupKind === "domain" ? "example.com" : "organization"
                      }
                      value={group}
                      onChange={(e) => setGroup(e.target.value)}
                    />
                  </div>
                </td>
                <td>
                  <select
                    aria-label="New group role"
                    value={groupRole}
                    onChange={(e) => setGroupRole(e.target.value)}
                  >
                    {options}
                  </select>
                </td>
                <td>
                  <button
                    className="btn"
                    disabled={!group.trim()}
                    onClick={() => {
                      change({
                        ...policy,
                        bindings: [
                          ...policy.bindings,
                          {
                            role: groupRole,
                            groups: [
                              `${groupKind}:${group.trim().toLowerCase()}`,
                            ],
                          },
                        ],
                      });
                      setGroup("");
                    }}
                  >
                    Add group
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <details
          open={
            problems.some((p) => p.path.startsWith("roles/")) ? true : undefined
          }
        >
          {/* a summary holds no other control (the help mark sits below it) */}
          <summary>Advanced: custom roles</summary>
          <p className="sales-muted">
            What several roles allow adds up. Give a custom role to a person
            or a group with the role lists above.
            <HelpTip id="access.custom_roles" />
          </p>
          {Object.entries(policy.roles)
            .filter(([name]) => !builtIn(policy, name))
            .map(([name, role]) => (
              <div className="access-role" key={name}>
                <strong>{name}</strong>
                {(["view", "edit", "admin", "portal", "strategy:read", "strategy:write"] as Verb[]).map((verb) => (
                  <label key={verb}>
                    <input
                      type="checkbox"
                      checked={(role.verbs ?? []).includes(verb)}
                      onChange={(e) =>
                        change({
                          ...policy,
                          roles: {
                            ...policy.roles,
                            [name]: {
                              verbs: e.target.checked
                                ? [...(role.verbs ?? []), verb]
                                : role.verbs.filter((v) => v !== verb),
                            },
                          },
                        })
                      }
                    />
                    {canWords([verb])}
                  </label>
                ))}
                <button
                  className="btn"
                  onClick={() => {
                    const next = { ...policy.roles };
                    delete next[name];
                    change({ ...policy, roles: next });
                  }}
                >
                  Remove role
                </button>
                {errors(`roles/${name}`)}
              </div>
            ))}
          <div className="access-inline">
            <input
              aria-label="Custom role name"
              placeholder="Role name"
              value={roleName}
              onChange={(e) => setRoleName(e.target.value)}
            />
            <button
              className="btn"
              onClick={() => {
                const name = roleName.trim();
                if (!name || roles.includes(name)) {
                  setMessage("Enter a unique role name.");
                  return;
                }
                change({
                  ...policy,
                  roles: { ...policy.roles, [name]: { verbs: ["view"] } },
                });
                setRoleName("");
              }}
            >
              Add role
            </button>
          </div>
        </details>
        {confirm && (
          <div className="access-confirm" role="alert">
            <p>This change removes your admin access. Save anyway?</p>
            <button className="btn" onClick={() => void save(true)}>
              Save and remove my access
            </button>{" "}
            <button className="btn" onClick={() => setConfirm(false)}>
              Cancel
            </button>
          </div>
        )}
        <div>
          <button
            className="btn btn-primary"
            disabled={confirm}
            onClick={() => void save()}
          >
            {busy ? "Saving…" : "Save access settings"}
          </button>
        </div>
      </fieldset>
      <p role="status">
        {message || (!loaded ? "Loading the access settings…" : "")}
      </p>
      <h2>
        Who can do what
        <HelpTip id="access.review" />
      </h2>
      <p className="sales-muted">
        What each person can do under the saved settings. Access through a
        group depends on the verified sign-in details and adds to the
        person's own access.
      </p>
      <div className="sales-table-wrap">
        <table className="sales-table">
          <thead>
            <tr>
              <th>Signs in as</th>
              <th>Person</th>
              <th>Can</th>
            </tr>
          </thead>
          <tbody>
            {review.principals.map((row) => (
              <tr key={row.principal}>
                <td>
                  {identityWords(row.principal)}{" "}
                  {row.bootstrap && (
                    <span className="access-chip">
                      Administrator set on the server
                    </span>
                  )}
                </td>
                <td>
                  {row.user
                    ? (policy.users[row.user]?.name ??
                      state.user_names?.[row.user] ??
                      row.user)
                    : "—"}
                </td>
                <td>
                  {canWords(
                    (["view", "edit", "admin", "review", "portal", "strategy:read", "strategy:write"] as const).filter((v) => (v === "strategy:read" ? row.strategy_read : v === "strategy:write" ? row.strategy_write : row[v])),
                  )}
                </td>
              </tr>
            ))}
            {!review.principals.length && (
              <tr>
                <td colSpan={3} className="sales-muted">
                  Nobody has access yet.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </section>
  );
}
