#!/usr/bin/env bash
set -euo pipefail

if (($#)); then
  echo "smoke.sh builds the current source and does not accept a binary argument" >&2
  exit 2
fi
source_dir=$(cd "$(dirname "$0")" && pwd)
dir=$(mktemp -d /tmp/opencode/mygo-smoke.XXXXXX)
binary=$dir/mygo-board
trap 'rm -f "$binary"' EXIT
echo "Artifacts: $dir"
(cd "$source_dir" && go build -o "$binary" .)
echo "Built current source: $source_dir"
sha256sum "$binary"
go version -m "$binary"
MYGO_GPU=0 MYGO_TRACE=1 timeout 45s xvfb-run -a bash -lc '
  "$1" >"$2/app.log" 2>&1 & app=$!
  trap "kill $app 2>/dev/null || true; wait $app 2>/dev/null || true" EXIT
  python3 "$3/smoke.py" "$2"
' _ "$binary" "$dir" "$source_dir"
