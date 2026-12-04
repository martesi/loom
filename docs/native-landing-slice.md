# Native landing slice: parity and remaining gates

This slice adds a MyGo v0.10.0 landing view in the separate `native-ui` Go
module. It does not replace the current Wails/React desktop or server entry
points. The view consumes recent-repository records from `RepoService` and
reports button and row actions to its host. MyGo requires Go 1.27.3. That
requirement stays in `native-ui/go.mod`; the Wails/server root module remains at
Go 1.26.10. The Linux CI Go job tests both modules. The Windows clipboard job
continues to use the unchanged root `go.mod`, and a separate Windows job uses
`native-ui/go.mod` for native UI tests.

## Shared global config writes

The global `config.json` uses an OS-backed lock file. Every write reloads the
latest JSON while holding that lock, applies a narrow update, then replaces the
file from a synced temporary file in the same directory. New config files are
owner-only on Unix; updates retain only owner read/write bits from an existing
file. Windows uses the directory's inherited ACL and does not explicitly
inspect or modify that ACL. The recent-repository writer uses this transaction,
so cooperating Loom processes do not overwrite each other's recent entries or
language setting. Unknown JSON fields at both the config and recent-entry
levels are retained. Corrupt JSON and symbolic-link config paths are errors; an
update does not replace them.

Readers do not take the writer lock. They read a complete old or new config
through atomic replacement and do not wait for a writer. Writers wait on the
OS lock without a timeout. On Unix, Loom syncs the containing directory after
rename; if that sync fails, the update returns an error even though the new
file may already be visible, and crash durability is uncertain. On Windows,
Loom requests `MOVEFILE_WRITE_THROUGH` with `MoveFileEx`; exact crash and
replacement behavior remains dependent on Windows and filesystem semantics.

The lock is released by the operating system when a process exits. It
coordinates versions that use this lock on filesystems with working OS file
locks. Older Loom versions do not participate. Network, sync, and unusual
filesystem locking or rename semantics are not guaranteed. The update callback
runs under the config lock and must not perform I/O or acquire other locks; do
repository work before entering the config transaction. This is storage
coordination only. It does not coordinate window ownership or enable a native
workspace handoff.

## Scoped parity checklist

| Landing behavior | Status | Evidence or limit |
| --- | --- | --- |
| Empty-recent welcome state and open/create actions | Implemented in the native view | `ui.NewTester` finds both labeled buttons, exercises pointer callbacks, and captures rendered output. |
| Recent repositories, path, image count, and opened time | Implemented in the native view | A disposable `.loom` repository is bootstrapped in a temporary directory; `RepoService.ListRecentRepos` supplies the row. |
| Recent row selection | Calls the real `RepoService.OpenRecent` from the host callback | `ui.NewTester` clicks a disposable service-backed repo, checks the returned repo and durable recent-list persistence, and separately checks an invalid-path error without a persistence change. Native-window handoff is still separate. |
| Text rendering, DIP bounds, hover, and light/dark colors | Verified headlessly | Tester screenshots use MyGo's rendered RGBA image; pixel assertions inspect text bounds, viewport checks contain controls at 360×640, hover changes after `Move` and `Advance`, and both themes render. |
| Keyboard focus and activation | Verified headlessly | The test tabs to Open Folder, checks focus, and activates it with Enter. Screen-reader output and native assistive-technology behavior remain unverified. |
| Long repository names and paths | Constrained in the native layout | Single-line repository names ellipsize, paths truncate in the middle, and a long synthetic path is captured at 360×640. |
| Loom brand mark | Gap | The MyGo view does not yet render the existing Loom mark. No replacement icon was drawn. |
| Native desktop startup and Wails handoff | Gate | The existing desktop and server entry paths remain unchanged. MyGo can now call `OpenRecent` without a Wails application; this bootstraps and persists the repo, but it does not create a Wails window. There is no opt-in launcher or packaged second-process protocol yet. |
| Open Folder / Create Repo OS dialogs | Gate | The existing Wails `RepoService` dialogs require the active Wails application. The native view exposes callbacks but does not substitute a browser picker or an unverified dialog bridge. |
| Cancel, failure, reopen, and durable recent persistence from native actions | Partial / gate | Durable persistence and service failure are covered through Tester input. Native dialog cancellation and reopening the Wails window remain untested because the handoff host is not implemented. |
| Focus existing window / already-open repository | Existing Wails behavior only | The native view does not own the Wails window registry. `OpenedElsewhere` handling remains in the existing React route. |
| Server-mode folder browser and `?openRepo` startup | Existing Wails/React behavior only | Server-mode navigation and direct-open routing remain distinct and unchanged. |
| Keyboard/accessibility and platform behavior | Partial / gate | Headless keyboard focus and Enter activation pass. Native focus rings, screen-reader behavior, IME, DPI scaling, GPU presentation, and OS dialog behavior need per-platform smoke tests. |
| Visual 1:1 parity | Not claimed | The tested view covers the landing content and recent-row structure only. The native window, app mark, exact typography and spacing, dialogs, and full route transition remain open. |

## Evidence

Run the focused view and service-backed fixture tests from the repository root:

```sh
nix develop --offline --command bash -lc 'cd native-ui && GOPROXY=off GOSUMDB=off go test ./... -count=1'
```

The test writes local captures to `.cache/native-landing/`. They show the
synthetic empty and dark states, keyboard focus, the button hover state, a
recent-repository row, and a long path in a narrow viewport. They contain only
synthetic fixture names and temporary paths; no private repository data is
used. The captures are local test artifacts and are not tracked in Git.

## Startup handoff gate

The current native action can prepare a repository by using the real
`RepoService.OpenRecent`; when no Wails app is present, the service safely skips
window-registry work. It cannot open the actual Loom workspace window. A safe
opt-in handoff needs a separately built and packaged launcher, a defined way to
locate the installed Loom executable on each platform, and a child-process
protocol that starts Wails with the selected path. The repository currently
builds and packages one `loom` executable, and no launcher artifact or install
location is defined. Starting either toolkit from inside the other's event
loop is not a supported boundary, so this change does not attempt an in-process
handoff or alter default desktop/server startup. The native surface is not yet
a production desktop entry point.
