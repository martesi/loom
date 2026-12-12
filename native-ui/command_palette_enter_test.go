package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommandPaletteInitialEnterRunsFirstResult(t *testing.T) {
	// The default selection and Enter both target the first ready result.
	state := &CommandPaletteState{Open: true}
	var ran string
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{
			OwnerGeneration: 1, OwnerGenerationRequired: true,
			Actions: []CommandAction{{ID: "open-canvas", Label: "Open Canvas", Enabled: true}},
		}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, Run: func(action CommandAction) { ran = action.ID }})
	}, float32(900), float32(700))
	if !tester.HasText("Open Canvas") || !tester.Focused("Search commands") {
		t.Fatal("initial palette did not show the first result with search focused")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "open-canvas" || state.Open {
		t.Fatalf("initial Enter ran=%q open=%t, want first result and closed palette", ran, state.Open)
	}
}

func TestCommandPaletteFirstDownThenEnterRunsTheSecondResult(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var ran string
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{Actions: []CommandAction{
			{ID: "first", Label: "First", Enabled: true},
			{ID: "second", Label: "Second", Enabled: true},
		}}, CommandPaletteActions{Run: func(action CommandAction) { ran = action.ID }})
	}, float32(900), float32(700))
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if ran != "second" || state.Open {
		t.Fatalf("Down then Enter ran=%q open=%t, want second result and closed palette", ran, state.Open)
	}
}

func TestCommandPaletteClickRunsCurrentEmittedAction(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	calls := 0
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{
			Actions: []CommandAction{{ID: "open-canvas", Label: "Open Canvas", Enabled: true}},
		}, CommandPaletteActions{
			Run: func(CommandAction) { calls++ },
		})
	}, float32(900), float32(700))
	if err := tester.Click("Open Canvas"); err != nil {
		t.Fatalf("click command option: %v", err)
	}
	if calls != 1 || state.Open {
		t.Fatalf("click dispatched %d times and open=%t; want one activation", calls, state.Open)
	}
}

func TestCommandPaletteQueryChangeEmitsCurrentResultsBeforeEnter(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var ran string
	actions := []CommandAction{
		{ID: "alpha", Label: "Alpha", Enabled: true},
		{ID: "zulu", Label: "Zulu", Enabled: true},
	}
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{OwnerGeneration: 1, OwnerGenerationRequired: true, Actions: actions}, CommandPaletteActions{
			CurrentOwnerGeneration: func() uint64 { return 1 },
			Run:                    func(action CommandAction) { ran = action.ID },
		})
	}, float32(900), float32(700))
	// MyGo's Tester settles after each sent event, so this integration test
	// verifies the query refresh pass. Synthetic same-build query changes are
	// covered by TestDecidePaletteActivationUsesOneBoundedTransaction.
	tester.Type("z")
	if ran != "" || !state.Open || state.Query != "z" || !tester.HasText("Zulu") {
		t.Fatalf("query update did not settle on current results: ran=%q open=%t query=%q texts=%q", ran, state.Open, state.Query, tester.Texts())
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "zulu" || state.Open {
		t.Fatalf("Enter after refreshed query ran=%q open=%t; want current matching result", ran, state.Open)
	}
}

func TestCommandPaletteEnterAfterResultsReorderUsesCurrentResult(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	actions := []CommandAction{
		{ID: "first", Label: "A first", Enabled: true},
		{ID: "second", Label: "B second", Enabled: true},
	}
	var ran string
	ownerGeneration := uint64(1)
	refresh := ui.NewSignal(false)
	tester := ui.NewTester(func() {
		retainedPaletteTestSource(state, func() (CommandPaletteData, CommandPaletteActions) {
			refresh.Get()
			return CommandPaletteData{OwnerGeneration: ownerGeneration, OwnerGenerationRequired: true, Actions: actions}, CommandPaletteActions{
				CurrentOwnerGeneration: func() uint64 { return ownerGeneration },
				Run:                    func(action CommandAction) { ran = action.ID },
			}
		})
	}, float32(900), float32(700))
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	actions = []CommandAction{
		{ID: "first", Label: "Z first", Enabled: true},
		{ID: "second", Label: "A second", Enabled: true},
	}
	ownerGeneration++
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "" || !state.Open {
		t.Fatalf("Enter against reordered options ran=%q open=%t; stale highlight must not dispatch", ran, state.Open)
	}
	// Publish the replacement only after testing the stale key.
	refresh.Set(true)
	tester.Frame()
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "second" || state.Open {
		t.Fatalf("Enter after reordered labels refreshed ran=%q open=%t; current alphabetical first result should run", ran, state.Open)
	}
}

