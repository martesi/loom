#!/usr/bin/env bash
set -euo pipefail

binary=${1:-/tmp/opencode/mygo-board}
log=/tmp/opencode/mygo-board.log
first=/tmp/opencode/mygo-board.png
after=/tmp/opencode/mygo-board-after-input.png

MYGO_GPU=0 timeout 18s xvfb-run -a bash -lc '
  "$1" >"$2" 2>&1 & app=$!
  trap "kill $app 2>/dev/null || true" EXIT
  for _ in $(seq 1 8); do
    window=$(xdotool search --name "Loom native canvas experiment" 2>/dev/null | head -1 || true)
    [ -n "$window" ] && break
    sleep 1
  done
  test -n "$window"
  import -window "$window" "$3"
  xdotool mousemove --window "$window" 65 70 click 1
  xdotool key v; xdotool key v; xdotool key f
  xdotool mousemove --window "$window" 65 70 mousedown 1
  xdotool mousemove 260 230
  xdotool mouseup 1
  sleep 1
  import -window "$window" "$4"
  kill "$app"
  wait "$app" || true
  trap - EXIT
' _ "$binary" "$log" "$first" "$after"
