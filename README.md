# Loom

Loom is a local-first desktop workspace for image collections and derivation graphs. It keeps original media on disk, stores Loom metadata in `.loom/`, and renders cached thumbnails on one infinite Canvas so large repositories stay responsive.

**Status:** active development. The current product model is one repository with three surfaces: Assets, Canvas, and Inspector.

## Core workflow

- **Assets** is the searchable catalog and filesystem view. Assets may stay unplaced.
- **Canvas** is one infinite relationship workspace per repository. Drag assets onto it to place them.
- **Relationships** record source → derived provenance. Ctrl/Cmd-drag an image onto another image to create one. Cycles are rejected.
- Legacy Set data is retained, but Sets are not shown or created on the Canvas.
- **Inspector** edits metadata and exposes Sources / Derived navigation for the active selection.

Trash, restore, rename, move, import, clipboard operations, placement, relationships, viewport state, and core metadata are persisted per repository. Trash is retained for 30 days, then permanently purged automatically.

### Importing files

**Settings → Repository → Import files as** controls the desktop file picker
for that repository. **Copy** is the default. A saved **Move** setting is rejected by the MyGo picker;
choose Copy or Link instead. **Link** tries a symbolic link first, then a hard
link when symbolic links are unavailable. A link does not copy the bytes:
changes to the linked file can affect the asset.

Native file paste copies unless Windows reports an explicit Cut. Browser
imports and browser file drops copy the bytes they receive. Undo/Redo and
Trash actions do not follow an imported symbolic link to remove its target.

### Undo and concurrent writers

Graph and geometry replay selects history, changes the database, and moves the
cursor in one SQLite writer transaction. Database-only legacy link, archive,
tag, prompt, position, and size replay uses the same boundary. A failed replay
leaves those database changes and the cursor unchanged. Undo history remains
limited to the current process session and the repository's history floor.

Legacy file moves, trash/restore, representation swaps, and group replay still
use separate store operations. Their replay is not atomic with history selection
or cursor movement across processes. A cursor check rejects many stale replays,
but cannot reverse side effects already applied, and identical replacement
entries can be indistinguishable. Filesystem changes are not SQLite
transactions; errors or concurrent writers can leave a file change without a
matching cursor update. Some legacy forward mutations also write data and
history separately. Avoid concurrent app processes editing one repository.

## Development

MyGo desktop: Go module in `native-ui/`. Launch from the repository root:

```sh
nix develop
task dev          # alias: task dev:native
task build        # bin/loom or bin/loom.exe
task run
```

Browser: React + Vite and the server-tagged Go entry point. Wails v3 supplies
the HTTP bridge and generated bindings, not the desktop runtime. Packaging
still uses its CLI for icons, OS resources, and installers.

```sh
task dev:server
task build:server
```

## Linux release binary

Push a `v*` tag containing the MyGo workflow to build a Linux x86-64 artifact.
For immutable releases, extract the Actions artifact and attach both files
to the draft before publication. For mutable releases, publishing the release
triggers automatic upload of `loom-linux-amd64` and `loom-linux-amd64.sha256`.
The workflow never creates tags or releases or overwrites existing assets.

Download both files to the same folder. Install GTK 4, the Vulkan loader
and FFmpeg, then run:

```sh
sha256sum --check loom-linux-amd64.sha256
chmod +x loom-linux-amd64
./loom-linux-amd64
```

## Checks

```sh
nix develop --command go test ./...
nix develop --command go test -tags server .
nix develop --command go -C native-ui test ./...
nix develop --command bash -lc 'cd frontend && bun run build'
nix develop --command bash -lc 'cd frontend && bun run test'
nix develop --command bash -lc 'cd frontend && bun run test:harness'
nix develop .#e2e --command bash -lc 'cd frontend && bun run test:e2e'
bun run test:agent -- snapshot
bun run benchmark:1k
```

`bun run test` runs the frontend unit tests (`bun test src`) only. To run the
E2E harness tests (lock, process trees, build cache, fixture isolation) on
demand locally, run `cd frontend && bun run test:harness`.
Playwright specs are black-box checks of the app in a browser; benchmarks are
separate measurement runs under `frontend/e2e/benchmarks/`. Focused Playwright
specs live under `frontend/e2e/`. `benchmark:1k` records 1,000-photo Canvas
latency and browser resource metrics to `.cache/e2e/benchmark-1k.json`. Arca
owns the agent-driven Chromium/dev-server lifecycle from `.config/arca.toml`;
test runtime artifacts stay under `.cache/`.

## Repository layout

```text
native-ui/       MyGo desktop
frontend/        React browser UI and Playwright tests
internal/        Go store, services, media, and domain logic
build/           Wails/task build and E2E helpers
r/               current product/design decisions
docs/            older design context and migration notes
```

`r/ui.md` describes the current Assets / Canvas / Inspector interaction model. Older documents under `docs/` may describe superseded board-era decisions.
