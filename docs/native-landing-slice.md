# Native landing slice: parity and remaining gates

This slice adds an opt-in MyGo v0.10.0 landing mode in the separate `native-ui`
Go module. The standard Wails desktop and server entry points remain the
defaults. MyGo requires Go 1.27.3. That requirement stays in `native-ui/go.mod`;
the Wails/server root module remains at Go 1.26.10. Linux CI tests both modules.
The Windows clipboard job reads the unchanged root `go.mod`; a separate Windows
job tests `native-ui/go.mod`.

## Scoped parity checklist

| Landing behavior | Status | Evidence or limit |
| --- | --- | --- |
| Empty-recent welcome state and open/create actions | Implemented in the native view | `ui.NewTester` finds both labeled buttons, exercises pointer callbacks, and captures rendered output. |
| Recent repositories, path, image count, and opened time | Implemented in the native view | A disposable `.loom` repository is bootstrapped in a temporary directory; `RepoService.ListRecentRepos` supplies the row. |
| Recent row selection | Opens through the Wails `RepoService.OpenRecent` path | `ui.NewTester` calls the real service on a disposable repo and checks the returned repo and durable recent-list persistence. It also checks an invalid-path error without a persistence change. |
| Text rendering, DIP bounds, hover, and light/dark colors | Verified headlessly | Tester screenshots use MyGo's rendered RGBA image; pixel assertions inspect text bounds, viewport checks contain controls at 360×640, hover changes after `Move` and `Advance`, and both themes render. |
| Keyboard focus and activation | Verified headlessly | The test tabs to Open Folder, checks focus, and activates it with Enter. Screen-reader output and native assistive-technology behavior remain unverified. |
| Long repository names and paths | Constrained in the native layout | Single-line repository names ellipsize, paths truncate in the middle, and a long synthetic path is captured at 360×640. |
| Loom brand mark | Gap | The MyGo view does not yet render the existing Loom mark. No replacement icon was drawn. |
| Native desktop startup and Wails handoff | Opt-in implementation | `task build:native-landing` builds one combined executable. Run it with `--native-landing` to start MyGo. Repo selection relaunches that same executable in Wails mode with an argument-vector path and a loopback readiness response. Standard build and server entry points stay unchanged. |
| Open Folder / Create Repo OS dialogs | Implemented in the native host | MyGo owns the directory picker. Cancel makes no service call and does not touch recents. The OS picker itself is not automated in headless CI. |
| Failed handoff and durable recent persistence | Covered at the host/service boundary | MyGo stays open on a failed handoff. The Wails route calls `RepoService.OpenRecent` once; only its success acknowledgment closes MyGo. Tester tests cover persistence and invalid-path errors. Native OS dialog cancellation is covered by its result handling, not an OS-level test. |
| Focus existing window / already-open repository | Coordinated within the combined opt-in build | The combined Wails mode uses Wails' single-instance coordination. It focuses an already-registered repo or reuses a pending open request. The standard Wails-only binary keeps its existing multi-instance behavior and does not participate in this handoff. |
| Server-mode folder browser and `?openRepo` startup | Existing Wails/React behavior only | Server-mode navigation and direct-open routing remain distinct and unchanged. |
| Keyboard/accessibility and platform behavior | Partial / gate | Headless keyboard focus and Enter activation pass. Native focus rings, screen-reader behavior, IME, DPI scaling, GPU presentation, and OS dialog behavior need per-platform smoke tests. |
| Visual 1:1 parity | Not claimed | The tested view covers the landing content and recent-row structure only. The native window, app mark, exact typography and spacing, dialogs, and full route transition remain open. |

## Evidence

Run the focused native module tests from the repository root:

```sh
nix develop --offline --command bash -lc 'cd native-ui && GOPROXY=off GOSUMDB=off go test ./... -count=1'
```

Build and start the opt-in combined executable with:

```sh
task build:native-landing
./loom-native --native-landing
```

The test writes local captures to `.cache/native-landing/`. They show the
synthetic empty and dark states, keyboard focus, the button hover state, a
recent-repository row, and a long path in a narrow viewport. They contain only
synthetic fixture names and temporary paths; no private repository data is
used. The captures are local test artifacts and are not tracked in Git.

## Integration limits

MyGo and Wails do not run nested event loops in one process. The opt-in host
starts Wails as a new process by relaunching its own executable. It sends the
selected path as one argument, waits for the Wails `OpenRecent` result, and
reports a timeout or service failure without discarding the MyGo window. Wails
single-instance coordination in the combined build routes concurrent launches
to its active Wails process. The recent-list writer serializes updates within
one process and replaces the JSON file
through a temporary file so MyGo reads do not see truncated JSON. MyGo itself
does not write the recent list.

The regular platform build and installer tasks still produce the standard
Wails-only `loom` binary. They do not package the combined opt-in artifact.
Native picker behavior, multi-process OS behavior, assistive technology, GPU
presentation, DPI scaling, and full visual parity still need platform smoke
tests. The standard Wails-only binary does not share the combined build's
single-instance lock. Do not run both builds together when you need one
authoritative window set or a fully coordinated recent list: the recent-list
lock is process-local, so concurrent writes from separate binaries can still
overwrite one another even though atomic replacement prevents partial JSON.
The native view does not yet render the existing Loom mark or claim 1:1 parity.
