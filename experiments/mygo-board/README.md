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
| Pan by dragging the blank surface; preserve zoom | Logic test passes; desktop input sequence attempted. |
| Pointer-anchored zoom | Logic test passes; wheel with Ctrl and MyGo pinch are wired. |
| Select one / multi-select with Shift | Logic test passes. |
| Create relationship by Ctrl/Super-drag from one image to another | Logic test passes, matching Loom's modifier-drag convention. |
| Reverse selected relationship with `R` | Logic test passes. `R` is an experiment-only affordance; Loom exposes reverse through its action catalog, not a documented shortcut. |
| Remove selected relationship with Delete/Backspace | Logic test passes; matches Loom's relationship action shortcuts. |
| Toggle View/Edit with `V`, preserve camera | Logic test passes. This is a lightweight projection toggle, not full Loom mode behavior. |
| Fit waits for dimensions and overrides a pending fit | Logic test passes. |
| Actual native pointer/keyboard behavior on a visible desktop | Demonstrated under Xvfb: opened native window, clicked, toggled View/Edit, ran Fit, and dragged. Screenshots are in `evidence/`. This did not exercise native link creation/reversal/removal end-to-end. |

The POC does not implement Loom's graph validity rules, relationship edge
selection gestures beyond nearest-edge hit testing, mode-specific edit policy,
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
sequence runs with:

```sh
nix shell nixpkgs#gtk3 --command bash -lc 'gtk3=$(dirname "$(dirname "$(readlink -f "$(command -v gtk-launch)")")"); export LD_LIBRARY_PATH="$gtk3/lib:${LD_LIBRARY_PATH:-}"; nix develop .#e2e --command bash -lc "bash experiments/mygo-board/smoke.sh"'
```

`MYGO_GPU=0` intentionally selects MyGo's software path. The process did not
query or log `Painter.Accelerated`, so this report does not claim a measured
backend, GPU acceleration, Windows behavior, native accessibility, or IME.

## Friction and artifacts

- The first unit-test run exposed a test assumption: deleting a selected node
  also removes its incident links. The assertion was corrected to check that
  the selected edge was removed and that the node selection cleared. The
  complete suite then passed.
- The first desktop launch failed because MyGo could not load `libgdk-3.so.0`;
  the Nix shells include GTK4 but not GTK3. `nix shell nixpkgs#gtk3` supplied the
  missing runtime. The retry opened a real native window, and xdotool exercised
  click, mode toggle, Fit and drag. `/tmp/opencode/mygo-board.log` was empty.
- An earlier Xvfb probe also failed when `xdotool windowactivate` reported that
  no window manager supported `_NET_ACTIVE_WINDOW`. The passing smoke script
  does not request window-manager activation; it addresses the window directly.
- Fit-all compresses the synthetic grid far enough that labels overlap. The
  experiment prioritizes retained camera/input logic over dense-board styling.
- A warm-frame comparison is intentionally omitted. Fixture and runner parity
  with Loom has not been established.
