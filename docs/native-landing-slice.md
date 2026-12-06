# Native landing slice: parity and remaining gates

This slice adds an opt-in MyGo v0.10.0 development entry in the separate
`native-ui` Go module. It does not replace the Wails/React desktop or server
entry points. The native entry uses `internal/repoapp` for repository selection
and uses the existing SQLite-backed `LibraryService` and `ImageService` for its
workspace data. MyGo requires Go 1.27.3. That requirement stays in
`native-ui/go.mod`; the Wails/server root module remains at Go 1.26.10. CI's Go
job runs `go test ./...` in the root module and then in `native-ui`. The
`windows-native-ui` job runs the native module tests on Windows, using
`native-ui/go.mod`; the Windows clipboard job uses the unchanged root `go.mod`.
These are configured checks, not a claim that the latest hosted run passed.

The native migration keeps the existing Go, frontend build/test/harness, and
platform checks. The browser E2E job remains available for ordinary pushes and
pull requests. It is skipped only for PR #52 in `martesi/loom` and for the
`feat/native-landing-production` push ref in that repository. The latter avoids
a duplicate browser run on the migration branch; no other branch, repository,
or pull request is exempt. Branch-protection required-check and merge-queue
settings could not be verified with available access. The workflow does not
declare a `merge_group` trigger.

## Scoped parity checklist

| Landing behavior | Status | Evidence or limit |
| --- | --- | --- |
| Empty-recent welcome state and open/create actions | Implemented in the native view | `ui.NewTester` finds both labeled buttons, exercises pointer callbacks, and captures rendered output. |
| Recent repositories, path, image count, and opened time | Implemented in the native view | A disposable `.loom` repository is bootstrapped in a temporary directory; `repoapp.Application` supplies the row. Missing paths are omitted; inspection failures produce a warning while healthy recent rows remain visible. |
| Recent row selection | Opens through the framework-neutral `repoapp.Application` | `ui.NewTester` selects a disposable repo, then loads actual asset and canvas rows through the existing services. SQLite state and recent-list persistence use temporary fixtures. |
| Text rendering, DIP bounds, hover, and light/dark colors | Covered by headless tests | Tester screenshots use MyGo's rendered RGBA image; pixel assertions inspect text bounds, viewport checks contain controls at 360×640, hover changes after `Move` and `Advance`, and tests inspect both themes. |
| Keyboard focus and activation | Covered by headless tests | A test tabs to Open Folder, checks focus, and activates it with Enter. Screen-reader output and native assistive-technology behavior remain unverified. |
| Long repository names and paths | Constrained in the native layout | Single-line repository names ellipsize, paths truncate in the middle, and a long synthetic path is captured at 360×640. |
| Loom brand mark | Gap | The MyGo view does not yet render the existing Loom mark. No replacement icon was drawn. |
| Native desktop startup and Wails handoff | Dev-only native entry; no Wails handoff | `task dev:native` starts a MyGo window. The landing and workspace run in the same MyGo process. Wails and server entry paths and their RPC behavior are unchanged. This does not open or control a Wails window. |
| Open Folder / Create Repo OS dialogs | MyGo host adapter with injected picker | The MyGo entry supplies a directory-picker implementation to `repoapp.Application`. Picker cancellation and errors are covered at the framework-neutral boundary; per-platform OS dialog behavior still needs smoke testing. |
| Workspace assets and canvas data | Non-editable native preview | The native Assets view shows repository filenames, dimensions, tags, prompt text and placement state. In the Assets detail pane, a selected asset can display its existing cached preview on Linux; preview generation is not part of this view, and other platforms report cached previews as unavailable. The Canvas view shows persisted positions and a relationship count; its nodes are metadata cards, not image thumbnails, and it does not draw relationship links. Asset placement is unavailable. Camera controls save the shared `{x, y, zoom}` repository setting through the existing service. Save failures and queue rejection remain visible as “Camera not saved” while the current view stays in place. Opening is not database-read-only: the existing services can register discovered images, fill missing dimensions, and purge expired trash. |
| Cancel, failure, reopen, and recent persistence from native actions | Partial | UI tests exercise repository selection, open failure, and non-editable workspace state on disposable repositories. Repository opening can bootstrap metadata and update recents. Native OS dialog behavior and running the native app alongside Wails are not covered. |
| Focus existing window / already-open repository | Existing Wails behavior only | The native view does not own the Wails window registry. `OpenedElsewhere` handling remains in the existing React route. |
| Server-mode folder browser and `?openRepo` startup | Existing Wails/React behavior only | Server-mode navigation and direct-open routing remain distinct and unchanged. |
| Keyboard/accessibility and platform behavior | Partial / gate | Headless tests cover keyboard focus and Enter activation. Native focus rings, screen-reader behavior, IME, DPI scaling, GPU presentation, OS dialog behavior, and window-close behavior need per-platform smoke tests. |
| Native workspace parity | Not claimed | This is a functional metadata workspace slice, not a replacement for the React canvas. It can show one selected asset's cached preview in Assets on Linux, but it does not provide an image-thumbnail Canvas/gallery or implement the full edit, arrange, relationship, inspector, or pointer-camera workflows. |

## Coverage boundaries

