#!/usr/bin/env bash
# Coverage floor gate (S534): fail when a package's statement coverage drops
# below its floor in coverage-floors.txt ("<import path> <min percent>", with
# # comments). Floors only ratchet up: raise one when coverage improves.
#
# Usage: scripts/coverage-floor.sh [go-test-cover-output-file|-]
# With no argument it runs `go test -cover ./...`.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
floors="${COVERAGE_FLOORS:-$root/coverage-floors.txt}"
output="$(mktemp)"
trap 'rm -f "$output"' EXIT

if [[ $# -ge 1 && $1 != "-" ]]; then
  cp "$1" "$output"
elif [[ $# -ge 1 ]]; then
  cat >"$output"
else
  (cd "$root" && go test -cover ./...) >"$output" 2>&1 || {
    grep -v 'no test files' "$output" | tail -40 >&2
    echo "coverage-floor: go test failed" >&2
    exit 1
  }
fi

awk '
  # First file: floors. Second: go test output.
  FNR == NR {
    sub(/#.*/, "")
    if (NF == 0) next
    if (NF != 2) { printf "coverage-floor: bad floors line: %s\n", $0 > "/dev/stderr"; bad = 1; next }
    floor[$1] = $2 + 0
    next
  }
  $1 == "ok" && match($0, /coverage: [0-9.]+%/) {
    pct = substr($0, RSTART + 10, RLENGTH - 11) + 0
    seen[$2] = pct
  }
  END {
    fail = bad
    for (pkg in floor) {
      if (!(pkg in seen)) {
        printf "FAIL %s: no coverage reported (floor %s%%)\n", pkg, floor[pkg]
        fail = 1
      } else if (seen[pkg] < floor[pkg]) {
        printf "FAIL %s: coverage %.1f%% is below its floor %s%%\n", pkg, seen[pkg], floor[pkg]
        fail = 1
      }
    }
    if (fail) exit 1
    n = 0
    for (pkg in floor) n++
    printf "coverage-floor: %d packages at or above their floors\n", n
  }
' "$floors" "$output"
