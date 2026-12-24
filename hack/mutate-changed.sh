#!/usr/bin/env bash
# Mutation testing of the Go lines changed since a base commit.
#
#   hack/mutate-changed.sh <base> [report.json]
#
# Gremlins puts one small mistake at a time into the changed lines and runs
# the tests that execute them. A mistake that no test notices is printed with
# its line, as a warning in GitHub Actions. The script fails only when the
# mutation testing itself cannot run: how many unnoticed mistakes are too many
# is not decided here.
set -euo pipefail
cd "$(dirname "$0")/.."

base=${1:?usage: hack/mutate-changed.sh <base> [report.json]}
report=${2:-$(mktemp)}
summary=${GITHUB_STEP_SUMMARY:-/dev/stdout}

started=$(date +%s)
rc=0
# --schemata builds the tests once for all mistakes. The memory limit is for
# mistakes that make a loop endless: one of them took 24 GB. A change without Go lines
# that run ends with 20, one whose mistakes all time out with 19.
gremlins unleash --diff "$base" --schemata --test-memory-limit 2G --output "$report" --output-statuses lct . || rc=$?
case $rc in
  0 | 19 | 20) ;;
  *) echo "gremlins could not run (exit $rc)" >&2; exit "$rc" ;;
esac
[ -s "$report" ] || { echo "No mistakes to try in the changed lines." >> "$summary"; exit 0; }

mutations() { jq -r --arg s "$1" '.files[] | .file_name as $f | .mutations[] | select(.status == $s) | [$f, .line, .type, .function] | @tsv' "$report"; }
killed=$(mutations KILLED | wc -l)
lived=$(mutations LIVED | wc -l)
uncovered=$(mutations "NOT COVERED" | wc -l)

if [ "${GITHUB_ACTIONS:-}" = true ]; then
  mutations LIVED | while IFS=$'\t' read -r file line type fn; do
    echo "::warning file=$file,line=$line,title=No test notices a mistake here::$type in $fn changes the program and every test still passes"
  done
fi
{
  echo "### Mutation testing of the changed Go lines"
  echo
  echo "$((killed + lived + uncovered)) mistakes in $(($(date +%s) - started)) s: $killed noticed by a test, $lived not noticed, $uncovered in lines no test executes."
  if [ $((lived + uncovered)) -gt 0 ]; then
    echo
    echo "| Not noticed in | Mistake | Function |"
    echo "|---|---|---|"
    { mutations LIVED; mutations "NOT COVERED" | sed 's/$/ (no test executes the line)/'; } | awk -F'\t' '{ printf "| `%s:%s` | %s | %s |\n", $1, $2, $3, $4 }'
  fi
} >> "$summary"
