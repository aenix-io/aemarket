# Deploying aemarket

aemarket serves its own UI, REST API and MCP endpoint. Put its HTTP listener
behind an HTTPS reverse proxy at a dedicated origin such as
`https://market.example.com`. Forward `/` to aemarket, preserving paths.
Set `AEMARKET_PUBLIC_URL` to that origin, without a path. Browser sessions use
Secure, HttpOnly, SameSite=Lax cookies; API mutations require an exact matching
Origin. Plain HTTP development uses `--dev-login` on loopback.

The public forms (`/f/…`) limit submissions per client address and per form.
By default the client address is the direct peer, and `X-Forwarded-For` is
ignored, because anyone can write that header. Behind a reverse proxy, set
`AEMARKET_TRUSTED_PROXIES` to the proxy's addresses as comma-separated CIDRs
(for example `10.244.0.0/16`, the pod network of the ingress controller).
`X-Forwarded-For` is then read only on a request whose direct peer is in one of
them, and the client is the rightmost address in the header that is not a
trusted proxy.

Every response of the application carries `X-Content-Type-Options: nosniff`,
`Referrer-Policy: same-origin`, `X-Frame-Options: DENY` and a Content Security
Policy with `default-src 'self'` and `frame-ancestors 'none'`. The browser view
of a stand may be framed by the application itself (`SAMEORIGIN`), and the
public forms and the published content media keep their own embedding rules.

## Repository and service credential

Create an empty private repository, for example
`https://github.com/your-org/aemarket-data.git`. Set `AEMARKET_REPO` to its clone
URL and `AEMARKET_GIT_TOKEN` to a service credential with Contents read/write
on that repository. A GitLab project token with `write_repository` also works.
Only this service credential accesses the data repository. Users do not need
forge repository permissions. Protect direct repository writes: anyone who
can push can change the access policy outside the application's controls.

Mount persistent storage at `AEMARKET_DATA` (the chart uses `/data`). Run one
replica: the clone has one writer. The server initializes `sales.yaml`, commits
changes locally and pushes in the background, replaying after remote changes.
Back up the clone, encrypted session file, client registry and encryption keys.

## Sign-in providers

At least one provider is required outside `--dev-login`. With one configured
provider, sign-in redirects directly to it; with both, users choose a button.

### Google Workspace / generic OIDC

In Google Cloud, create an OAuth client of type **Web application**. Configure
the consent screen for your organization (Internal for a Workspace-only app),
with `openid`, `email` and `profile`. Register this exact redirect URI:

```
https://market.example.com/auth/callback/oidc
```

```sh
AEMARKET_OIDC_ISSUER=https://accounts.google.com
AEMARKET_OIDC_CLIENT_ID=...
AEMARKET_OIDC_CLIENT_SECRET=...
AEMARKET_OIDC_NAME=Google
AEMARKET_OIDC_HOSTED_DOMAIN=example.com
```

The hosted domain is optional. When configured it is both an authorization
hint and a required `hd` claim; it does not itself grant application access.
aemarket verifies the ID token's signature through JWKS, issuer, audience,
expiry, nonce and verified email. PKCE protects the authorization code.

For Keycloak, Dex, Okta or another OpenID Connect provider, set its issuer URL
and client credentials instead. The provider must expose discovery and JWKS
and return a verified email. Leave the Google-specific hosted-domain setting
empty for providers without an `hd` claim.

### GitHub

Create a GitHub OAuth App with homepage `https://market.example.com` and callback:

```
https://market.example.com/auth/callback/github
```

Set `AEMARKET_GITHUB_CLIENT_ID` and `AEMARKET_GITHUB_CLIENT_SECRET`. Sign-in asks
only for `read:user user:email`, never repository access. A GitHub App user
OAuth flow is also supported; expiring user tokens are refreshed. Organization
bindings use membership visible to the visitor's token at sign-in; inaccessible
membership never grants access. Public membership can be used with these scopes;
private membership may require different organization/provider arrangements.

### Session key and first administrator

Generate independent secrets, for example with `openssl rand -hex 32`:

