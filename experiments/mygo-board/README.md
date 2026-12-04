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
| Visual parity and performance | **Bounded comparison input / callback metrics added** | `stage` accepts only an explicitly ordered list of sanitized local thumbnails plus a bounded node/edge scene. `smoke_comparison.py` waits for draw-callback warm-up, restores the starting camera between runs, and reports callback-gap p95/max, gaps above 34 ms, requested pointer displacement, observed camera-transform displacement, and MyGo's backend acceleration report. Callback entry is not proof of presentation. This is not a Loom frame benchmark or visual-parity claim. |

## Bounded local snapshot contract

The comparison path reads only an explicitly staged directory. It is not a Loom
repository adapter. It never scans a repository, opens SQLite, resolves URLs,
or stores original IDs, filenames, labels, or source paths. The caller chooses
the source images and supplies geometry and directed relationships as separate
data. The staging command decodes each image and re-encodes it as PNG, which
drops source metadata. Staged files use opaque names (`0001.png`, `0002.png`,
...).

The on-disk `manifest.json` schema is exactly:

```json
{
  "version": 1,
  "viewport": { "width": 1707, "height": 924 },
  "camera": { "x": 160, "y": 80, "zoom": 0.05 },
  "nodes": [
    { "image": "0001.png", "x": 0, "y": 0, "w": 150, "h": 110 },
    { "image": "0002.png", "x": 480, "y": 0, "w": 150, "h": 110 }
  ],
  "relationships": [{ "source": 0, "target": 1 }]
}
```

The manifest contains no original metadata. Relationship endpoints are
zero-based indexes into `nodes`; direction is preserved. The loader rejects
unknown JSON keys, invalid indexes, self-edges, duplicate directed edges,
unexpected files, and non-numbered image names. On Linux, path components are
opened relative to directory file descriptors with `O_NOFOLLOW`; reads and
writes stay anchored to those descriptors rather than re-resolving checked
path strings. Staging requires an absolute clean destination in a parent
directory owned by the current user and not group/world writable. It creates a
new mode-0700 directory and writes mode-0600 files. The stager does not
recursively remove output on failure: directory names can change after the
program opens them. An incomplete output is left in place for manual cleanup.
Staging is disabled on non-Linux systems.

Limits are enforced by both the stager and loader:

- 2–1,200 nodes and 0–2,400 directed relationships. The synthetic board-scale
  fixture exercises 650 nodes and 458 relationships.
- PNG or JPEG input only; each source file is at most 8 MiB, and the source and
  normalized staged image totals are each at most 256 MiB.
- Each image side is at most 2048 pixels; each image is at most 4 megapixels,
  and the entire snapshot is at most 64 megapixels (up to about 256 MiB of
  decoded RGBA pixels before renderer overhead).
- Node `x`/`y` and right/bottom edges are finite and within ±50,000 world
  units. Width is 100–600 units; height is 80–600 units.
- Camera `x`/`y` are finite and within ±50,000; zoom must be exactly 0.05.
- The visible viewport is fixed at 1707×924. Scene JSON and staged manifest
  JSON are limited to 1 MiB.

Root can prepare a local snapshot without giving the experiment a board path.
First make a `scene.json` containing only `camera`, ordered `nodes` rectangles,
and `relationships`, then pass each local thumbnail in the same node order.
The source file paths are explicit command arguments and are not copied into
the staged manifest:

```sh
nix develop --offline --command bash -lc \
  'cd experiments/mygo-board && go build -o /tmp/opencode/mygo-board .'
/tmp/opencode/mygo-board stage \
  --scene /absolute/local/scene.json \
  --output /absolute/new/path/mygo-snapshot \
  --image /absolute/local/thumb-1.png \
  --image /absolute/local/thumb-2.png
```

The `--output` parent must already exist, be owned by the current user, and not
be group/world writable. The destination must not exist. Use a private directory
for the parent; `/tmp` itself is not accepted.
Add one `--image` for every node. Do not put source paths, original filenames,
IDs, prompts, or other metadata in `scene.json`. The tool strips image metadata
and writes mode-0600 numbered PNGs and a mode-0600 manifest in a mode-0700
directory. If staging fails after creating the output directory, it leaves the
partial directory in place. Review it and remove it manually. The snapshot stays
local; do not add it to Git or upload its images.

To exercise the fixed native comparison path with generated data only:

```sh
MYGO_SYNTHETIC_SNAPSHOT=1 MYGO_COMPARISON_SMOKE=1 \
  nix shell nixpkgs#gtk3 --command bash -lc '
    gtk3=$(dirname "$(dirname "$(readlink -f "$(command -v gtk-launch)")")")
    export LD_LIBRARY_PATH="$gtk3/lib:${LD_LIBRARY_PATH:-}"
    nix develop --offline .#e2e --command bash -lc \
      "MYGO_SYNTHETIC_SNAPSHOT=1 MYGO_COMPARISON_SMOKE=1 bash experiments/mygo-board/smoke.sh"
  '
```

To run the same bounded input with a locally staged snapshot, set
`MYGO_COMPARISON_SMOKE=1` and
`MYGO_SNAPSHOT_DIR=/absolute/path/to/mygo-snapshot`; omit
`MYGO_SYNTHETIC_SNAPSHOT=1`. For example:

