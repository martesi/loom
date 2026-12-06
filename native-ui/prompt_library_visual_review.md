# Prompt library visual review gate

**Reusable component visual status: not verified.** Headless tests check callbacks, keyboard activation, and that nested scroll events can be sent. They do not prove that prompt text or the focus indicator is visible in a window.

For the Use-enabled variant, use the existing Wails prompt dialog as the host path; the MyGo-native development app is browse-only. Before visual acceptance, capture screenshots at **680×480** and **900×720**, in both light and dark themes, and check:

- The outer scroll followed by the inner details scroll. Confirm the first and last lines of both the prompt and negative-prompt fields are visible and readable within the window.
- The Use action's keyboard focus indicator. Review its contrast and activate the action with the keyboard.

Keep the screenshots with the review record. The **320×280** and **360×420** cases in `ui.Tester` are headless layout checks, not native-window evidence. This gate does not claim WCAG conformance, full Unicode support, or IME parity.

## Native Desktop browse-only visual gate

Before visual acceptance of the MyGo-native Desktop wiring, capture the browse-only dialog in the development window at its **680×480** minimum size and at **900×720**, in light and dark themes. Confirm that search, prompt list, selected details, and Close remain visible and readable; search receives focus; and no Use/create action appears. Also verify Close, Escape, and outside-click dismissal in the native window.

## Desktop browse-only journey coverage

The protected-worker `native-ui` test suite covers the browse-only Desktop wiring with disposable SQLite repositories. It checks the real `ListPrompts` service, ordering and usage counts, selection details, locale-aware name/text/negative-text search, hidden/restored selection, unnamed detail headings, autofocus, keyboard Close, Escape and outside-click dismissal, reopen reset, repository-switch fencing, bounded retry/reopen requests, and shutdown waiting. The journey snapshots fixture image rows and image/board association rows before and after browsing, and compares persisted prompt records. The fixture is bootstrapped before the snapshot. `ListPrompts` calls `store.Bootstrap`, which can create `.loom` directories and apply pending migrations in other repositories; this test does not claim that those filesystem or migration side effects never occur. Component tests also cover empty, loading, error/retry, keyboard interaction, and short-narrow layouts.

These checks use MyGo's headless tester. The locale test sets the tester locale to `tr-TR`; propagation of the actual native host locale through `c.Locale()` remains unverified. The tests do not verify a native OS window, native focus behavior, visual clipping at real window sizes, or native theme rendering. The journey opens a fixture from Recent and does not open the OS directory chooser. IME composition is not tested. Tests assert dialog roles and accessible labels in MyGo's test tree; native accessibility APIs and screen-reader behavior are not tested. Record these as open host-verification gaps, not as passing coverage.
