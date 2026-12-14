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

Native file paste copies unless Windows reports an explicit Cut. Undo/Redo
and Trash actions do not follow an imported symbolic link to remove its target.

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

Local packaging uses a separate shell. These targets do not publish assets.

```sh
nix develop .#packaging -c task package
nix develop .#packaging -c task package GOOS=windows INSTALL_SCOPE=user
```

Windows builds use pinned go-winres resources from `build/windows/`.
NSIS defaults to machine scope. MSIX requires the Windows SDK.
Linux AppImage builds fetch the pinned type-2 runtime and verify its digest.
On NixOS, use `task build` inside the development shell for local use;
the distribution executable targets the standard Linux loader.

## Desktop release binaries

Release CI builds standalone x86-64 executables and checksums for Linux and Windows:

- Linux: `loom-linux-amd64` and `loom-linux-amd64.sha256`
- Windows: `loom-windows-amd64.exe` and `loom-windows-amd64.exe.sha256`

No installers or browser build. A `v*` tag containing the workflow produces both binaries as Actions
artifacts. Attach the four files to a draft before publishing an immutable release. For mutable releases,
publishing triggers automatic upload. CI never creates tags or releases or overwrites existing assets.

On Linux, install GTK 4, the Vulkan loader and FFmpeg, then run:

```sh
sha256sum --check loom-linux-amd64.sha256
chmod +x loom-linux-amd64
./loom-linux-amd64
```

On Windows, run the `.exe` directly. The executable includes the Loom icon; install FFmpeg for media processing.

## Checks

```sh
nix develop -c go test ./...
nix develop -c go -C native-ui test ./...
nix develop .#native-smoke -c task test:native-window-smoke
```

## Repository layout

```text
native-ui/       MyGo desktop and layout parity fixtures
internal/        Go store, services, media, and domain logic
build/           Platform resources and packaging tasks
docs/            Design history, migration notes and legacy fixture
evidence/        Reference captures
```
