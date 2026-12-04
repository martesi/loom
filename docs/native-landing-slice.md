# Native landing slice: parity and remaining gates

This slice adds a MyGo v0.10.0 landing view. It does not replace the current
Wails/React desktop or server entry points. The view consumes recent-repository
records from `RepoService` and reports button and row actions to its host.
The pinned MyGo release requires Go 1.27.3, so the module's Go version now
matches the toolchain in the repository's Nix development shell.

## Scoped parity checklist

| Landing behavior | Status | Evidence or limit |
| --- | --- | --- |
| Empty-recent welcome state and open/create actions | Implemented in the native view | `ui.NewTester` finds both accessible buttons, exercises their callbacks, and captures rendered output. |
| Recent repositories, path, image count, and opened time | Implemented in the native view | A disposable `.loom` repository is bootstrapped in a temporary directory; `RepoService.ListRecentRepos` supplies the row. |
| Recent row selection | Implemented as a host callback | `ui.NewTester` clicks the repository row and checks its path. The current Wails window-opening flow is not invoked by this callback test. |
| Text rendering, DIP bounds, hover, and light/dark colors | Verified headlessly | Tester screenshots use MyGo's rendered RGBA image; the test checks button bounds, a pixel change after `Move` and `Advance`, and renders both themes. |
| Loom brand mark | Gap | The MyGo view does not yet render the existing Loom mark. No replacement icon was drawn. |
| Native desktop startup and Wails handoff | Gate | The existing desktop and server entry paths remain unchanged. Coexistence and orderly handoff between MyGo and Wails application lifecycles have not been established. |
| Open Folder / Create Repo OS dialogs | Gate | The existing Wails `RepoService` dialogs require the active Wails application. The native view exposes callbacks but does not substitute a browser picker or an unverified dialog bridge. |
| Cancel, failure, reopen, and durable recent persistence from native actions | Gate | These paths need the startup/dialog host integration. They are not covered by the callback-level view test. |
| Focus existing window / already-open repository | Existing Wails behavior only | The native view does not own the Wails window registry. `OpenedElsewhere` handling remains in the existing React route. |
| Server-mode folder browser and `?openRepo` startup | Existing Wails/React behavior only | Server-mode navigation and direct-open routing remain distinct and unchanged. |
| Keyboard/accessibility and platform behavior | Partial / gate | MyGo `Button` and `ButtonBase` provide keyboard activation and labels in the headless view. Native focus rings, IME, screen-reader behavior, DPI scaling, GPU presentation, and OS dialog behavior need per-platform smoke tests. |
| Visual 1:1 parity | Not claimed | The tested view covers the landing content and recent-row structure only. The native window, app mark, exact typography and spacing, dialogs, and full route transition remain open. |

## Evidence

Run the focused view and service-backed fixture test from the repository root:

```sh
nix develop --offline --command bash -lc 'go test ./internal/nativeui -v'
```

The test writes local captures to `.cache/native-landing/`. They show the
synthetic empty state, the button hover state, and the recent repository state.
The test fixture contains no private repository data.

## Startup handoff gate

The next scoped implementation must choose and test a host boundary before
changing default startup. In particular, it must prove how the native landing
hands an opened path to the existing Wails repository window without creating
conflicting application lifecycles, while preserving the current headless server
path. Until then, the native surface is a production-oriented component and
service-backed view test, not a production desktop entry point.