```sh
MYGO_COMPARISON_SMOKE=1 MYGO_SNAPSHOT_DIR=/absolute/path/to/mygo-snapshot \
  nix shell nixpkgs#gtk3 --command bash -lc '
    gtk3=$(dirname "$(dirname "$(readlink -f "$(command -v gtk-launch)")")")
    export LD_LIBRARY_PATH="$gtk3/lib:${LD_LIBRARY_PATH:-}"
    nix develop --offline .#e2e --command bash -lc \
      "MYGO_COMPARISON_SMOKE=1 MYGO_SNAPSHOT_DIR=/absolute/path/to/mygo-snapshot bash experiments/mygo-board/smoke.sh"
  '
```

The runner retains its complete stdout, app log, provenance record, worktree
status, and metrics in the printed artifact directory, then removes its built
binary, temporary camera sidecar, generated synthetic snapshot, and isolated
fixture root. The provenance record includes the Git revision, a SHA-256
identity for the MyGo experiment source tree, the binary hash, Go build
information, and whether the source worktree was clean. Artifact files use
owner-only permissions. It does not capture a screenshot by
default. Set `MYGO_CAPTURE_SCREENSHOT=1` only when all input is sanitized; the
runner warns before capture and writes the file with mode 0600. Keep any such
image local and delete it when it is no longer needed. The supplied snapshot is
read-only from the experiment and is not copied into the artifact directory.

Pan metrics separate the requested pointer delta from the observed change in
MyGo's camera transform. They wait for the initial draw callback, then include
one warm-up pan and its inverse, followed by five measured pans with an inverse
restore after each. Each measured pan must start at the exact same float32
camera value as the snapshot camera. Start and final camera values are logged
as float32 bit patterns. Every inverse pan, including the fifth, must end with
the exact initial camera bits. The smoke has a regression check that rejects a
0.0001-unit drift. The pointer path uses 16 real X11 motion steps
over 32×16 px, 20 ms apart. A run is invalid when fewer than two draw callbacks
occur; invalid runs have null gap statistics and fail the smoke. The first and
last gesture boundary gaps are included in callback-gap p95/max and the >34 ms
count. These samples mark entry to MyGo's painter draw callback. They are not
presented-frame timestamps, image-based motion, or Loom's React/browser frame
pipeline. `MYGO_GPU=0` is the requested renderer setting. `Painter.Accelerated()`
is recorded separately; it does not identify a GPU or prove hardware
acceleration. The warm native result is a prototype observation, not a matched
Loom performance benchmark.

The manifest rectangles describe card bounds. MyGo draws thumbnails inside an
inset image rectangle (5 world units at the top/left, 10 units less width, and
27 units less height) and uses `ui.Cover`. Loom's thumbnail sizing/crop is not
matched by this prototype, so the content pixels and crops are not a visual
parity assertion.

Known comparison gaps remain: MyGo draws straight relationships while Loom
uses React Flow edges; card styling, typography, hover metadata, labels, and
toolbar controls are not equivalent. This path compares only a bounded canvas
surface and input displacement. It does not establish visual parity, real-board
performance, migration readiness, or production persistence behavior.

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
python3 -B -m unittest discover -s experiments/mygo-board -p 'test_*.py'
nix develop --command bash -lc 'cd experiments/mygo-board && go build -o /tmp/opencode/mygo-board .'
nix shell nixpkgs#gtk3 --command bash -lc 'gtk3=$(dirname "$(dirname "$(readlink -f "$(command -v gtk-launch)")")"); LD_LIBRARY_PATH="$gtk3/lib:${LD_LIBRARY_PATH:-}" nix develop .#e2e --command bash -lc "MYGO_GPU=0 xvfb-run -a /tmp/opencode/mygo-board"'
```

The final command opens the native Linux desktop app with a local fixture; it
does not compile to WASM. Linux MyGo needs GTK3, which the repository's default
Nix shell does not provide. The captured click/mode-toggle/Fit/reset/drag smoke
sequence builds the current source in a fresh directory, prints the binary hash
and Go build information, and asserts state from opt-in input traces. Screenshot
capture is disabled unless `MYGO_CAPTURE_SCREENSHOT=1` is set. Run it with:

```sh
nix shell nixpkgs#gtk3 --command bash -lc 'gtk3=$(dirname "$(dirname "$(readlink -f "$(command -v gtk-launch)")")"); export LD_LIBRARY_PATH="$gtk3/lib:${LD_LIBRARY_PATH:-}"; nix develop .#e2e --command bash -lc "bash experiments/mygo-board/smoke.sh"'
```

`MYGO_GPU=0` requests MyGo's software path. The smoke run logs the value of
`Painter.Accelerated`; this does not identify a particular renderer or prove
GPU acceleration, Windows behavior, native accessibility, or IME.

The tracked `evidence/initial.png` and `evidence/after-input.png` are historical
captures from an earlier prototype. They show the old `F` Fit shortcut and are
not evidence of the current Shift+1 behavior. The smoke run prints the location
of its app log, full stdout, provenance, and metrics. If explicitly enabled, it
prints the screenshot path.
It removes its freshly built binary and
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
- A matched Loom presented-frame comparison is intentionally omitted. This
  harness measures MyGo draw-callback entry, not presented frames. Fixture and
  runner parity with Loom has not been established.
