# Native landing slice: parity and remaining gates

This slice adds a MyGo v0.10.0 landing view in the separate `native-ui` Go
module. It does not replace the current Wails/React desktop or server entry
points. The view consumes recent-repository records from `RepoService` and
reports button and row actions to its host. MyGo requires Go 1.27.3. That
requirement stays in `native-ui/go.mod`; the Wails/server root module remains at
Go 1.26.10. The Linux CI Go job tests both modules, while Windows CI continues
to read the unchanged root `go.mod`.

## Scoped parity checklist

| Landing behavior | Status | Evidence or limit |
| --- | --- | --- |
| Empty-recent welcome state and open/create actions | Implemented in the native view | `ui.NewTester` finds both labeled buttons, exercises pointer callbacks, and captures rendered output. |
| Recent repositories, path, image count, and opened time | Implemented in the native view | A disposable `.loom` repository is bootstrapped in a temporary directory; `RepoService.ListRecentRepos` supplies the row. |
| Recent row selection | Implemented as a host callback | `ui.NewTester` clicks the repository row and checks its path. The current Wails window-opening flow is not invoked by this callback test. |
| Text rendering, DIP bounds, hover, and light/dark colors | Verified headlessly | Tester screenshots use MyGo's rendered RGBA image; pixel assertions inspect text bounds, viewport checks contain controls at 360×640, hover changes after `Move` and `Advance`, and both themes render. |
| Keyboard focus and activation | Verified headlessly | The test tabs to Open Folder, checks focus, and activates it with Enter. Screen-reader output and native assistive-technology behavior remain unverified. |
| Long repository names and paths | Constrained in the native layout | Single-line repository names ellipsize, paths truncate in the middle, and a long synthetic path is captured at 360×640. |
| Loom brand mark | Gap | The MyGo view does not yet render the existing Loom mark. No replacement icon was drawn. |
| Native desktop startup and Wails handoff | Gate | The existing desktop and server entry paths remain unchanged. Coexistence and orderly handoff between MyGo and Wails application lifecycles have not been established. |
| Open Folder / Create Repo OS dialogs | Gate | The existing Wails `RepoService` dialogs require the active Wails application. The native view exposes callbacks but does not substitute a browser picker or an unverified dialog bridge. |
| Cancel, failure, reopen, and durable recent persistence from native actions | Gate | These paths need the startup/dialog host integration. They are not covered by the callback-level view test. |
| Focus existing window / already-open repository | Existing Wails behavior only | The native view does not own the Wails window registry. `OpenedElsewhere` handling remains in the existing React route. |
| Server-mode folder browser and `?openRepo` startup | Existing Wails/React behavior only | Server-mode navigation and direct-open routing remain distinct and unchanged. |
| Keyboard/accessibility and platform behavior | Partial / gate | Headless keyboard focus and Enter activation pass. Native focus rings, screen-reader behavior, IME, DPI scaling, GPU presentation, and OS dialog behavior need per-platform smoke tests. |
| Visual 1:1 parity | Not claimed | The tested view covers the landing content and recent-row structure only. The native window, app mark, exact typography and spacing, dialogs, and full route transition remain open. |

## Evidence

Run the focused view and service-backed fixture test from the repository root:

```sh
nix develop --offline --command bash -lc 'go test ./internal/nativeui -v'
```

The test writes local captures to `.cache/native-landing/`. They show the
synthetic empty and dark states, keyboard focus, the button hover state, a
recent-repository row, and a long path in a narrow viewport. They contain only
synthetic fixture names and temporary paths; no private repository data is
used. The captures are local test artifacts and are not tracked in Git.

## Startup handoff gate

The next scoped implementation must choose and test a host boundary before
changing default startup. In particular, it must prove how the native landing
hands an opened path to the existing Wails repository window without creating
conflicting application lifecycles, while preserving the current headless server
path. Until then, the native surface is a production-oriented component and
service-backed view test, not a production desktop entry point.
