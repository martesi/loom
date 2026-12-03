#!/usr/bin/env bash
set -euo pipefail

binary=${1:-/tmp/opencode/mygo-board}
dir=$(mktemp -d /tmp/opencode/mygo-smoke.XXXXXX)
echo "Artifacts: $dir"
MYGO_GPU=0 MYGO_TRACE=1 timeout 45s xvfb-run -a bash -lc '
  "$1" >"$2/app.log" 2>&1 & app=$!
  trap "kill $app 2>/dev/null || true; wait $app 2>/dev/null || true" EXIT
  python3 "$3/smoke.py" "$2"
' _ "$binary" "$dir" "$(cd "$(dirname "$0")" && pwd)"
