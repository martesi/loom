#!/usr/bin/env bash
set -euo pipefail
umask 077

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
exec > >(tee "$dir/runner.stdout.log") 2>&1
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
repo_root=$(git -C "$source_dir" rev-parse --show-toplevel)
source_revision=$(git -C "$repo_root" rev-parse HEAD)
source_tree_sha256=$(cd "$source_dir" && find . -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum | awk '{print $1}')
git -C "$repo_root" status --porcelain=v1 --untracked-files=all >"$dir/git-status.txt"
{
  echo "schema=mygo-smoke-provenance-v1"
  echo "created_utc=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "git_revision=$source_revision"
  echo "source_tree_sha256=$source_tree_sha256"
  if [[ -s "$dir/git-status.txt" ]]; then
    echo "git_worktree_status=dirty"
    cat "$dir/git-status.txt"
  else
    echo "git_worktree_status=clean"
  fi
} >"$dir/provenance.txt"
(cd "$source_dir" && go build -o "$binary" .)
echo "Built current source: $source_dir"
sha256sum "$binary"
go version -m "$binary"
{
  echo "binary_sha256=$(sha256sum "$binary" | awk '{print $1}')"
  go version
  go version -m "$binary"
} >>"$dir/provenance.txt"
cat "$dir/provenance.txt"
trace=1
if [[ "${MYGO_COMPARISON_SMOKE:-0}" == 1 ]]; then trace=0; fi
MYGO_GPU=0 MYGO_TRACE="$trace" TMPDIR="$fixture_dir" timeout 45s xvfb-run -a -s "-screen 0 1920x1080x24" bash -lc '
  if [[ "${MYGO_SYNTHETIC_SNAPSHOT:-0}" == 1 ]]; then
    "$1" synthetic --output "$2/fixtures/snapshot"
    export MYGO_SNAPSHOT_DIR="$2/fixtures/snapshot"
  fi
  "$1" >"$2/app.log" 2>&1 & app=$!
  trap "kill $app 2>/dev/null || true; wait $app 2>/dev/null || true" EXIT
  script=smoke.py
  if [[ "${MYGO_COMPARISON_SMOKE:-0}" == 1 ]]; then script=smoke_comparison.py; fi
  python3 -B "$3/$script" "$2"
 ' _ "$binary" "$dir" "$source_dir" >"$dir/smoke.log" 2>&1 &
runner_pid=$!
if wait "$runner_pid"; then
  runner_status=0
else
  runner_status=$?
fi
runner_pid=
cat "$dir/smoke.log"
exit "$runner_status"
