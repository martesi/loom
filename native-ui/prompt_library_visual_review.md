# Prompt library visual review gate

**Reusable component visual status: not verified.** Headless tests check callbacks, keyboard activation, and that nested scroll events can be sent. They do not prove that prompt text or the focus indicator is visible in a native window.

Before visual acceptance, a human reviewer must use the native app and capture screenshots for:

- A Use-enabled prompt library at **320×280** and **360×420**, in both light and dark themes.
- The outer scroll followed by the inner details scroll. Confirm the first and last lines of both the prompt and negative-prompt fields are visible and readable within the window.
- The Use action's keyboard focus indicator. Review its contrast and activate the action with the keyboard.

Keep the screenshots with the review record. Do not treat the headless scroll-event test as visual evidence. This gate does not claim WCAG conformance, native-host parity, full Unicode support, or IME parity.

## Native Desktop browse-only visual gate

Before visual acceptance of the Desktop wiring, capture the browse-only dialog at **320×280** and **360×420** in light and dark themes. Confirm that search, prompt list, and selected details remain visible and readable, that search receives focus, and that no Use/create action appears. Also verify Escape and outside-click dismissal in the native window.

## Desktop browse-only journey coverage

The protected-worker `native-ui` test suite covers the browse-only Desktop wiring with disposable SQLite repositories. It checks the real `ListPrompts` service, ordering and usage counts, selection details, locale-aware name/text/negative-text search, hidden/restored selection, unnamed prompts, autofocus, Escape and outside-click dismissal, reopen reset, repository-switch fencing, bounded retry/reopen requests, shutdown waiting, and unchanged fixture prompt/image/placement state. The component tests also cover empty, loading, error/retry, keyboard interaction, and short-narrow layouts.

These checks use MyGo's headless tester. They do not verify a native OS window, native focus behavior, visual clipping at real window sizes, or native theme rendering. The journey opens a fixture from Recent and does not open the OS directory chooser. IME composition is not tested. Tests assert dialog roles and accessible labels in MyGo's test tree; native accessibility APIs and screen-reader behavior are not tested. Record these as open host-verification gaps, not as passing coverage.
