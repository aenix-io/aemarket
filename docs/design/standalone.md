# aemarket: a standalone product with its own sign-in

Decision of 2 December 2026. The sales module stops being an aeman extension.
It becomes **aemarket**, a product of its own: its own address, its own
sign-in, its own MCP endpoint, its own access rules. aeman's core is not
changed (aenix-io/aeman#362 is closed). From aeman we fork the parts that
aemarket needs, adapted to it; nothing is imported from aeman at run time
except the `pkg/gitstore` library, which stays a Go dependency.

## What changes

| Before (extension) | After (aemarket) |
| --- | --- |
| repository `aenix-io/aeman-sales`, module `github.com/aenix-io/aeman-sales`, binary `aeman-sales` | `aenix-io/aemarket`, module `github.com/aenix-io/aemarket`, binary `aemarket`, chart `charts/aemarket`, image `ghcr.io/aenix-io/aemarket` |
| UI at `/x/sales/`, API at `/api/x/sales/`, MCP behind aeman at `/mcp/x/sales` | UI at `/`, API at `/api/`, MCP at `/mcp`, health `/healthz`; Pipedrive hook stays `/hooks/pipedrive`; mailbox callback `/api/mailboxes/callback` |
| identity: `X-Aeman-Identity` signed by aeman (`internal/identity`) | own sessions; `internal/identity` and the discovery document are removed |
| access: the visitor's forge right on the data repository (`internal/forge`, forwarded token) | own access policy (below); the data repository is reached only with the service token; `internal/forge` is removed |
| env `AEMAN_*` | env `AEMARKET_*` (same suffixes: `AEMARKET_REPO`, `AEMARKET_GIT_TOKEN`, `AEMARKET_PIPEDRIVE_TOKEN`, `AEMARKET_SECRET_KEY`, …); nothing is deployed yet, so no aliases for the old names |
| MCP tools `sales_*` | unchanged names (`sales_*`): the domain is sales; the server's MCP name becomes `aemarket` |

`--dev-login <login>` stays (loopback only) and `--dev-fake-connectors` stays.

## Sign-in (forked from aeman `internal/server/auth.go`, `oauth.go`, `sessioncrypt.go`)

Providers, each optional, at least one required unless `--dev-login`:

- **GitHub**, exactly as aeman does it: OAuth app or GitHub App user token,
  `read:user user:email` scope only (aemarket needs the login and the
  verified emails, not repository access), refresh of expiring user tokens.
  Env `AEMARKET_GITHUB_CLIENT_ID/SECRET`.
- **OIDC**, generic: any OpenID Connect provider by issuer URL — Google
  Workspace is the first, and the same code serves Keycloak, Dex, Okta or
  aeman should it ever become a provider. Authorization code with PKCE and a
  nonce; the ID token is verified against the issuer's JWKS (signature,
  `iss`, `aud`, `exp`, `nonce`), and `email_verified` must be true. Env
  `AEMARKET_OIDC_ISSUER` (e.g. `https://accounts.google.com`),
  `AEMARKET_OIDC_CLIENT_ID/SECRET`, `AEMARKET_OIDC_NAME` (button label,
  default "Google"), optional `AEMARKET_OIDC_HOSTED_DOMAIN` (Google `hd`
  hint and check). Use `github.com/coreos/go-oidc/v3` and
  `golang.org/x/oauth2`.

A visitor without a session gets a sign-in page with one button per
configured provider; one configured provider redirects straight to it. A
session is an opaque random id in an `HttpOnly; Secure; SameSite=Lax` cookie
(`aemarket_session`), 14 days, persisted encrypted with `AEMARKET_SESSION_KEY`
(AES-256-GCM, as aeman). State changes on `/api/` check `Origin` against the
public URL (CSRF), as aeman does. Sign-out clears the session.

**Pass-through sign-in.** aeman and aemarket sign in against the same
providers, so a visitor already signed in to GitHub or to the Workspace
passes into either product with one redirect and no password; with
`AEMARKET_AEMAN_URL` set, the header shows a link to aeman (and aeman's
users need no second account). The OIDC provider is generic precisely so
that a shared identity provider (Google today, Keycloak or aeman as a
provider later) gives one sign-in across all our products.

## Principals and people

A signed-in visitor is a principal: `github:<login>` or `oidc:<email>`
(emails lower-cased). One person may sign in both ways; the policy maps
identities to one **user** (id = a short name such as `tym83`), and that user
id is what touches, signals, approvals and feedback record as `by`, so the
history is the same whichever way the person signed in. A principal with no
mapping uses its GitHub login, or the email's local part prefixed `oidc:`…
only after it is admitted (below).

## Access (forked from aeman PR #363's model, one namespace)

