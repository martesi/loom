#!/usr/bin/env bash
set -euo pipefail

if (($#)); then
  echo "smoke.sh builds the current source and does not accept a binary argument" >&2
  exit 2
fi
source_dir=$(cd "$(dirname "$0")" && pwd)
mkdir -p /tmp/opencode
dir=$(mktemp -d /tmp/opencode/mygo-smoke.XXXXXX)
binary=$dir/mygo-board
fixture_dir=$dir/fixtures
mkdir -m 700 "$fixture_dir"
runner_pid=

cleanup() {
  status=$?
  trap - EXIT HUP INT TERM
  if [[ -n "$runner_pid" ]]; then
    kill "$runner_pid" 2>/dev/null || true
    wait "$runner_pid" 2>/dev/null || true
  fi
  if ! rm -rf -- "$fixture_dir"; then
    echo "Failed to remove isolated fixture directory: $fixture_dir" >&2
    status=1
  fi
  if [[ -e "$fixture_dir" ]]; then
    echo "Isolated fixture directory remains: $fixture_dir" >&2
    status=1
  else
    echo "Cleaned isolated fixture root: $fixture_dir"
  fi
  rm -f -- "$binary" || status=1
  exit "$status"
}

trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
echo "Artifacts: $dir"
(cd "$source_dir" && go build -o "$binary" .)
echo "Built current source: $source_dir"
sha256sum "$binary"
go version -m "$binary"
MYGO_GPU=0 MYGO_TRACE=1 TMPDIR="$fixture_dir" timeout 45s xvfb-run -a bash -lc '
  "$1" >"$2/app.log" 2>&1 & app=$!
  trap "kill $app 2>/dev/null || true; wait $app 2>/dev/null || true" EXIT
  python3 "$3/smoke.py" "$2"
' _ "$binary" "$dir" "$source_dir" &
runner_pid=$!
if wait "$runner_pid"; then
  runner_status=0
else
  runner_status=$?
fi
runner_pid=
exit "$runner_status"
