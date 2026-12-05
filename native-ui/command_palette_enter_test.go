package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommandPaletteInitialEnterRunsFirstResult(t *testing.T) {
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

func TestCommandPaletteQueryAndEnterInSamePassDoesNotRunOldResult(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var ran string
	actions := []CommandAction{
		{ID: "alpha", Label: "Alpha", Enabled: true},
		{ID: "zulu", Label: "Zulu", Enabled: true},
	}
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: actions}, CommandPaletteActions{
			Run: func(action CommandAction) { ran = action.ID },
		})
	}, 900, 700)
	tester.Type("z")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "" || !state.Open || state.Query != "z" {
		t.Fatalf("same-pass query+Enter ran=%q open=%t query=%q; want no stale activation and retained input", ran, state.Open, state.Query)
	}
	tester.Frame()
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "zulu" || state.Open {
		t.Fatalf("Enter on refreshed query ran=%q open=%t; want current matching result", ran, state.Open)
	}
}

func TestCommandPaletteEnterAfterResultsReorderUsesCurrentResult(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	actions := []CommandAction{
		{ID: "first", Label: "A first", Enabled: true},
		{ID: "second", Label: "B second", Enabled: true},
	}
	var ran string
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: actions}, CommandPaletteActions{
			Run: func(action CommandAction) { ran = action.ID },
		})
	}, 900, 700)
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	actions = []CommandAction{
		{ID: "first", Label: "Z first", Enabled: true},
		{ID: "second", Label: "A second", Enabled: true},
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "" || !state.Open {
		t.Fatalf("Enter against reordered options ran=%q open=%t; stale highlight must not dispatch", ran, state.Open)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "second" || state.Open {
		t.Fatalf("Enter after reordered options refreshed ran=%q open=%t; want current first result", ran, state.Open)
	}
}

func TestCommandPaletteInitialEnterDoesNotFallbackInGroupedOrAssetMode(t *testing.T) {
	tests := []struct {
		name string
		state CommandPaletteState
		data  CommandPaletteData
	}{
		{
			name:  "grouped shortcuts",
			state: CommandPaletteState{Open: true},
			data: CommandPaletteData{ShortcutsOnly: true, Actions: []CommandAction{{
				ID: "shortcut", Label: "Shortcut", Category: "Canvas", Shortcut: "Mod+K", Enabled: true,
			}}},
		},
		{
			name:  "assets",
			state: CommandPaletteState{Open: true, Query: "@", AssetRepositoryID: "repo", AssetRequestID: "request"},
			data: CommandPaletteData{
				Assets: []PaletteAsset{{ID: "asset", FileName: "asset.png", FilePath: "asset.png"}},
				AssetRepositoryID: "repo", AssetRequestID: "request", AssetQuery: "",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := test.state
			runs, assets := 0, 0
			tester := ui.NewTester(func(c *ui.Context) {
				CommandPalette(c, &state, test.data, CommandPaletteActions{
					Run: func(CommandAction) { runs++ }, ChooseAsset: func(PaletteAsset) { assets++ },
				})
			}, 900, 700)
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if runs != 0 || assets != 0 || !state.Open {
				t.Fatalf("initial Enter dispatched runs=%d assets=%d open=%t", runs, assets, state.Open)
			}
		})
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
			{ID: "enabled", Label: "A enabled", Enabled: true},
			{ID: "disabled", Label: "B disabled", Enabled: false},
		}}, CommandPaletteActions{Run: func(action CommandAction) { ran = action.ID }})
	}, 900, 700)
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	disabled, ok := tester.AccessByRole(ui.RoleListItem, "B disabled")
	if !ok || !disabled.Selected {
		t.Fatalf("second Down did not highlight the disabled result: %#v", disabled)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "" || !state.Open {
		t.Fatalf("disabled highlighted Enter fell back to %q or closed palette=%t", ran, !state.Open)
	}
}

func TestCommandPaletteInitialEnterRepeatRunsOnlyOnce(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	calls := 0
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{
			Actions: []CommandAction{{ID: "action", Label: "Action", Enabled: true}},
		}, CommandPaletteActions{Run: func(CommandAction) { calls++ }})
	}, 900, 700)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	tester.KeyRepeat(0, ui.KeyEnter)
	tester.Frame()
	if calls != 1 {
		t.Fatalf("Enter repeat dispatched %d times; want exactly once", calls)
	}
}