Kubernetes-style roles and bindings, kept in the data repository so every
change is a commit with an author:

```yaml
# access/policy.yaml
users:
  tym83: {github: tym83, emails: [timur@aenix.eu]}
  anna:  {emails: [anna@aenix.eu]}
admins: [tym83]                 # everything, including this policy
bindings:
  - {role: editor, users: [anna]}
  - {role: viewer, groups: ["domain:aenix.io"]}   # anyone signed in with a verified @aenix.io email
roles:                          # built-in viewer, editor and reviewer; custom ones allowed
  viewer: {verbs: [view]}
  editor: {verbs: [view, edit]}
  reviewer: {verbs: [review]}
```

- **Who may sign in**: a principal mapped to a user, or matched by a group
  (`domain:<d>` for verified emails, `github-org:<org>` for members of a
  GitHub org — checked with the visitor's token at sign-in). Anyone else gets
  "no access" after the provider round trip, and no session.
- **Verbs**: `view` (every read: UI, REST GET, MCP read tools), `edit`
  (every write), `admin` (the policy itself, settings, mailboxes, connectors,
  approving sends). Approving a send also requires `edit`. `review` (the
  built-in `reviewer` role, which a policy cannot redefine) gives nothing of
  the CRM: its holder signs in to the Forms section's CFP review only, sees the
  calls for papers whose `reviewers` list their login, reads their submissions
  with the speaker's identity hidden (every field whose name says name, email,
  company, bio, LinkedIn, GitHub, Twitter, phone, previous talks or co-speaker),
  and scores them. A reviewer has no MCP access. Field-level hiding for the
  other roles (finance fields, for example) is not part of the model: a viewer
  reads every field.
- `GET /api/access` answers anyone signed in with their own `login` and
  `role`; the policy and the review stay admin-only.
- Exporting to CSV (a record list, a dashboard block or its drill-down)
  requires `edit`. The export first records itself (`POST /api/crm/exports`),
  and the file's text cells that start with `=`, `+`, `-`, `@`, a tab or a
  carriage return get a leading `'`, so a spreadsheet does not run them as
  formulas.
- **Audit log**: each sign-in (refused ones too), sign-out, MCP token grant
  and export is a record in the data repository, `audit/<yyyy>/<mm>/<id>.yaml`
  (`kind`, `actor`, `at`; `what` is the provider of a sign-in or the list an
  export took, `count` the rows exported, `detail` the principal or the view).
  Admins read it at `GET /api/crm/audit` (`?month=2026-12`, `kind=`,
  `actor=`), newest first, at most 1000 records.
- Bootstrap: `AEMARKET_ADMINS` (comma-separated principals) are admins even
  with an empty policy, so the first sign-in can write the policy.
- An **Access** screen (admins only): users, their identities, roles, a
  "who can do what" review (`GET /api/access/review`), edit and save (a
  commit). REST `GET/PUT /api/access/policy` (PUT validates: unknown role,
  duplicate identity, an admin list that would lock everyone out → 422
  problems).
- The rights of a request are computed from the current policy on every
  request (cached until the policy commit changes).

## MCP (forked from aeman `oauth.go`)

`/mcp` is protected by an OAuth 2.1 authorization server of aemarket itself:
RFC 8414 metadata, RFC 9728 protected-resource metadata, RFC 7591 dynamic
client registration (capped registry, persisted), authorization code with PKCE
S256, the consent screen for non-loopback redirects. The authorize step signs
the visitor in through the same providers (provider choice page) and admits
them by the same policy; the bearer token is an aemarket token bound to the
user, and each tool checks the same verbs. REST takes the same token (see
[MCP and REST](mcp.md)). Claude connects with
`claude mcp add --transport http aemarket https://<host>/mcp`.

## What stays

The domain, the store, the service, the REST resources (moved under `/api/`),
the MCP tools, connectors, sequences, the UI (base `/`), the Pipedrive hook,
the mailbox OAuth (it may reuse the OIDC Google client but asks its own
Gmail scopes separately), the chart (renamed, gains the auth env and secret
keys), CI and release (renamed image).

## Tests

TDD as before. Sign-in: GitHub and OIDC flows against httptest providers
(a fake OIDC issuer with its own JWKS: wrong signature, wrong audience, wrong
nonce, unverified email, wrong hosted domain → refused); sessions round-trip
encrypted and are refused after expiry; CSRF origin check. Access: a table of
principals × policy × requests → allowed or refused (401 without a session,
403 without the verb), admin bootstrap, policy validation problems, the
review. MCP: metadata, registration, PKCE, consent, token → tool allowed or
refused by verb. No token or secret in any log or error (tested).
