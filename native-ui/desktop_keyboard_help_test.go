package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
)

func TestNativeKeyboardHelpUsesTheLayoutSymbolOutsideEditors(t *testing.T) {
	d, dispatcher, _, _ := openCanvasPointerFixture(t)
	question := false
	tester := ui.NewTester(func() {
		d.viewPresentation(func() bool { return question })
	}, float32(1200), float32(800))
	tester.ClickAt(ui.Point{X: 1100, Y: 450})
	testRawKey(tester, ui.Shift, ui.CodeSlash)
	if d.settingsOpen {
		t.Fatal("physical slash without the question-mark symbol opened Settings")
	}
	tester.Key(ui.Shift, ui.KeySlash)
	if d.settingsOpen {
		t.Fatal("a layout whose shifted key types a literal slash opened Settings")
	}

	question = true
	testRawKey(tester, ui.Ctrl|ui.Shift, ui.CodeSlash)
	if d.settingsOpen {
		t.Fatal("question mark with Control opened Settings")
	}
	testRawKey(tester, ui.Shift, ui.CodeMinus)
	awaitSettingsLoad(t, d, tester, dispatcher)
	if !d.settingsOpen || d.settingsState.ActiveTab != settingsTabKeyboard {
		t.Fatal("question mark from another physical key did not open Keyboard settings")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.KeyPress(ui.Shift, ui.KeyUnknown)
	tester.Type("?")
	tester.KeyRelease(ui.Shift, ui.KeyUnknown)
	if d.settingsOpen || !d.palette.Open || d.palette.Query != "?" {
		t.Fatal("question mark did not stay in the palette text field")
	}
	tester.Key(0, ui.KeyEscape)

	d.runOnUI(func() {
		state := d.shortcutState()
		state.overrides = repoconfig.ShortcutOverrides{"show-shortcuts": "Shift+H"}
		state.revision++
	})
	tester.Frame()
	testRawKey(tester, ui.Shift, ui.CodeSlash)
	if d.settingsOpen {
		t.Fatal("the default question mark remained active after rebinding")
	}
	tester.Key(ui.Shift, ui.KeyH)
	awaitSettingsLoad(t, d, tester, dispatcher)
	if !d.settingsOpen || d.settingsState.ActiveTab != settingsTabKeyboard {
		t.Fatal("the configured shortcut did not open Keyboard settings")
	}
}

func testRawKey(tester *ui.Tester, mods ui.Modifiers, code ui.KeyCode) {
	tester.CodeDown(mods, code)
	tester.CodeUp(mods, code)
	tester.Frame()
}
