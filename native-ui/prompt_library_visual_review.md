# Prompt library visual review gate

**Status: not verified.** Headless tests check callbacks, keyboard activation, and that nested scroll events can be sent. They do not prove that prompt text or the focus indicator is visible in a native window.

Before visual acceptance, a human reviewer must use the native app and capture screenshots for:

- A Use-enabled prompt library at **320×280** and **360×420**, in both light and dark themes.
- The outer scroll followed by the inner details scroll. Confirm the first and last lines of both the prompt and negative-prompt fields are visible and readable within the window.
- The Use action's keyboard focus indicator. Review its contrast and activate the action with the keyboard.

Keep the screenshots with the review record. Do not treat the headless scroll-event test as visual evidence. This gate does not claim WCAG conformance, native-host parity, full Unicode support, or IME parity. Application wiring, persistence, and host behavior are outside this component review.