func TestCommandPaletteOwnerGenerationRejectsSameIDCallbackReplacement(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	generation := uint64(1)
	oldCalls, currentCalls := 0, 0
	refresh := ui.NewSignal(false)
	tester := ui.NewTester(func() {
		retainedPaletteTestSource(state, func() (CommandPaletteData, CommandPaletteActions) {
			refresh.Get()
			return CommandPaletteData{
				OwnerGeneration:         generation,
				OwnerGenerationRequired: true,
				Actions:                 []CommandAction{{ID: "same", Label: "Same action", Enabled: true}},
			}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return generation }, Run: func(CommandAction) {
				if generation == 1 {
					oldCalls++
				} else {
					currentCalls++
				}
			}}
		})
	}, float32(900), float32(700))
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	generation = 2
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if oldCalls != 0 || currentCalls != 0 || !state.Open {
		t.Fatalf("replacement owner received stale selection: old=%d current=%d open=%t", oldCalls, currentCalls, state.Open)
	}
	// Publish the replacement only after testing the stale key.
	refresh.Set(true)
	tester.Frame()
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if oldCalls != 0 || currentCalls != 1 || state.Open {
		t.Fatalf("current owner activation old=%d current=%d open=%t", oldCalls, currentCalls, state.Open)
	}
}

func TestCommandPaletteRechecksOwnerAfterDismissCallback(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	generation := uint64(3)
	runs := 0
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{
			OwnerGeneration:         generation,
			OwnerGenerationRequired: true,
			Actions:                 []CommandAction{{ID: "action", Label: "Action", Enabled: true}},
		}, CommandPaletteActions{
			CurrentOwnerGeneration: func() uint64 { return generation },
			Run:                    func(CommandAction) { runs++ },
			Dismiss:                func() { generation++ },
		})
	}, float32(900), float32(700))
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if runs != 0 || state.Open {
		t.Fatalf("owner changed during dismiss but dispatch ran=%d open=%t", runs, state.Open)
	}
}

func TestCommandPaletteGroupsEmitItemsInFlattenedOrder(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	actions := []CommandAction{
		{ID: "a", Label: "A", Category: "One", Shortcut: "A", Enabled: true},
		{ID: "b", Label: "B", Category: "Two", Shortcut: "B", Enabled: true},
		{ID: "c", Label: "C", Category: "One", Shortcut: "C", Enabled: true},
	}
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{OwnerGeneration: 1, OwnerGenerationRequired: true, ShortcutsOnly: true, Actions: actions}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }})
	}, float32(900), float32(700))
	for index, want := range []string{"A", "C", "B", "B"} {
		if index > 0 {
			tester.Key(0, ui.KeyDown)
			tester.Frame()
		}
		for _, name := range []string{"A", "B", "C"} {
			item, ok := tester.AccessByRole(ui.RoleListItem, name)
			if !ok || item.Selected != (name == want) {
				t.Fatalf("arrow %d selected %q: item %q = %#v", index+1, want, name, item)
			}
		}
	}
}

func TestCommandPaletteZeroOwnerGenerationIsReadOnly(t *testing.T) {
	for _, test := range []struct {
		name       string
		generation uint64
		current    func() uint64
	}{
		{name: "zero generation", current: func() uint64 { return 0 }},
		{name: "missing provider", generation: 1},
		{name: "provider mismatch", generation: 1, current: func() uint64 { return 2 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := &CommandPaletteState{Open: true}
			calls := 0
			tester := ui.NewTester(func() {
				CommandPalette(state, CommandPaletteData{
					OwnerGeneration:         test.generation,
					OwnerGenerationRequired: true,
					Actions:                 []CommandAction{{ID: "action", Label: "Action", Enabled: true}},
				}, CommandPaletteActions{CurrentOwnerGeneration: test.current, Run: func(CommandAction) { calls++ }})
			}, float32(900), float32(700))
			if !tester.HasText(paletteOwnerNotice) {
				t.Fatal("missing or mismatched owner generation was not reported")
			}
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if calls != 0 || !state.Open {
				t.Fatalf("invalid owner generation dispatched: calls=%d open=%t", calls, state.Open)
			}
		})
	}
}

