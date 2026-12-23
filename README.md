# aemarket

Standalone account-based outreach: target companies, the people in them,
every touch and reaction, market signals, and a hand-over to Pipedrive once
someone answers commercially. Data lives in your private Git repository;
each change is a commit attributed to the acting user.

[Русская версия](README.ru.md)

The product has its own GitHub and generic OpenID Connect sign-in, encrypted
14-day sessions, access policy, and OAuth-protected MCP endpoint. It does not
need aeman running. The only runtime library shared with aeman is `pkg/gitstore`.

## Run locally

```sh
export GOFLAGS=-p=2
git init --bare /tmp/aemarket-demo.git
make build
nice ./aemarket serve --listen 127.0.0.1:8790 \
  --data-repo /tmp/aemarket-demo.git --data /tmp/aemarket-demo \
  --dev-login "$USER" --dev-fake-connectors
open http://127.0.0.1:8790/
```

`--dev-login` makes the named user an administrator. Both development flags
are refused on non-loopback listeners. Fake connectors let you try mailbox,
enrichment and sequence workflows without outside accounts or sending mail.

## Deploy

Use HTTPS, a service credential for the data repository, a persistent data
volume, a session encryption key, and at least one sign-in provider. Configure
`AEMARKET_ADMINS=github:your-login` or `oidc:you@example.com` for the first
administrator, then manage users and roles in **Access**.

See [deployment instructions](docs/deploy.md) for Google Workspace, GitHub,
secrets, Helm, mailbox consent and Claude. Configuration is in [.env.example](.env.example).
The image is `ghcr.io/aenix-io/aemarket`; the chart is `charts/aemarket`.

The UI is at `/`, REST at `/api/`, MCP at `/mcp`, and health at `/healthz`.

```sh
claude mcp add --transport http aemarket https://market.example.com/mcp
```

## Inside

- `pkg/sales`: domain rules, scoring, outreach sequences and reports.
- `internal/store`: the sales repository's layout and its in-memory cache.
- `pkg/platform`: the parts sibling products such as aefin import as well.
  `gitdb` is the Git-backed store engine with its background synchronization,
  `authn` the sign-in, encrypted sessions, CSRF checks and MCP OAuth,
  `access` the users, additive roles and bindings, `blobstore` the file
  bytes, `brand` an installation's names, logos and colours, `ratelimit`
  the request limits, and `problem` the JSON error answers.
- `pkg/crmapi`: the only way a module such as the portals reaches companies,
  people and deals; `internal/crmbridge` implements it over the service, and
  the linter refuses the other imports.
- `internal/server`: aemarket's routes and their access checks.
- `internal/service`, `internal/api`, `internal/mcptools`: shared actions,
  REST resources and the MCP tools, which cover the same operations
  ([MCP and REST](docs/design/mcp.md)).
- `web`: React UI embedded in the Go binary.

See [sales design](docs/design/sales.md) and [standalone design](docs/design/standalone.md).

## Development

```sh
export GOFLAGS=-p=2
nice go test -race ./...
nice ~/go/bin/golangci-lint run
cd web
nice npm run typecheck
TZ=UTC nice npx vitest run
nice npm run build
```

Install frontend dependencies with `npm ci` when needed. `make build` uses
installed dependencies and builds the frontend and binary. Do not commit
provider secrets, session files or mailbox encryption keys.

## License

Apache License 2.0; see [LICENSE](LICENSE).
