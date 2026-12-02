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
for that repository. **Copy** is the default. **Move** uses a no-overwrite
rename on the same volume; it fails without removing the source when a safe
move is not available. Undo puts the file back at its original path without
overwriting anything there. **Link** tries a symbolic link first, then a hard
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

The project uses Go + Wails v3 for the desktop/backend layer and React + TypeScript + Vite for the frontend. Nix provides the development toolchain.

```sh
nix develop
task dev
```

Server mode is useful for browser-driven development and E2E work:

```sh
task dev:server
```

Build the desktop app with:

```sh
task build
```

### NixOS on WSLg: desktop startup abort

WebKitGTK 2.54.1 could abort in `bubblewrapSpawn` when `PULSE_SERVER`
contained a `unix:` socket address. Use the WebKitGTK version from the flake
(2.54.2 or later). The development shells leave `PULSE_SERVER` unchanged
and keep the sandbox enabled.

If Loom still exits with `SIGABRT` before a window opens, enter a new Nix
shell, check the WebKitGTK version, and rebuild. Compare the two WSLg display
backends, closing any window that opens before the next command:

```sh
pkg-config --modversion webkitgtk-6.0
task build
GDK_BACKEND=wayland ./bin/loom
GDK_BACKEND=x11 ./bin/loom
```

This tests window startup without Vite. If X11 opens the window and Wayland
aborts, use WSLg's XWayland for desktop development:

```sh
GDK_BACKEND=x11 task dev
```

This sets the backend for this command only. The `Overriding existing
handler for signal 10` message also appears on successful launches; it does
not identify the cause of the abort.

If both backends abort, capture a native backtrace in the Nix shell. Use the
backend that failed in place of `x11` if needed:

```sh
GDK_BACKEND=x11 nix shell --inputs-from . nixpkgs#gdb -c \
  gdb --batch \
  -ex 'handle SIGUSR1 SIGURG SIGPIPE nostop noprint pass' \
  -ex run -ex 'bt 25' --args ./bin/loom
```

Report the backtrace and the result for each backend. Use `task dev:server`
for browser development in the meantime.

## Checks

```sh
nix develop --command go test ./...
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
frontend/        React UI and Playwright tests
internal/        Go store, services, media, and domain logic
build/           Wails/task build and E2E helpers
r/               current product/design decisions
docs/            older design context and migration notes
```

`r/ui.md` describes the current Assets / Canvas / Inspector interaction model. Older documents under `docs/` may describe superseded board-era decisions.
