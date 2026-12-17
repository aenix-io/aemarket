import { useEffect, useState } from "react";
import { useSales } from "../context";
import { HelpTip } from "../HelpTip";
import {
  addIdentity,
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
          aria-label="GitHub login or email"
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
              setError(String(e));
            }
          }}
        >
          Add identity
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
  const { state } = useSales();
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
  const [identity, setIdentity] = useState("");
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
          throw new Error("Could not load access.");
        const p: Policy = await responses[0].json();
        const r: Review = await responses[1].json();
        if (active) {
          setPolicy(normalizePolicy(p));
          setReview(r);
          setLoaded(true);
        }
      })
      .catch((e) => {
        if (active) setMessage(String(e));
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
  const roles = [
    "viewer",
    "editor",
    "reviewer",
    ...Object.keys(policy.roles).filter(
      (r) => !["viewer", "editor", "reviewer"].includes(r),
    ),
  ];
  const options = roles.map((role) => (
    <option key={role} value={role}>
      {role}
    </option>
  ));
  const userOptions = roles.map((role) => (
    <option key={role} value={`role:${role}`}>
      {role === "admin" ? "admin (custom)" : role}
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
        setMessage(problem.detail ?? "Could not save policy.");
        return;
      }
      saved = true;
      const p: Policy = await response.json();
      setPolicy(normalizePolicy(p));
      setConfirm(false);
      setMessage("Access policy saved.");
      const result = await fetch("/api/access/review");
      if (result.ok) {
        const r: Review = await result.json();
        setReview(r);
      } else if (result.status === 403) {
        setLost(true);
        setMessage("Access policy saved. Your admin access was removed.");
      } else {
        setMessage("Access policy saved. Could not refresh the review.");
      }
    } catch {
      setMessage(
        saved
          ? "Access policy saved. Could not refresh the review."
          : "Could not save policy. Check your connection and retry.",
      );
    } finally {
      setBusy(false);
    }
  }
  if (!state.can_admin) return <p>Admin access required.</p>;
  return (
    <section className="sales-page access-screen" data-fb="access">
      <div className="sales-page-head">
        <h1>
          Access
          <HelpTip id="nav.access" />
        </h1>
        <p className="sales-muted">
          Manage who can sign in and what they can do.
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
          Viewer: read. Editor: read and edit. Admin: full access.
        </p>
        <div className="sales-table-wrap">
          <table className="sales-table">
            <thead>
              <tr>
                <th>User ID</th>
                <th>
                  Identities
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
                        <option value="">No permissions</option>
                        {assigned.length > 1 && (
                          <option value="multiple">
                            {assigned.join(" + ")}
                          </option>
                        )}
                        {userOptions}
                        <option value="admin">admin</option>
                      </select>
                    </td>
                    <td>
                      <button
                        className="btn"
                        onClick={() => change(removeUser(policy, userId))}
                      >
                        Remove user
                      </button>
                    </td>
                  </tr>
                );
              })}
              {!Object.keys(policy.users).length && (
                <tr>
                  <td colSpan={4} className="sales-muted">
                    No users yet. Add a user below.
                  </td>
                </tr>
              )}
              <tr>
                <td>
                  <input
                    aria-label="New user ID"
                    placeholder="User ID"
                    value={id}
                    onChange={(e) => setId(e.target.value)}
                  />
                </td>
                <td>
                  <input
                    aria-label="New user identity"
                    placeholder="GitHub login or email"
                    value={identity}
                    onChange={(e) => setIdentity(e.target.value)}
                  />
                </td>
                <td>viewer</td>
                <td>
                  <button
                    className="btn"
                    onClick={() => {
                      const key = id.trim();
                      if (!key || Object.hasOwn(policy.users, key)) {
                        setMessage("Enter a unique user ID.");
                        return;
                      }
                      try {
                        change(
                          setUserRole(
                            {
                              ...policy,
                              users: {
                                ...policy.users,
                                [key]: addIdentity({}, identity),
                              },
                            },
                            key,
                            "viewer",
                          ),
                        );
                        setId("");
                        setIdentity("");
                      } catch (e) {
                        setMessage(String(e));
                      }
                    }}
                  >
                    Add user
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
          Match verified email domains or GitHub organizations.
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
                      <span className="access-chip">{g}</span>
                      {errors(`bindings/${index}`)}
                    </td>
                    <td>
                      <select
                        aria-label={`Role for ${g}`}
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
                    No group access.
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
          <summary>
            Advanced: custom roles
            <HelpTip id="access.custom_roles" />
          </summary>
          <p className="sales-muted">
            Permissions add together. Assign custom roles using the role
            selectors above.
          </p>
          {Object.entries(policy.roles)
            .filter(([name]) => !["viewer", "editor", "reviewer"].includes(name))
            .map(([name, role]) => (
              <div className="access-role" key={name}>
                <strong>{name}</strong>
                {(["view", "edit", "admin"] as Verb[]).map((verb) => (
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
                    {verb}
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
            {busy ? "Saving…" : "Save policy"}
          </button>
        </div>
      </fieldset>
      <p role="status">{message || (!loaded ? "Loading access…" : "")}</p>
      <h2>
        Who can do what
        <HelpTip id="access.review" />
      </h2>
      <p className="sales-muted">
        Saved permissions. Group permissions depend on verified sign-in details
        and add to user permissions.
      </p>
      <div className="sales-table-wrap">
        <table className="sales-table">
          <thead>
            <tr>
              <th>Principal</th>
              <th>User</th>
              <th>Verbs</th>
            </tr>
          </thead>
          <tbody>
            {review.principals.map((row) => (
              <tr key={row.principal}>
                <td>
                  {row.principal}{" "}
                  {row.bootstrap && (
                    <span className="access-chip">Bootstrap admin</span>
                  )}
                </td>
                <td>{row.user || "—"}</td>
                <td>
                  {(["view", "edit", "admin", "review"] as const)
                    .filter((v) => row[v])
                    .join(", ") || "None"}
                </td>
              </tr>
            ))}
            {!review.principals.length && (
              <tr>
                <td colSpan={3} className="sales-muted">
                  No saved principals.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </section>
  );
}