func TestCommandPaletteInitialEnterDoesNotFallbackForGroupedShortcuts(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	runs, chosenAssets := 0, 0
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{
			OwnerGeneration: 1, OwnerGenerationRequired: true, ShortcutsOnly: true,
			Actions: []CommandAction{{ID: "shortcut", Label: "Shortcut", Category: "Canvas", Shortcut: "Mod+K", Enabled: true}},
		}, CommandPaletteActions{
			CurrentOwnerGeneration: func() uint64 { return 1 },
			Run:                    func(CommandAction) { runs++ },
			ChooseAsset:            func(PaletteAsset) { chosenAssets++ },
		})
	}, float32(900), float32(700))
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if runs != 0 || chosenAssets != 0 || !state.Open {
		t.Fatalf("initial Enter dispatched runs=%d assets=%d or closed grouped shortcuts: open=%t", runs, chosenAssets, state.Open)
	}
}

func TestCommandPaletteEnterDoesNotChooseUnavailableOrStaleAssets(t *testing.T) {
	for _, test := range []struct {
		name        string
		stateRepo   string
		dataRepo    string
		stateReq    string
		dataReq     string
		unavailable bool
	}{
		{name: "unavailable", stateRepo: "repo", dataRepo: "repo", stateReq: "request", dataReq: "request", unavailable: true},
		{name: "stale request", stateRepo: "repo", dataRepo: "repo", stateReq: "new", dataReq: "old"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := &CommandPaletteState{
				Open: true, Query: "@", AssetRepositoryID: test.stateRepo, AssetRequestID: test.stateReq,
			}
			chosen := 0
			tester := ui.NewTester(func() {
				CommandPalette(state, CommandPaletteData{
					OwnerGeneration: 1, OwnerGenerationRequired: true,
					Assets:            []PaletteAsset{{ID: "asset", FileName: "asset.png", FilePath: "asset.png"}},
					AssetRepositoryID: test.dataRepo, AssetQuery: "", AssetRequestID: test.dataReq,
					AssetSearchUnavailable: test.unavailable,
				}, CommandPaletteActions{
					CurrentOwnerGeneration: func() uint64 { return 1 },
					ChooseAsset:            func(PaletteAsset) { chosen++ },
				})
			}, float32(900), float32(700))
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if chosen != 0 || !state.Open {
				t.Fatalf("Enter chose %d unavailable/stale assets or closed palette=%t", chosen, !state.Open)
			}
		})
	}
}

func TestCommandPaletteComposingEnterDoesNotRunFirstResult(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var ran string
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{
			OwnerGeneration: 1, OwnerGenerationRequired: true,
			Actions: []CommandAction{{ID: "open-canvas", Label: "Open Canvas", Enabled: true}},
		}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, Run: func(action CommandAction) { ran = action.ID }})
	}, float32(900), float32(700))
	tester.Compose("開", 1)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "" || !state.Open {
		t.Fatalf("composing Enter ran=%q open=%t; composition must remain in the editor", ran, state.Open)
	}
}

func TestCommandPaletteComposingEnterDoesNotChooseFirstAsset(t *testing.T) {
	state := &CommandPaletteState{Open: true, Query: "@", AssetRepositoryID: "repo", AssetRequestID: "request"}
	var selected string
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{
			OwnerGeneration: 1, OwnerGenerationRequired: true,
			Assets:            []PaletteAsset{{ID: "asset", FileName: "asset.png", FilePath: "asset.png"}},
			AssetRepositoryID: "repo", AssetQuery: paletteQuery(state.Query), AssetRequestID: "request",
		}, CommandPaletteActions{
			CurrentOwnerGeneration: func() uint64 { return 1 },
			ChooseAsset:            func(asset PaletteAsset) { selected = asset.ID },
		})
	}, float32(900), float32(700))
	tester.Compose("x", 1)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if selected != "" || !state.Open {
		t.Fatalf("composing Enter selected=%q open=%t; composition must remain in the editor", selected, state.Open)
	}
}

