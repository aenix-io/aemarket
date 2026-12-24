#!/usr/bin/env bash
# Proves that the linter keeps the portal module behind pkg/crmapi: it puts
# a package with each forbidden import into each guarded directory, and a
# package with the allowed one, and checks the linter's verdicts.
set -euo pipefail
cd "$(dirname "$0")/.."

module=github.com/aenix-io/aemarket
probe=zz_import_probe
created=()
cleanup() {
  for d in "${created[@]}"; do
    rm -rf "${d:?}/$probe"
    rmdir "$d" 2>/dev/null || true # the module may not exist yet
  done
}
trap cleanup EXIT

put() { # directory, import
  mkdir -p "$1/$probe"
  created+=("$1")
  printf '// Package probe is written by hack/check-portal-imports.sh.\npackage probe\n\nimport _ "%s"\n' "$module/$2" >"$1/$probe/probe.go"
}

lint() { golangci-lint run --enable-only depguard "./$1/$probe/..." 2>&1; }

failed=0
for dir in pkg/portal internal/portal; do
  for import in pkg/sales internal/service internal/store internal/crmbridge; do
    put "$dir" "$import"
    if out=$(lint "$dir"); then
      echo "FAIL: $dir may import $import"
      failed=1
    elif ! grep -q "import '$module/$import' is not allowed" <<<"$out"; then
      printf 'FAIL: the linter stopped for another reason:\n%s\n' "$out"
      failed=1
    else
      echo "ok: $dir may not import $import"
    fi
  done
  put "$dir" pkg/crmapi
  if out=$(lint "$dir"); then
    echo "ok: $dir may import pkg/crmapi"
  else
    printf 'FAIL: %s may not import pkg/crmapi:\n%s\n' "$dir" "$out"
    failed=1
  fi
done
exit "$failed"
