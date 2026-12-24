#!/usr/bin/env bash
# Builds the program and serves it at 127.0.0.1:8790 with the fictional data
# of e2e/demo, for the site check (agent-proof-web.yaml). It runs in the
# Playwright container, which has Node and git but no Go.
set -euo pipefail
cd "$(dirname "$0")/.."

if ! command -v go > /dev/null; then
  version=$(sed -nE 's/^go ([0-9.]+)$/\1/p' go.mod)
  sum=$(node -e '
    fetch("https://go.dev/dl/?mode=json&include=all").then((r) => r.json()).then((all) => {
      const file = all.find((v) => v.version === process.argv[1])?.files.find((f) => f.filename.endsWith("linux-amd64.tar.gz"));
      console.log(file.sha256);
    });' "go$version")
  tools=$(mktemp -d)
  curl -fsSL -o "$tools/go.tar.gz" "https://go.dev/dl/go$version.linux-amd64.tar.gz"
  echo "$sum  $tools/go.tar.gz" | sha256sum --check --quiet
  tar -xzf "$tools/go.tar.gz" -C "$tools"
  export PATH="$tools/go/bin:$PATH"
fi

(cd web && npm ci --no-audit --no-fund && npm run build)
CGO_ENABLED=0 go build -buildvcs=false -o aemarket ./cmd/aemarket

data=$(mktemp -d)
cp -R e2e/demo "$data/seed"
export GIT_AUTHOR_NAME=Demo GIT_AUTHOR_EMAIL=demo@northwind.test GIT_COMMITTER_NAME=Demo GIT_COMMITTER_EMAIL=demo@northwind.test
git init -q --bare -b main "$data/store.git"
git -C "$data/seed" init -q -b main
git -C "$data/seed" add .
git -C "$data/seed" commit -q -m "demo data"
git -C "$data/seed" push -q "$data/store.git" main

exec ./aemarket serve --listen 127.0.0.1:8790 --data-repo "$data/store.git" --data "$data/clone" --dev-login olga --dev-fake-connectors