```sh
AEMARKET_PUBLIC_URL=https://market.example.com
AEMARKET_SESSION_KEY=...
AEMARKET_ADMINS=github:your-login,oidc:you@example.com
```

Sessions are opaque random IDs, last 14 days and are persisted with AES-256-GCM
encryption under the session key. Losing or rotating this key invalidates
sessions and MCP tokens. The dynamic client registry persists separately and
contains registered redirect URIs, not provider tokens. Protect both files.

Bootstrap principals are administrators even when no policy exists. Sign in
as one, open **Access**, and save a policy. IDs are stable author names used
for touches, signals, approvals, feedback and commits:

```yaml
# access/policy.yaml in the DATA repository
users:
  tim: {github: tym83, emails: [tim@example.com]}
  anna: {emails: [anna@example.com]}
admins: [tim]
bindings:
  - {role: editor, users: [anna]}
  - {role: viewer, groups: ["domain:example.com"]}
roles:
  viewer: {verbs: [view]}
  editor: {verbs: [view, edit]}
```

The Access screen edits the equivalent JSON representation and shows the
review of users and bindings. Unknown roles, duplicate identities and a policy
that leaves no administrator are rejected with a 422 problem. Keep bootstrap
admins configured until policy admins have been verified.

Unmapped principals need a matching verified domain or GitHub organization
binding to sign in. Once admitted, their default author ID is their GitHub
login or `oidc:<email-local-part>`. Map identities explicitly to avoid unwanted
ID collisions across email domains. `view` allows reads, `edit` allows writes,
and `admin` allows policy, settings, mailboxes, connectors and send approvals.
Admins have all verbs; send approval requires edit as well. Permissions are
recomputed against the current policy on every request.

## Helm

Create a Kubernetes Secret containing `AEMARKET_GIT_TOKEN`,
`AEMARKET_SESSION_KEY` and the configured provider credentials. Never put
secret values in versioned Helm values. Then:

```sh
helm install aemarket ./charts/aemarket \
  --set dataRepo=https://github.com/your-org/aemarket-data.git \
  --set publicURL=https://market.example.com \
  --set auth.admins=github:your-login \
  --set auth.oidcIssuer=https://accounts.google.com
```

The chart reads keys from the existing Secret named `aemarket` by default.
Use an ingress or reverse proxy with HTTPS for the whole origin. `/healthz`
is unauthenticated; `/hooks/pipedrive` has its own Basic authentication.

## Claude and MCP

```sh
claude mcp add --transport http aemarket https://market.example.com/mcp
```

The client discovers aemarket's authorization server, registers a redirect URI,
and signs you in through the same providers and admission policy as the UI.
Remote redirects require explicit browser consent. PKCE S256 is required;
authorization codes are short-lived and single-use. Bearer tokens are aemarket
tokens, not provider credentials, and tools enforce current view/edit/admin
rights. The tools cover what REST does ([MCP and REST](design/mcp.md)), and REST
takes the same bearer token, so a script needs no browser cookie. Tool names
start with `sales_`, `crm_`, `content_` and `assistant_`. Registration is
capped at 512 clients and 30 registrations per minute; persisted clients survive restarts.

To show a link to aeman, set `AEMARKET_AEMAN_URL=https://board.example.com`.
Using the same upstream provider in both products lets an existing provider
session pass through without another password; the applications still keep
independent sessions and access policies.

## Sibling products

Products built on the same platform, such as the finance portal aefin, can
appear in aemarket's sidebar. List them in `AEMARKET_PRODUCTS` as JSON:

```sh
AEMARKET_PRODUCTS='[{"id":"finance","label":"Finance","icon":"finance","url":"https://aefin.example.com","access":"https://aefin.example.com/api/access"}]'
```

`url` is the product's interface and `access` its `GET /api/access`; both
must be HTTPS. The browser asks each `access` address with the visitor's
cookies of that product and shows the product, after aemarket's own
sections, only when it answers 200 with a non-empty `role`. Opening it loads
the product's page. The `access` origins are added to the page's
`connect-src`. `icon` names an icon of the interface's set (`finance`,
`money`, `chart` and others); an unknown name shows a neutral icon.

