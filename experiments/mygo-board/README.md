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

## Scope inventory and acceptance evidence

The disposable fixture writes 650 unique generated PNGs to a temporary directory,
decodes them through the normal image decoder, and removes the directory after
loading. A corrupt or unreadable PNG falls back to its deterministic generated
image. It has 458 directed links. Committed fixture tests use only synthetic
data. Optional local-only `--repo` mode copies a supplied Loom repository into
a disposable directory, remaps media paths inside the copy, and uses Loom's
`ImageService.LoadCanvas` and rendition handlers. It skips external symlinks and
refuses to proceed if image sources are not present in the copied repository.
Repository-mode diagnostics expose only stage names and aggregate counts. No
private run artifacts are tracked.

| Slice | Status | Evidence / acceptance check |
| --- | --- | --- |
| Camera pan, anchored zoom, Fit, recenter | Partial | `go test ./...`: MyGo `ui.NewTester` replays pan, pinch and Shift+1; state assertions cover anchor and camera. No persisted camera or Ctrl/Meta+0 reset. |
| Selection and modifiers | Partial | `ui.NewTester` replays click, Shift multi-select and marquee. Ctrl modifier playback uses pinned `CodeDown/CodeUp`, because `HoldModifiers` is not included in later pointer events in MyGo v0.10.0. |
| Relationship creation and validation | Partial | Tester replays Ctrl-drag; accepts valid edge and rejects self, duplicate, missing endpoint and cycle with visible status state. Escape cancels. Loom's `d`/`s` source/target controls are not implemented. |
| Reverse and undo | Partial | Tester replays `R`, reverse drag and Ctrl+Z. Undo covers relationship changes only. The `R` two-step interaction is an experiment affordance, not claimed as Loom's control parity. |
| View/Edit and loose images | Partial | Tester asserts a loose card changes rendered pixels when hidden in View and restored in Edit. This does not match Loom's linked-cluster layout/filtering in all cases. |
| Rearrange, persistence, reopen | **Gap** | Acceptance not implemented: drag a node, assert stored geometry, close/reopen with the same fixture and assert geometry and camera. |
| Loom thumbnail / preview lookup and fallback tiers | **Gap** | Acceptance not implemented: resolve a generated fixture through Loom's actual preview/thumbnail service, exercise decode failure and tier fallback/retry, and compare resulting geometry. Current PNGs are synthetic local files. |
| Controls, native smoke, IME/dialog/window behavior | **Gap / partial** | Native smoke is available below. There is no complete toolbar/control parity, IME, dialogs, native window behavior, accessibility review, or native pinch proof. |
| Visual parity and performance | **Not claimed** | No matched Loom reference capture, independent visual review, frame-gap/p95/max, >34 ms count, or comparable CPU/GPU report is included. |

Repository mode accepts an optional viewport and camera override. For example:

```sh
nix develop --command bash -lc 'cd experiments/mygo-board && go run . --repo /path/to/local/loom-repository --width 1707 --height 924 --zoom 0.05 --camera-x 0 --camera-y 0'
nix develop --command bash -lc 'cd experiments/mygo-board && go run . --repo /path/to/local/loom-repository --inspect'
```

The first command opens the native experiment. The second prints aggregate
image, link, geometry-fallback, and thumbnail-fallback counts, then removes the
temporary copy. Persisted geometry is used where available. A fallback count
means geometry is not matched. The loader rejects sources outside the supplied
repository instead of reading them. A real-board comparison still requires the
same resolved sources on both sides and an in-gesture timing harness. No real-
board comparison is claimed here.

`evidence/current-native-smoke.png` is a current synthetic capture after Fit.
It shows the known card-label overlap at this density. It is not a matched Loom
comparison and does not establish visual parity.

Loom source remains authoritative. Relevant references include
`frontend/e2e/canvas-preview.spec.ts`, `shared-camera-modes.spec.ts`,
`board-behaviors.spec.ts`, `relationship-editing.spec.ts`,
`frontend/src/components/canvas/canvas-camera.ts`, and
`internal/service/preview_handler.go`. This standalone experiment is not a Loom
implementation and these slices are not a parity claim.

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
- The default Nix shell does not provide Pango, so headless tester runs log that
  text cannot render. Use the GTK3/e2e smoke command for a rendered native
  screenshot; this limitation prevents claiming text-rendering parity from Go
  unit tests alone.
- Fit-all compresses the synthetic grid far enough that labels overlap. The
  experiment prioritizes retained camera/input logic over dense-board styling.
- A warm-frame comparison is intentionally omitted. Fixture and runner parity
  with Loom has not been established.
