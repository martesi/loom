# Native landing slice: parity and remaining gates

Native dev uses MyGo 1.0 beta.12 and Go 1.27.3. Linux needs GTK4 and the Vulkan loader.
Start the native app from a Linux desktop session:

```sh
nix develop .#native-smoke -c env -u GDK_BACKEND task dev:native
```

The checklist below records the original landing slice, not current feature coverage.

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
| Text rendering, DIP bounds, hover, and light/dark colors | Covered by headless tests | Captures cover 1200×800 and 360×640 in light and dark themes. The Recent header starts at y=0 with Wails' 28px inset; its list keeps a 20px inset, 66px inline row, 14px metadata gaps, and fixed 130px opened-at column. Empty Landing has no inserted workspace preview banner; its card stays vertically centered, keeps 40px vertical padding and the 20px mark-to-heading gap, and reduces horizontal padding from 40px to 20px when its width adapts below 420px. The narrow row keeps positive text widths, visible inline metadata, and no horizontal overflow. Hover changes after `Move` and `Advance`. |
| Keyboard focus and activation | Covered by headless tests | A test tabs to Open Folder, checks focus, and activates it with Enter. Screen-reader output and native assistive-technology behavior remain unverified. |
| Long repository names and paths | Wails inline row retained at 360×640 | Name and path share the flexible `min-width: 0` column and ellipsize at the end, as in `landing.tsx`. Image count and opened-at metadata stay inline to the right. A long synthetic name and path are captured at 360×640; tests check that both text boxes remain positive-width and within the row. |
| Loom brand mark | Implemented in the native view | The native UI embeds an exact mirror of the Wails SVG and checks it byte-for-byte against `frontend/public/loom-mark.svg`. MyGo Tester pixel checks cover the 56px welcome mark, 26px Recent header mark, and 38px recent-row marks at 1200×800 and 360×640 in light and dark themes. The mark stays out of the accessibility tree; the real SQLite-backed recent-row fixture retains its button hit target and selection behavior. |
| Native desktop startup and Wails handoff | Dev-only native entry; no Wails handoff | `task dev:native` starts a MyGo window. The landing and workspace run in the same MyGo process. Wails and server entry paths and their RPC behavior are unchanged. This does not open or control a Wails window. |
| Open Folder / Create Repo OS dialogs | MyGo host adapter with injected picker | The MyGo entry supplies a directory-picker implementation to `repoapp.Application`. Picker cancellation and errors are covered at the framework-neutral boundary; per-platform OS dialog behavior still needs smoke testing. |
| Workspace assets and canvas data | Partial native workspace with Edit/View transition parity | The native Assets view shows repository filenames, dimensions, tags, prompt text and placement state. In the Assets detail pane, a selected asset can display its existing cached preview on Linux; preview generation is not part of this view, and other platforms report cached previews as unavailable. Canvas View projects linked assets, including linked assets without saved placement. Edit shows linked assets and stages loose assets; relationship links and the relationship inspector are available. Nodes are metadata cards, not image thumbnails. Edit/View transitions apply the Wails layout rules, persist displayed geometry and `canvas_mode` through the existing SQLite-backed services, and center the target layout while holding zoom. Fit uses the current mode's displayed nodes. Camera changes, mode centering, and Fit share the existing `{x, y, zoom}` `canvas_viewport` setting. Asset placement and pointer drag/resize editing remain unavailable. Camera save failures and queue rejection remain visible while the current view stays in place. Opening is not database-read-only: the existing services can register discovered images, fill missing dimensions, and purge expired trash. |
| Cancel, failure, reopen, and recent persistence from native actions | Partial | UI tests exercise repository selection, open failure, saved mode, and failure/reopen paths on disposable repositories. Repository opening can bootstrap metadata and update recents. Native OS dialog behavior and running the native app alongside Wails are not covered. |
| Focus existing window / already-open repository | Existing Wails behavior only | The native view does not own the Wails window registry. `OpenedElsewhere` handling remains in the existing React route. |
| Server-mode folder browser and `?openRepo` startup | Existing Wails/React behavior only | Server-mode navigation and direct-open routing remain distinct and unchanged. |
| Keyboard/accessibility and platform behavior | Partial / gate | Headless tests cover keyboard focus and Enter activation. Native focus rings, screen-reader behavior, IME, DPI scaling, GPU presentation, OS dialog behavior, and window-close behavior need per-platform smoke tests. |
| Native workspace parity | Partial; mode transitions and camera layout behavior covered | A SQLite-backed `ui.Tester` journey verifies saved-mode restoration, Edit/View geometry writes, linked-only vs all-node visibility, loose-node staging, held-zoom centering, Fit-intent ordering, selection clearing, Recent reopen, and use of the single persisted camera. Lifecycle tests cover stale revisions, partial settings failures, reload failures, retry, navigation fencing, and shutdown drain. This is not a replacement for the React canvas: Canvas cards have no image thumbnails, and native pointer drag/resize, asset placement, and the full editing workflow remain unimplemented. Native-window, accessibility, and platform behavior remain separate smoke-test gates. |
| Command palette, repository asset search, and Settings | Implemented for the native preview | The native catalog ports the React action IDs, display metadata, and `score → enabled → label → ID` ordering. Dispatch rechecks current selection, Canvas mode, and action eligibility; unsupported actions stay visible with a reason. Successful actions feed six session-local recents. `@` search covers all non-trashed SQLite assets, including archived and missing files. It uses complete metadata and repository-relative paths, ranks before the 50-result cap, and rejects stale repository responses. Settings loads and saves repository-backed values, preserves its selected tab, lists shortcut metadata, restores focus, serializes writes across modal sessions, and disables unwired controls. Rescans run through the repository command owner and install their workspace before later owner commands run. MyGo journeys cover catalog and mode policy, recents, search matching/retry/stale fencing/capping, SQLite Settings persistence and focus, and rescan failure, ordering, and reload. |