func TestCommandPaletteInitialEnterDoesNotRunDisabledFirstResult(t *testing.T) {
	state := &CommandPaletteState{Open: true, Query: "disabled"}
	var ran string
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{OwnerGeneration: 1, OwnerGenerationRequired: true, Actions: []CommandAction{
			{ID: "disabled", Label: "A disabled", Enabled: false},
			{ID: "enabled", Label: "B enabled", Enabled: true},
		}}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, Run: func(action CommandAction) { ran = action.ID }})
	}, float32(900), float32(700))
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "" || !state.Open {
		t.Fatalf("initial Enter ran=%q open=%t; disabled first result must not activate", ran, state.Open)
	}
}

func TestCommandPaletteEnterOnHighlightedDisabledResultDoesNotFallback(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var ran string
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{OwnerGeneration: 1, OwnerGenerationRequired: true, Actions: []CommandAction{
			{ID: "enabled", Label: "A enabled", Enabled: true},
			{ID: "disabled", Label: "B disabled", Enabled: false},
		}}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, Run: func(action CommandAction) { ran = action.ID }})
	}, float32(900), float32(700))
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	disabled, ok := tester.AccessByRole(ui.RoleListItem, "B disabled")
	if !ok || !disabled.Selected {
		t.Fatalf("Down did not highlight the disabled result: %#v", disabled)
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
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{
			OwnerGeneration: 1, OwnerGenerationRequired: true,
			Actions: []CommandAction{{ID: "action", Label: "Action", Enabled: true}},
		}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, Run: func(CommandAction) { calls++ }})
	}, float32(900), float32(700))
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	tester.KeyRepeat(0, ui.KeyEnter)
	tester.Frame()
	if calls != 1 {
		t.Fatalf("Enter repeat dispatched %d times; want exactly once", calls)
	}
}

func TestCommandPaletteTabMovesResultFocusAndEnterActivatesIt(t *testing.T) {
	for _, assetMode := range []bool{false, true} {
		name := "commands"
		input := "Search commands"
		first, second := "First", "Second"
		state := &CommandPaletteState{Open: true}
		data := CommandPaletteData{
			Actions: []CommandAction{
				{ID: "first", Label: first, Enabled: true},
				{ID: "disabled", Label: "Middle", Enabled: false},
				{ID: "second", Label: second, Enabled: true},
			},
		}
		if assetMode {
			name, input = "assets", "Search repository assets"
			first, second = "First.png", "Second.png"
			state.Query, state.AssetRepositoryID, state.AssetRequestID = "@", "repo", "request"
			data.AssetRepositoryID, data.AssetRequestID = "repo", "request"
			data.Assets = []PaletteAsset{{ID: "first", FileName: first}, {ID: "second", FileName: second}}
		}
		t.Run(name, func(t *testing.T) {
			var chosen []string
			tester := ui.NewTester(func() {
				CommandPalette(state, data, CommandPaletteActions{
					Run:         func(action CommandAction) { chosen = append(chosen, action.ID) },
					ChooseAsset: func(asset PaletteAsset) { chosen = append(chosen, asset.ID) },
				})
			}, float32(900), float32(700))
			assertFocus := func(label string) {
				t.Helper()
				tester.Frame()
				if !tester.Focused(label) {
					t.Fatalf("focus is not on %q; text: %v", label, tester.Texts())
				}
			}
			assertFocus(input)
			tester.Key(0, ui.KeyTab)
			assertFocus(first)
			tester.Key(0, ui.KeyTab)
			assertFocus(second)
			tester.Key(0, ui.KeyUp)
			assertFocus(first)
			tester.Key(ui.Shift, ui.KeyTab)
			assertFocus(input)
			tester.Key(0, ui.KeyTab)
			assertFocus(first)
			tester.Key(0, ui.KeyDown)
			assertFocus(second)
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if len(chosen) != 1 || chosen[0] != "second" || state.Open {
				t.Fatalf("Enter chose %v, open=%t; want the second row once", chosen, state.Open)
			}
		})
	}
}
