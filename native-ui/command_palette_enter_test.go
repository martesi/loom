package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommandPaletteInitialEnterRunsFirstEnabledResult(t *testing.T) {
	// Wails starts activeIndex at zero. MyGo starts unhighlighted, so Enter
	// must use the first ready result only when no actual option is highlighted.
	state := &CommandPaletteState{Open: true}
	var ran string
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{
			Actions: []CommandAction{{ID: "open-canvas", Label: "Open Canvas", Enabled: true}},
		}, CommandPaletteActions{Run: func(action CommandAction) { ran = action.ID }})
	}, 900, 700)
	if !tester.HasText("Open Canvas") || !tester.Focused("Search commands") {
		t.Fatal("initial palette did not show the first result with search focused")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "open-canvas" || state.Open {
		t.Fatalf("initial Enter ran=%q open=%t, want first result and closed palette", ran, state.Open)
	}
}

func TestCommandPaletteComposingEnterDoesNotRunFirstResult(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var ran string
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{
			Actions: []CommandAction{{ID: "open-canvas", Label: "Open Canvas", Enabled: true}},
		}, CommandPaletteActions{Run: func(action CommandAction) { ran = action.ID }})
	}, 900, 700)
	tester.Compose("開", 1)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "" || !state.Open {
		t.Fatalf("composing Enter ran=%q open=%t; composition must remain in the editor", ran, state.Open)
	}
}

func TestCommandPaletteInitialEnterDoesNotRunDisabledFirstResult(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var ran string
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: []CommandAction{
			{ID: "disabled", Label: "A disabled", Enabled: false},
			{ID: "enabled", Label: "B enabled", Enabled: true},
		}}, CommandPaletteActions{Run: func(action CommandAction) { ran = action.ID }})
	}, 900, 700)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "" || !state.Open {
		t.Fatalf("initial Enter ran=%q open=%t; disabled first result must not activate", ran, state.Open)
	}
}

func TestCommandPaletteEnterOnHighlightedDisabledResultDoesNotFallback(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var ran string
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: []CommandAction{
			{ID: "disabled", Label: "A disabled", Enabled: false},
			{ID: "enabled", Label: "B enabled", Enabled: true},
		}}, CommandPaletteActions{Run: func(action CommandAction) { ran = action.ID }})
	}, 900, 700)
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "" || !state.Open {
		t.Fatalf("disabled highlighted Enter fell back to %q or closed palette=%t", ran, !state.Open)
	}
}