| Test type | What it establishes | What it does not establish |
| --- | --- | --- |
| MyGo `ui.Tester` plus disposable repositories | Automated pointer/keyboard interaction and rendered output; selected repository rows can call `repoapp` and the existing SQLite-backed services. | A real OS window, native dialogs, GPU presentation, IME, DPI, accessibility APIs, or platform behavior. |
| Standalone unit tests with injected callbacks, fake dispatchers, and controlled service outcomes | State transitions, failure handling, ordering, and callback contracts at those boundaries. | Integration with the real MyGo event loop, desktop window manager, or operating-system services. |
| Browser/Wails Playwright suites | Existing browser application flows when run explicitly or on ordinary CI events. | Native MyGo window behavior or native/browser visual parity. |

MyGo Tester results are service-backed where stated, not a browser comparison
and not a native-window smoke test. The next independent gap to assess is
command-palette search coverage against its complete action catalog and
matching behavior; this migration does not implement that work.

## Evidence

Run the focused native UI and service-backed fixture tests from the repository root:

```sh
nix develop --offline --command bash -lc 'cd native-ui && GOPROXY=off GOSUMDB=off go test ./... -count=1'
```

The test writes local captures to `.cache/native-landing/`. They show the
synthetic empty and dark states, keyboard focus, the button hover state, a
recent-repository row, a real SQLite-backed asset and canvas, and a long path in
a narrow viewport. They contain only synthetic fixture names and temporary
paths; no private repository data is used. The captures are local test artifacts
and are not tracked in Git.

The opt-in development entry can be started with `task dev:native` from the
repository's Nix development shell. It is not used by production build or
package tasks. Browser bindings, browser builds, E2E scripts, and their manual
commands remain available for optional use; this CI exception does not remove
or rewrite them.

## Process and capability limits

The MyGo dev entry and the Wails executable are separate programs. They share
the user's existing recent-repository config, but config read/modify/write is
not coordinated across processes. The native `LoadWorkspace` path also uses
existing service calls whose locks do not coordinate with another process.
Concurrent native and Wails activity on the same repository is not guaranteed
safe. No cross-process config, database, or window-ownership guarantee is
claimed. The MyGo entry never starts Wails and does not route through Wails'
window registry.

The native workspace is non-editable, but opening a repository is not free of
side effects. `repoapp.Open` can bootstrap `.loom` metadata and update the
recent-repository config. `LoadWorkspace` calls `ImageService.LoadCanvas`,
which can register discovered image files and source metadata, fill missing
image dimensions, and permanently delete trashed image files and rows past the
30-day retention period. It also clears rendition metadata cache state. These
are existing service behaviors, not native editing controls. Asset placement
is disabled. Camera controls save the current `{x, y, zoom}` through the existing
`ImageService.SetViewport` API and restore it through `GetViewport` on reopen.
The native command owner orders accepted camera saves with navigation and close
inside this process. This does not establish cross-process latest-write
authority. A failed or rejected save is reported as not saved; the visible view
is retained. On Linux, the Assets detail pane can show the selected asset's
existing cached preview; the view does not generate previews. The Canvas
remains a metadata-card surface without image thumbnails or relationship
links. The workspace does not support pointer gestures or implement the full
Loom canvas editing workflow.
Screen-reader behavior, OS dialogs, GPU presentation, DPI,
and platform-specific window behavior need native smoke tests. The dialog call
is made through MyGo's dialog API and its result is dispatched back through the
window adapter, but modal behavior, focus, cancellation during shutdown, and
platform-specific thread/lifecycle interactions have not been verified in a
real native window. Closing a window invalidates pending UI callbacks and
requests cancellation. A repository open already in progress may still
bootstrap the repository and update recents because that operation is not
context-aware; no rollback is claimed. This is an opt-in development surface,
not a production entry point or a visual/native parity claim.

The ordered repository command owner serializes the opt-in native `Desktop`
camera saves, navigation, and close barrier. Adjacent queued camera saves may be
coalesced only for the same repository session. Desktop keeps the latest
navigation payload in session-owned state until the UI applies it; bounded
notifications only wake a coalescing UI handoff and are not the result store.
Stale generations are discarded. Asset placement remains unavailable in the
native preview. The full parity matrix and production native workspace remain
incomplete.

The command owner retains up to 256 unreferenced terminal outcomes. Dependency-
referenced outcomes stay available until their dependents finish; older
unreferenced outcomes can then be pruned. UI outcome notifications are
best-effort and bounded to 256 queued notices. Desktop coalesces these notices
into at most one queued MyGo UI callback. The dispatcher must enqueue a callback
and return without waiting for it to run. A blocked dispatcher can delay
notification delivery; when the notice queue is full, the oldest queued notice
is dropped. The navigation payload remains in Desktop state until a current
generation applies it; no unique mutation command is connected to this preview.
The command owner drains accepted navigation and the close barrier to terminal
outcomes, not UI callbacks. The native dev launcher waits after the MyGo event
loop exits and does not force an exit deadline. A failed or unknown barrier is
reported only after accepted work reaches a terminal outcome. Failures from
active operations are returned even if UI notification was not delivered. The
same drain runs during panic unwinding; drain failures are logged before the
original panic continues. This
does not protect against external termination (such as SIGKILL) or power loss,
and does not claim cross-process recovery safety.
