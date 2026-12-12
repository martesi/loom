package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
)

func TestNativeKeyboardHelpUsesTheLayoutSymbolOutsideEditors(t *testing.T) {
	d, dispatcher, _, _ := openCanvasPointerFixture(t)
	question := false
	tester := ui.NewTester(func(c *ui.Context) {
		d.runOnUI(func() { d.viewOnUI(c, func() bool { return question }) })
	}, 1200, 800)
	tester.ClickAt(1100, 450)
	tester.KeyAt(ui.Shift, ui.KeySlash)
	if d.settingsOpen {
		t.Fatal("physical slash without the question-mark symbol opened Settings")
	}
	tester.Key(ui.Shift, ui.KeySlash)
	if d.settingsOpen {
		t.Fatal("a layout whose shifted key types a literal slash opened Settings")
	}

	question = true
	tester.KeyAt(ui.Ctrl|ui.Shift, ui.KeySlash)
	if d.settingsOpen {
		t.Fatal("question mark with Control opened Settings")
	}
	tester.KeyAt(ui.Shift, ui.KeyMinus)
	awaitSettingsLoad(t, d, tester, dispatcher)
	if !d.settingsOpen || d.settingsState.ActiveTab != settingsTabKeyboard {
		t.Fatal("question mark from another physical key did not open Keyboard settings")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.TypeKey(ui.Shift, ui.KeyUnknown, "?")
	if d.settingsOpen || !d.palette.Open || d.palette.Query != "?" {
		t.Fatal("question mark did not stay in the palette text field")
	}
	tester.Key(0, ui.KeyEscape)

	d.runOnUI(func() {
		d.shortcutState().overrides = repoconfig.ShortcutOverrides{"show-shortcuts": "Shift+H"}
	})
	tester.Frame()
	tester.KeyAt(ui.Shift, ui.KeySlash)
	if d.settingsOpen {
		t.Fatal("the default question mark remained active after rebinding")
	}
	tester.Key(ui.Shift, ui.KeyH)
	awaitSettingsLoad(t, d, tester, dispatcher)
	if !d.settingsOpen || d.settingsState.ActiveTab != settingsTabKeyboard {
		t.Fatal("the configured shortcut did not open Keyboard settings")
	}
}