## Coverage boundaries

| Test type | What it establishes | What it does not establish |
| --- | --- | --- |
| MyGo `ui.Tester` plus disposable repositories | Automated pointer/keyboard interaction and rendered output; the Edit/View journey calls the existing SQLite-backed services to persist mode, geometry, and the shared camera, then reopens the repository through Recent. Palette and Settings journeys use SQLite-backed fixtures for catalog policy, asynchronous `@` search, runtime settings, recents, and rescan/reload. | A real OS window, native dialogs, GPU presentation, IME, DPI, accessibility APIs, or platform behavior. |
| Standalone tests with injected callbacks, fake dispatchers, and controlled service outcomes | Stale-revision recovery, partial-commit handling, retry, camera-intent ordering, navigation fencing, and shutdown draining. | Integration with the real MyGo event loop, desktop window manager, or operating-system services. |
| Browser/Wails Playwright suites | Existing browser application flows when run explicitly or on ordinary CI events. | Native MyGo window behavior or native/browser visual parity. |

MyGo Tester results are service-backed where stated, not a browser comparison
and not a native-window smoke test. The native command palette now covers the
React action catalog and native `@` repository search. The remaining native
workspace gaps are listed in the parity checklist above.

## Evidence

Run the focused native canvas regressions and full native module checks from the
repository root:

```sh
nix develop --command bash -lc 'cd native-ui && go test -v -race -count=1 -run "TestNative(Mode|EditView|Arrange|CanvasArrange|ResetZoom|ZoomButtons)" .'
nix develop --command bash -lc 'cd native-ui && go test -race -count=1 ./...'
nix develop --command bash -lc 'cd native-ui && go vet ./...'
```

The tests write local captures to `.cache/native-landing/`. They show the
synthetic empty and dark states, keyboard focus, the button hover state, a
recent-repository row with inline count and opened-at metadata, a real
SQLite-backed asset and canvas, the native View/Edit mode transition, and long
repository text truncating in a narrow viewport. The
landing-mark tests also capture empty and recent views at both supported test
widths in light and dark themes, with pixel assertions for the rendered SVG
placements. The recent-mark fixture uses a disposable SQLite-backed repository.
The captures contain only synthetic fixture names and temporary paths; no
private repository data is used. They are local test artifacts and are not
tracked in Git.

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

The native workspace does not implement pointer-based node editing or asset
placement, but opening a repository is not free of side effects. `repoapp.Open`
can bootstrap `.loom` metadata and update the recent-repository config.
`LoadWorkspace` calls `ImageService.LoadCanvas`,
which can register discovered image files and source metadata, fill missing
image dimensions, and permanently delete trashed image files and rows past the
30-day retention period. It also clears rendition metadata cache state. These
are existing service behaviors, not native editing controls. Asset placement
and pointer drag/resize are unavailable. Edit/View transitions persist the
mode and displayed geometry through the existing services. View lays out linked
components; Edit stages loose assets at the origin and moves linked components
clear of the stage. Mode changes center the target layout without changing
zoom. Fit uses the active mode's displayed nodes. These transitions and all
camera controls use the same `{x, y, zoom}` `canvas_viewport` setting. Recent
reopen restores the saved mode and viewport without unsolicited layout writes.
The native command owner orders mode transitions, camera saves, navigation,
Arrange, repository rescans, and the close barrier inside this process. A rescan
holds the queue until the UI installs its refreshed workspace or abandons the
result. Settings writes use a separate FIFO worker and drain with other
window-owned work during shutdown. This does not establish
cross-process latest-write authority. A failed or rejected camera save is
reported as not saved; the visible view is retained. On Linux, the Assets
detail pane can show the selected asset's existing cached preview; the view does
not generate previews. Canvas cards still have no image thumbnails; relationship
links and the relationship inspector are available. The workspace does not
implement the full Loom canvas editing workflow.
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
mode transitions, camera saves, navigation, Arrange, repository rescans, and
close barrier. A rescan waits for UI installation before the owner starts the
next command.
Adjacent queued camera saves may be coalesced only for the same repository
session. Desktop keeps the latest
navigation payload in session-owned state until the UI applies it; bounded
notifications only wake a coalescing UI handoff and are not the result store.
Stale generations are discarded. Mode transitions commit one fresh geometry
history operation when displayed geometry changes; retries that find geometry
already committed do not add a duplicate history entry. Asset placement and
pointer drag/resize remain unavailable in the native preview. The full parity
matrix and production native workspace remain incomplete.

The command owner retains up to 256 unreferenced terminal outcomes. Dependency-
referenced outcomes stay available until their dependents finish; older
unreferenced outcomes can then be pruned. UI outcome notifications are
best-effort and bounded to 256 queued notices. Desktop coalesces these notices
into at most one queued MyGo UI callback. The dispatcher must enqueue a callback
and return without waiting for it to run. A blocked dispatcher can delay
notification delivery; when the notice queue is full, the oldest queued notice
is dropped. The navigation payload remains in Desktop state until a current
generation applies it; no unique mutation command is connected to this preview.
The command owner drains accepted mode, Arrange, navigation, camera, and close
work to terminal outcomes, not UI callbacks. The native dev launcher waits
after the MyGo event loop exits and does not force an exit deadline. A failed or unknown barrier is
reported only after accepted work reaches a terminal outcome. Failures from
active operations are returned even if UI notification was not delivered. The
same drain runs during panic unwinding; drain failures are logged before the
original panic continues. This
does not protect against external termination (such as SIGKILL) or power loss,
and does not claim cross-process recovery safety.
