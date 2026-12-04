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

The disposable fixture writes 650 unique generated PNGs to a fresh temporary
directory and decodes them through the normal image decoder. The images stay on
disk while the board is open. Graceful app shutdown removes the fixture; the
native smoke runner also supplies and cleans an isolated temporary root. A
corrupt or unreadable PNG falls back to its deterministic generated image. It
has 458 directed links. The fixture does not read Loom repositories.

| Slice | Status | Evidence / acceptance check |
| --- | --- | --- |
| Camera pan, anchored zoom, Fit, recenter, reset and reopen | Partial | MyGo `ui.NewTester` routes pan, pinch, Fit and Ctrl+0; the implementation accepts Ctrl/Super, but Cmd is not separately asserted. `camera_test.go` uses a fresh temp fixture, writes camera state to `camera.json`, checks reset preserves viewport center, checks reset wins over the prior Fit intent, then constructs a second board instance from the same fixture directory and asserts the saved camera. This is not a native process relaunch. The local JSON sidecar is not Loom's SQLite persistence or async camera queue. |
| Selection and modifiers | Partial | `ui.NewTester` replays click, Shift multi-select and marquee. Ctrl modifier playback uses pinned `CodeDown/CodeUp`, because `HoldModifiers` is not included in later pointer events in MyGo v0.10.0. |
| Relationship creation and validation | Partial | Tester replays Ctrl-drag and the Loom-inspired `d`/`s` target tools; accepts valid edge and rejects self, duplicate, missing endpoint and cycle with visible status state. Escape cancels. The key tools require one selected image. |
| Reverse and undo | Partial | Tester replays `R`, reverse drag and Ctrl+Z. Undo covers relationship changes only. The `R` two-step interaction is an experiment affordance, not claimed as Loom's control parity. |
| View/Edit and loose images | Partial | Tester asserts a loose card changes rendered pixels when hidden in View and restored in Edit. This does not match Loom's linked-cluster layout/filtering in all cases. |
| Rearrange and geometry persistence/reopen | **Gap** | Cards cannot be rearranged. Only the shared camera is persisted in the experiment sidecar; node geometry is not written. |
| Loom thumbnail / preview lookup and fallback tiers | **Gap** | Acceptance not implemented: resolve a generated fixture through Loom's actual preview/thumbnail service, exercise decode failure and tier fallback/retry, and compare resulting geometry. Current PNGs are synthetic local files. |
| Controls, native smoke, IME/dialog/window behavior | **Gap / partial** | Native smoke is available below. There is no complete toolbar/control parity, IME, dialogs, native window behavior, accessibility review, or native pinch proof. |
| Visual parity and performance | **Not claimed** | No matched Loom reference capture, independent visual review, frame-gap/p95/max, >34 ms count, or comparable CPU/GPU report is included. |

`evidence/historical-native-smoke-before-camera-reset.png` is a historical
synthetic capture from before the current toolbar and reset controls. It shows
the known card-label overlap at this density. It is not current UI evidence, a
matched Loom comparison, or proof of visual parity.

The synthetic journey persists only camera state in a local `camera.json` file
beside generated fixture PNGs. It tests last-intent ordering synchronously
(Fit, then reset) and reopen behavior. It does not implement Loom's async write
queue, repository-scoped state, or SQLite behavior. Loom source remains
authoritative. Relevant references include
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
Nix shell does not provide. The captured click/mode-toggle/Fit/reset/drag smoke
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
of its current screenshot and trace. It removes its freshly built binary and
isolated fixture root on normal exit, test failure, timeout, or catchable signal.
`SIGKILL`, power loss, or abrupt worker teardown cannot run shell cleanup; those
events can leave the isolated fixture root under the printed smoke artifact
directory.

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