A sibling product's interface may also read aemarket's data with the
visitor's own aemarket session. `AEMARKET_CORS_ORIGINS` lists its origins,
comma-separated:

```sh
AEMARKET_CORS_ORIGINS=https://aefin.example.com
```

Requests from these origins get CORS headers with credentials on
`GET` and `HEAD` of `/api/access` (the visitor's access) and `/api/crm/`
(companies, deals and the rest of the CRM's reads). Other methods and paths
get none, so writes stay same-origin. In the chart both are under
`siblings` in `values.yaml`.

## Optional connectors

- Pipedrive: `AEMARKET_PIPEDRIVE_TOKEN` and `AEMARKET_PIPEDRIVE_DOMAIN`.
  `AEMARKET_PIPEDRIVE_READONLY=1` permits reports and refuses hand-over.
- Apollo / Clay: `AEMARKET_APOLLO_KEY`, `AEMARKET_CLAY_KEY`; configure routine
  names and the monthly enrichment budget in Settings.
- MailReach: `AEMARKET_MAILREACH_KEY`, `AEMARKET_MAILREACH_WORKSPACE`.
- Time zone: `AEMARKET_TZ`; sequence interval: `AEMARKET_SEQUENCE_INTERVAL`
  (default `5m`).

### Mailboxes

Mailbox consent is separate from sign-in and asks for Gmail access. Enable
the Gmail API and configure a Web application OAuth client with Gmail send
and readonly scopes, `openid` and `email`. Register:

```
https://market.example.com/api/mailboxes/callback
```

Set `AEMARKET_GOOGLE_CLIENT_ID`, `AEMARKET_GOOGLE_CLIENT_SECRET` and
`AEMARKET_SECRET_KEY` (64 hexadecimal digits). You may reuse the Google
sign-in client by adding both redirect URIs and setting both sets of environment
variables; Gmail scopes are requested only when connecting a mailbox.
The mailbox key seals refresh tokens before they enter the data repository.
Keep it separate from the session key. Losing it requires reconnecting mailboxes.

### Pipedrive webhooks

Register `https://market.example.com/hooks/pipedrive` for deal changes and set
HTTP Basic auth matching `AEMARKET_PIPEDRIVE_WEBHOOK_USER` and
`AEMARKET_PIPEDRIVE_WEBHOOK_PASSWORD`. Without a password this route is disabled.

## Client and partner portals

The portals are a program of their own
([tym83/portal](https://github.com/tym83/portal)). The CRM keeps who may enter
them and calls them; they never call the CRM. How it works is in
[design/portal.md](design/portal.md).

Make a key for each face with `portal key --face=client --app=crm`, give it to
the portal and to the CRM, and set for each face:

| Variable | Meaning |
|---|---|
| `AEMARKET_PORTAL_CLIENT_URL` | The portal's internal address, `https://<release>-client-internal.<namespace>.svc`. |
| `AEMARKET_PORTAL_CLIENT_KEY_FILE` | The file with the CRM's key for this face. It is read at every call, so a replaced key needs no restart. |
| `AEMARKET_PORTAL_CLIENT_CA_FILE` | `ca.crt` of the portal's Secret `<release>-internal-ca`. The certificate is always verified. |
| `AEMARKET_PORTAL_CLIENT_ADDRESS` | The address clients open, shown to employees. |

The partner face has the same four with `PARTNER`. In the chart the files come
through `extraVolumes` and `extraVolumeMounts`, the variables through
`extraEnv`. The portal's network policy must admit the CRM's pods.

An administrator may always invite guests. Give other employees the role
**Editor and portals** in Access.

## Local demo

```sh
git init --bare /tmp/aemarket-demo.git
export GOFLAGS=-p=2
make build
nice ./aemarket serve --listen 127.0.0.1:8790 \
  --data-repo /tmp/aemarket-demo.git --data /tmp/aemarket-demo \
  --dev-login "$USER" --dev-fake-connectors
```

Open `http://127.0.0.1:8790/`. The dev user is admin. Fake connectors send no
mail; `POST /api/dev/reply` can simulate a reply, negative answer, bounce or
out-of-office response to a draft. Both flags are loopback-only.
