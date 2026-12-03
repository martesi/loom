# MyGo native board experiment

This is a standalone desktop proof of concept. It does not change Loom's Wails,
React, or canvas implementation. It pins [`github.com/egoist/mygo` v0.10.0](https://github.com/egoist/mygo/tree/v0.10.0).

## Verified API and implementation

The pin was resolved from the v0.10.0 tag at commit
`ebde9399baf2734b3361856a53f4036859973d1d`; its `go.mod` requires Go 1.27.3.
The experiment uses `ui.Box(...).HandleInput(...)`, `Element.Draw`,
`Painter.Fill/Image/Line/Text`, and MyGo's `InputPointer*`, `InputScroll`, and
`InputZoom` events. These names and semantics were checked in the pinned source:
`ui/api_gen.go`, `ui/paint.go`, `ui/handler.go`, `ui/element.go`, and
`ui/keys.go`. `Painter.Transform` exists, but this proof uses an explicit
camera transform in retained board state to make coordinate and anchor logic
directly testable.

## Fixture and behaviors

The local deterministic fixture creates 650 distinct in-memory synthetic
thumbnail bitmaps and 458 graph links. No real repository data is read.

| Behavior | Evidence/status |
| --- | --- |
| Marquee, middle/right drag and Space-left drag pan, scroll pan | MyGo-routed tests and desktop state assertions pass. Marquee selects partially intersected cards. |
| Pointer-anchored zoom | MyGo-routed pinch and desktop Ctrl-wheel assertions pass. A native pinch was not tested. |
| Select one / multi-select with Shift | MyGo-routed and desktop assertions pass. |
| Create relationship by Ctrl/Super-drag | Direct handler and desktop Ctrl-drag assertions pass. MyGo's headless drag API cannot attach modifiers. |
| Reverse selected relationship with `R` | MyGo-routed and desktop assertions pass. `R` is an experiment-only affordance; Loom exposes reverse through its action catalog, not a documented shortcut. |
| Remove selected relationship with Delete/Backspace | MyGo-routed and desktop assertions check the exact removed edge. |
| Toggle View/Edit with `V`, preserve camera | MyGo-routed and desktop assertions pass. View blocks relationship changes, but is not full Loom mode behavior. |
| Shift+1 Fit supersedes pending recenter | Pending camera operations and MyGo-routed Fit have tests; desktop Fit has a state assertion. `C` recenters the first selected card in this experiment. |

The POC does not implement Loom's graph validity rules, relationship edge
selection gestures beyond nearest-edge hit testing, full mode-specific edit policy,
persisted camera, accessibility, or undo. The synthetic thumbnails are unique
generated images, not representative product imagery. No comparative frame-gap
or memory benchmark was run: there is no equivalent Loom run with the same
fixture geometry and runner in this checkpoint.

## Reproduce

From the repository root, with the repo's Nix flake:

```sh
nix develop --command bash -lc 'cd experiments/mygo-board && go test ./...'
nix develop --command bash -lc 'cd experiments/mygo-board && go build -o /tmp/opencode/mygo-board .'
nix shell nixpkgs#gtk3 --command bash -lc 'gtk3=$(dirname "$(dirname "$(readlink -f "$(command -v gtk-launch)")")"); LD_LIBRARY_PATH="$gtk3/lib:${LD_LIBRARY_PATH:-}" nix develop .#e2e --command bash -lc "MYGO_GPU=0 xvfb-run -a /tmp/opencode/mygo-board"'
```

The final command opens the native Linux desktop app with a local fixture; it
does not compile to WASM. Linux MyGo needs GTK3, which the repository's default
Nix shell does not provide. The captured click/mode-toggle/Fit/drag smoke
sequence builds the current source in a fresh directory, prints the binary hash
and Go build information, asserts state from opt-in input traces, and captures
a screenshot. Run it with:

```sh
nix shell nixpkgs#gtk3 --command bash -lc 'gtk3=$(dirname "$(dirname "$(readlink -f "$(command -v gtk-launch)")")"); export LD_LIBRARY_PATH="$gtk3/lib:${LD_LIBRARY_PATH:-}"; nix develop .#e2e --command bash -lc "bash experiments/mygo-board/smoke.sh"'
```

`MYGO_GPU=0` requests MyGo's software path. The smoke run logs the value of
`Painter.Accelerated`; this does not identify a particular renderer or prove
GPU acceleration, Windows behavior, native accessibility, or IME.

The tracked `evidence/initial.png` and `evidence/after-input.png` are historical
captures from an earlier prototype. They show the old `F` Fit shortcut and are
not evidence of the current Shift+1 behavior. The smoke run prints the location
of its current screenshot and trace; it removes its freshly built binary on exit.

## Friction and artifacts

- Linux MyGo needs GTK3, which the default shell does not provide. The smoke
  command supplies it separately. It uses X focus rather than window-manager
  activation, and asserts that a keyboard action changed the selected edge.
- Fit-all compresses the synthetic grid far enough that labels overlap. The
  experiment prioritizes retained camera/input logic over dense-board styling.
- A warm-frame comparison is intentionally omitted. Fixture and runner parity
  with Loom has not been established.
