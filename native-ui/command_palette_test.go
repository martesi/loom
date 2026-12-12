package nativeui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommandPaletteRecentSearchAndRun(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	actions := []CommandAction{
		{ID: "zoom-in", Label: "Zoom in", Category: "Canvas", Aliases: []string{"magnify"}, Enabled: true},
		{ID: "open-assets", Label: "Open Assets", Description: "Browse repository images", Category: "Workspace", Enabled: true},
		{ID: "rename", Label: "Rename asset", Description: "Change the filename", Category: "Assets", Enabled: true},
	}
	var ran string
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{OwnerGeneration: 1, OwnerGenerationRequired: true, Actions: actions, RecentIDs: []string{"open-assets"}}, CommandPaletteActions{
			CurrentOwnerGeneration: func() uint64 { return 1 },
			Run:                    func(action CommandAction) { ran = action.ID },
		})
	}, float32(900), float32(700))

	if !tester.HasText("Command palette") || !tester.HasText("Open Assets") {
		t.Fatalf("palette did not show its title and recent result: %q", tester.Texts())
	}
	lastResult := mustFind(t, tester, "Zoom in")
	closeButton := mustFind(t, tester, "Close")
	if closeButton.Y < lastResult.Y+lastResult.H {
		t.Fatalf("results overlap the palette footer: last=%#v close=%#v", lastResult, closeButton)
	}
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Command palette"); !ok {
		t.Fatal("palette dialog is missing its accessible name")
	}
	if _, ok := tester.AccessByRole(ui.RoleComboBox, "Search commands"); !ok {
		t.Fatal("command search is missing its combobox semantics")
	}
	texts := strings.Join(tester.Texts(), "\n")
	if strings.Index(texts, "Open Assets") > strings.Index(texts, "Rename asset") {
		t.Fatalf("recent command did not lead the result order: %q", tester.Texts())
	}
	writeScreenshot(t, "command-palette", tester.Image())
	tester.Key(0, ui.KeyTab)
	tester.Frame()
	if !state.Open {
		t.Fatal("Tab escaped the modal focus scope")
	}
	tester.Key(ui.Shift, ui.KeyTab)
	tester.Frame()
	if !tester.Focused("Search commands") || !tester.HasText("Open Assets") {
		t.Fatalf("results did not reopen when focus returned: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyEnter)
	if ran != "open-assets" || state.Open {
		t.Fatalf("run=%q open=%t, want open-assets and closed", ran, state.Open)
	}
}

func TestCommandPaletteSearchNormalizationAndRanking(t *testing.T) {
	fixture := []CommandAction{
		{ID: "prefix", Label: "Open", Enabled: true},
		{ID: "spaced", Label: "O p e n", Enabled: true},
		{ID: "accent", Label: "Café upload", Enabled: true},
	}
	var report paletteRenderReport
	results := paletteResultsWithBudget(fixture, nil, "open", false, &report)
	if report.CoverageIncomplete {
		t.Fatal("ordinary search data was reported as partial")
	}
	if len(results) != 2 || results[0].id != "prefix" || results[1].id != "spaced" {
		t.Fatalf("Wails-compatible prefix ranking = %#v", results)
	}
	if got, want := normalizePaletteText("Café"), "cafe"; got != want {
		t.Fatalf("diacritic normalization = %q, want %q", got, want)
	}
	report = paletteRenderReport{}
	results = paletteResultsWithBudget(fixture, nil, "cafe", false, &report)
	if report.CoverageIncomplete {
		t.Fatal("ordinary diacritic search was reported as partial")
	}
	if len(results) != 1 || results[0].id != "accent" {
		t.Fatalf("diacritic-insensitive results = %#v", results)
	}
	for _, test := range []struct {
		query, value string
		want         int
	}{{"open", "Open", 53}, {"open", "O p e n", 36}, {"cafe", "Café", 53}} {
		score, ok := subsequenceScore(test.query, test.value)
		if !ok || score != test.want {
			t.Errorf("subsequenceScore(%q, %q) = %d, %t; want %d, true", test.query, test.value, score, ok, test.want)
		}
	}
}

func TestCommandPaletteUsesStableActionIDsForEqualScoreTies(t *testing.T) {
	results := paletteResultsWithBudget([]CommandAction{
		{ID: "zeta", Label: "Same label", Enabled: true},
		{ID: "alpha", Label: "Same label", Enabled: true},
	}, nil, "same label", false, &paletteRenderReport{})
	if len(results) != 2 || results[0].id != "alpha" || results[1].id != "zeta" {
		t.Fatalf("equal-score action order = %#v; want stable ID order alpha, zeta", results)
	}
}

func TestCommandPaletteSortsEqualMatchesByLabelBeforeID(t *testing.T) {
	results := paletteResultsWithBudget([]CommandAction{
		{ID: "z-zulu", Label: "Same Zulu", Enabled: true},
		{ID: "z-alpha", Label: "Same Alpha", Enabled: true},
		{ID: "a-zulu", Label: "Same Zulu", Enabled: true},
		{ID: "a-alpha", Label: "Same Alpha", Enabled: true},
		{ID: "disabled-first", Label: "Same Aardvark", Enabled: false},
	}, nil, "same", false, &paletteRenderReport{})
	want := []string{"a-alpha", "z-alpha", "a-zulu", "z-zulu", "disabled-first"}
	if len(results) != len(want) {
		t.Fatalf("equal-match result count = %d, want %d", len(results), len(want))
	}
	for index, id := range want {
		if results[index].id != id {
			t.Fatalf("equal-match result order = %#v, want %v", results, want)
		}
	}
}

func retainedPaletteTestSource(state *CommandPaletteState, supply func() (CommandPaletteData, CommandPaletteActions)) {
	commandPalette(state, func(query string) (CommandPaletteData, CommandPaletteActions) {
		state.Query = query
		return supply()
	}, func(run func()) { run() })
}

func replacePaletteTestQuery(tester *ui.Tester, query string) {
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(query)
}

func TestCommandPaletteAssetModeSearchLoadingErrorAndSelection(t *testing.T) {
	assets := []PaletteAsset{
		{ID: "portrait", FileName: "Café portrait.png", FilePath: "images/portraits/cafe.png", Tags: []string{"People", "Portrait"}},
		{ID: "landscape", FileName: "Landscape.jpg", FilePath: "images/landscape.jpg", Tags: []string{"Travel"}},
	}
	visibleAssets := []PaletteAsset{assets[0]}
	state := &CommandPaletteState{Open: true, Query: "@portrait", AssetRepositoryID: "repo-a", AssetRequestID: "portrait-1"}
	assetQuery, assetRequestID := "portrait", "portrait-1"
	var selected string
	tester := ui.NewTester(func() {
		retainedPaletteTestSource(state, func() (CommandPaletteData, CommandPaletteActions) {
			return CommandPaletteData{Assets: visibleAssets, AssetRepositoryID: "repo-a", AssetQuery: assetQuery, AssetRequestID: assetRequestID}, CommandPaletteActions{
				ChooseAsset: func(asset PaletteAsset) { selected = asset.ID },
			}
		})
	}, float32(900), float32(700))
	assertPaletteAssetListItem(t, tester, assets[0], true)
	assertPaletteAssetListItem(t, tester, assets[1], false)
	state.AssetRequestID, assetRequestID, assetQuery = "people-2", "people-2", "people"
	replacePaletteTestQuery(tester, "@people")
	assertPaletteAssetListItem(t, tester, assets[0], true)
	assertPaletteAssetListItem(t, tester, assets[1], false)
	state.AssetRequestID, assetRequestID, assetQuery = "path-3", "path-3", "images/portraits"
	replacePaletteTestQuery(tester, "@images/portraits")
	assertPaletteAssetListItem(t, tester, assets[0], true)
	assertPaletteAssetListItem(t, tester, assets[1], false)
	state.AssetRequestID, assetRequestID, assetQuery = "missing-4", "missing-4", "missing-file"
	visibleAssets = nil
	replacePaletteTestQuery(tester, "@missing-file")
	if !tester.HasText("No matching assets") {
		t.Fatalf("asset empty state = %q", tester.Texts())
	}
	state.AssetRequestID, assetRequestID, assetQuery = "portrait-5", "portrait-5", "portrait"
	visibleAssets = []PaletteAsset{assets[0]}
	replacePaletteTestQuery(tester, "@portrait")
	if err := tester.Click("Café portrait.png"); err != nil {
		t.Fatalf("choose asset: %v", err)
	}
	if selected != "portrait" || state.Open {
		t.Fatalf("selected=%q open=%t, want portrait and closed", selected, state.Open)
	}

	loadingState := &CommandPaletteState{Open: true, Query: "@"}
	loadingTester := ui.NewTester(func() {
		CommandPalette(loadingState, CommandPaletteData{Assets: assets, AssetRepositoryID: "repo-a", AssetQuery: "", AssetRequestID: "load-1", AssetsLoading: true}, CommandPaletteActions{})
	}, float32(900), float32(700))
	if !loadingTester.HasText("Loading assets…") || loadingTester.HasText("No matching assets") {
		t.Fatalf("asset loading state = %q", loadingTester.Texts())
	}

	errorState := &CommandPaletteState{Open: true, Query: "@", AssetRepositoryID: "repo-a", AssetRequestID: "error-1"}
	var retries int
	assetsError := "Could not load assets."
	assetsLoading := false
	refresh := ui.NewSignal(0)
	errorTester := ui.NewTester(func() {
		retainedPaletteTestSource(errorState, func() (CommandPaletteData, CommandPaletteActions) {
			refresh.Get()
			return CommandPaletteData{
				Assets: visibleAssets, AssetRepositoryID: "repo-a", AssetQuery: "", AssetRequestID: "error-1",
				AssetsError: assetsError, AssetsLoading: assetsLoading,
			}, CommandPaletteActions{RetryAssets: func() { retries++; assetsLoading = true }}
		})
	}, float32(900), float32(700))
	if !errorTester.HasText("Could not load assets.") {
		t.Fatalf("asset error state = %q", errorTester.Texts())
	}
	errorTester.Key(0, ui.KeyTab)
	errorTester.Frame()
	if !errorTester.Focused("Retry assets") {
		t.Fatal("Tab did not focus the asset retry control")
	}
	errorTester.Key(0, ui.KeyEnter)
	errorTester.Frame()
	if retries != 1 {
		t.Fatalf("asset retry calls = %d, want 1", retries)
	}
	if !errorTester.HasText("Loading assets…") || errorTester.HasText("Could not load assets.") || errorTester.HasText("Retry assets") {
		t.Fatalf("retry loading state must hide the retained error and retry control: %q", errorTester.Texts())
	}
	assetsLoading, assetsError = false, ""
	refresh.Set(1)
	errorTester.Frame()
	if !errorTester.Focused("Search repository assets") {
		t.Fatalf("focus=%t did not return to asset search and reopen results: %q", errorTester.Focused("Search repository assets"), errorTester.Texts())
	}
	assertPaletteAssetListItem(t, errorTester, assets[0], true)

	for _, test := range []struct {
		name         string
		stateRepo    string
		dataRepo     string
		stateRequest string
		dataRequest  string
	}{
		{name: "repository switched with same query and request ID", stateRepo: "repo-b", dataRepo: "repo-a", stateRequest: "same-id", dataRequest: "same-id"},
		{name: "obsolete request", stateRepo: "repo-a", dataRepo: "repo-a", stateRequest: "new-request", dataRequest: "old-request"},
		{name: "missing state request ID", stateRepo: "repo-a", dataRepo: "repo-a", stateRequest: "", dataRequest: "old-request"},
		{name: "missing result request ID", stateRepo: "repo-a", dataRepo: "repo-a", stateRequest: "request", dataRequest: ""},
		{name: "missing repository identity", stateRepo: "", dataRepo: "repo-a", stateRequest: "request", dataRequest: "request"},
		{name: "missing result repository identity", stateRepo: "repo-a", dataRepo: "", stateRequest: "request", dataRequest: "request"},
	} {
		t.Run(test.name, func(t *testing.T) {
			staleState := &CommandPaletteState{Open: true, Query: "@portrait", AssetRepositoryID: test.stateRepo, AssetRequestID: test.stateRequest}
			selected := false
			staleTester := ui.NewTester(func() {
				CommandPalette(staleState, CommandPaletteData{
					OwnerGeneration: 1, OwnerGenerationRequired: true,
					Assets: assets[:1], AssetRepositoryID: test.dataRepo, AssetQuery: "portrait", AssetRequestID: test.dataRequest,
				}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, ChooseAsset: func(PaletteAsset) { selected = true }})
			}, float32(900), float32(700))
			if !staleTester.HasText("Loading assets…") {
				t.Fatalf("stale asset results shown: %q", staleTester.Texts())
			}
			assertPaletteAssetListItem(t, staleTester, assets[0], false)
			if err := staleTester.Click("Café portrait.png"); err == nil || selected {
				t.Fatalf("stale asset could be selected: err=%v selected=%t", err, selected)
			}
		})
	}
}

func TestCommandPaletteStaleAssetCannotBeSelectedByKeyboard(t *testing.T) {
	for _, test := range []struct {
		name       string
		staleQuery string
		switchRepo bool
	}{
		{name: "repository switch", staleQuery: "@portrait", switchRepo: true},
		{name: "query changed", staleQuery: "@landscape"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := &CommandPaletteState{
				Open: true, Query: "@portrait", AssetRepositoryID: "repo-a", AssetRequestID: "request-portrait",
			}
			data := CommandPaletteData{
				OwnerGeneration: 1, OwnerGenerationRequired: true,
				Assets:            []PaletteAsset{{ID: "portrait", FileName: "portrait.png", FilePath: "images/portrait.png"}},
				AssetRepositoryID: "repo-a", AssetQuery: "portrait", AssetRequestID: "request-portrait",
			}
			selected := false
			refresh := ui.NewSignal(false)
			tester := ui.NewTester(func() {
				retainedPaletteTestSource(state, func() (CommandPaletteData, CommandPaletteActions) {
					refresh.Get()
					return data, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, ChooseAsset: func(PaletteAsset) { selected = true }}
				})
			}, float32(900), float32(700))
			assertPaletteAssetListItem(t, tester, data.Assets[0], true)
			tester.Key(0, ui.KeyDown)
			if test.switchRepo {
				state.AssetRepositoryID = "repo-b"
				refresh.Set(true)
			} else {
				state.AssetRequestID = "request-landscape"
				data.AssetRequestID = "request-landscape"
				replacePaletteTestQuery(tester, test.staleQuery)
			}
			tester.Frame()
			assertPaletteAssetListItem(t, tester, data.Assets[0], false)
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if selected || !state.Open {
				t.Fatalf("stale keyboard selection fired=%t paletteOpen=%t", selected, state.Open)
			}
		})
	}
}

func TestCommandPaletteShortcutOnlyGroupsAndFilters(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	data := CommandPaletteData{
		OwnerGeneration: 1, OwnerGenerationRequired: true,
		ShortcutsOnly: true,
		Actions: []CommandAction{
			{ID: "zoom", Label: "Zoom in", Category: "Canvas", Shortcut: "+", Enabled: true},
			{ID: "select", Label: "Select all", Category: "Selection", Shortcuts: []string{"Mod+A"}, Enabled: true},
			{ID: "disabled", Label: "Delete asset", Category: "Assets", Shortcut: "Delete", Enabled: false},
			{ID: "no-shortcut", Label: "Open panel", Category: "Workspace", Enabled: true},
		},
	}
	var ran string
	tester := ui.NewTester(func() {
		CommandPalette(state, data, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, Run: func(action CommandAction) { ran = action.ID }})
	}, float32(900), float32(700))
	if !tester.HasText("Zoom in") || !tester.HasText("Select all") || tester.HasText("Delete asset") || tester.HasText("Open panel") {
		t.Fatalf("shortcut-only results = %q", tester.Texts())
	}
	for _, category := range []string{"Canvas", "Selection"} {
		if _, ok := tester.AccessByRole(ui.RoleHeading, category); !ok {
			t.Errorf("shortcut category %q is not an accessible heading", category)
		}
	}
	if _, ok := tester.AccessByRole(ui.RoleComboBox, "Search keyboard shortcuts"); !ok {
		t.Fatal("shortcut search is missing combobox semantics")
	}
	// The blank-query Wails order puts Select first; move across the group
	// heading to Zoom and back before activating Select.
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	zoom, zoomOK := tester.AccessByRole(ui.RoleListItem, "Zoom in")
	selectAll, selectOK := tester.AccessByRole(ui.RoleListItem, "Select all")
	if !zoomOK || !zoom.Selected || !selectOK || selectAll.Selected {
		t.Fatalf("second Down did not cross into the Canvas group: zoom=%#v select=%#v", zoom, selectAll)
	}
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	zoom, zoomOK = tester.AccessByRole(ui.RoleListItem, "Zoom in")
	selectAll, selectOK = tester.AccessByRole(ui.RoleListItem, "Select all")
	if !selectOK || !selectAll.Selected || !zoomOK || zoom.Selected {
		t.Fatalf("Up did not return across the group heading: zoom=%#v select=%#v", zoom, selectAll)
	}
	tester.Key(0, ui.KeyEnter)
	if ran != "select" || state.Open {
		t.Fatalf("keyboard navigation across shortcut groups ran=%q open=%t, want select and closed", ran, state.Open)
	}
}

func TestCommandPaletteLongResultsScrollByPointerAndKeyboard(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	actions := make([]CommandAction, 80)
	for index := range actions {
		actions[index] = CommandAction{ID: fmt.Sprintf("action-%02d", index), Label: fmt.Sprintf("Command %02d", index), Enabled: true}
	}
	var ran string
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{OwnerGeneration: 1, OwnerGenerationRequired: true, Actions: actions}, CommandPaletteActions{
			CurrentOwnerGeneration: func() uint64 { return 1 },
			Run:                    func(action CommandAction) { ran = action.ID },
		})
	}, float32(900), float32(700))
	firstBefore := mustFind(t, tester, "Command 00")
	tester.Scroll(ui.Point{X: firstBefore.X + firstBefore.W/2, Y: firstBefore.Y + firstBefore.H/2}, 0, 320)
	firstAfter := mustFind(t, tester, "Command 00")
	if firstAfter.Y >= firstBefore.Y {
		t.Fatalf("pointer scrolling did not move the first result: before=%#v after=%#v", firstBefore, firstAfter)
	}
	for range 80 {
		tester.Key(0, ui.KeyDown)
	}
	last := mustFind(t, tester, "Command 79")
	viewport := mustFind(t, tester, "Palette result viewport")
	if last.Y < viewport.Y || last.Y+last.H > viewport.Y+viewport.H {
		t.Fatalf("keyboard navigation did not place the final result within the scroll viewport: last=%#v viewport=%#v", last, viewport)
	}
	tester.Key(0, ui.KeyEnter)
	if ran != "action-79" || state.Open {
		t.Fatalf("Enter on the final scrolled result ran=%q open=%t", ran, state.Open)
	}
}

func TestCommandPaletteSearchEmptyAndEscape(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	actions := []CommandAction{
		{ID: "rename", Label: "Rename asset", Description: "Change the filename", Category: "Assets", Enabled: true},
		{ID: "zoom-in", Label: "Zoom in", Category: "Canvas", Enabled: true},
	}
	var dismissed int
	tester := ui.NewTester(func() {
		CommandPalette(state, CommandPaletteData{OwnerGeneration: 1, Actions: actions}, CommandPaletteActions{Dismiss: func() { dismissed++ }})
	}, float32(800), float32(600))

	tester.Type("filename")
	tester.Frame()
	if !tester.HasText("Rename asset") || tester.HasText("Zoom in") {
		t.Fatalf("search results = %q, want filename match only", tester.Texts())
	}
	tester.Type("zz-no-match")
	tester.Frame()
	if !tester.HasText("No matching commands") {
		t.Fatalf("missing empty state: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if state.Open || state.Query != "" || dismissed != 1 {
		t.Fatalf("Escape left open=%t query=%q, dismiss calls=%d", state.Open, state.Query, dismissed)
	}
}

func TestCommandPaletteOutsideDismisses(t *testing.T) {
	state := &CommandPaletteState{}
	tester := ui.NewTester(func() {
		open := ui.NewSignal(false)
		ui.Button("Show commands").AutoFocus().OnClick(func() {
			state.Open = true
			open.Set(true)
		})
		ui.Show(open.Get, func() {
			CommandPalette(state, CommandPaletteData{}, CommandPaletteActions{Dismiss: func() { open.Set(false) }})
		})
	}, float32(800), float32(600))
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !state.Open {
		t.Fatal("palette did not open")
	}
	tester.ClickAt(ui.Point{X: 4, Y: 4})
	tester.Frame()
	if state.Open {
		t.Fatalf("outside click did not dismiss: open=%t texts=%q", state.Open, tester.Texts())
	}
}

func TestCommandPaletteErrorRetryAndDisabledAction(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var retries, runs int
	errorText := "Could not load commands."
	tester := ui.NewTester(func() {
		retainedPaletteTestSource(state, func() (CommandPaletteData, CommandPaletteActions) {
			return CommandPaletteData{
				OwnerGeneration: 1, OwnerGenerationRequired: true,
				Actions: []CommandAction{{ID: "delete", Label: "Delete asset", Enabled: false, DisabledReason: "Select an asset"}},
				Error:   errorText,
			}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, Retry: func() { retries++; errorText = "" }, Run: func(CommandAction) { runs++ }}
		})
	}, float32(800), float32(600))
	if !tester.HasText("Could not load commands.") {
		t.Fatalf("error state missing: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyTab)
	tester.Frame()
	if !tester.Focused("Retry commands") {
		t.Fatal("Tab did not focus the command retry control")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if retries != 1 {
		t.Fatalf("retry=%d, want one retry", retries)
	}
	if !tester.Focused("Search commands") || !tester.HasText("Delete asset") {
		t.Fatalf("focus=%t did not return to command search and reopen results: %q", tester.Focused("Search commands"), tester.Texts())
	}
	errorText = ""
	tester.Frame()
	if !tester.HasText("Delete asset") {
		t.Fatalf("disabled command missing: %q", tester.Texts())
	}
	if err := tester.Click("Delete asset"); err != nil {
		t.Fatalf("click disabled command: %v", err)
	}
	if runs != 0 || !state.Open {
		t.Fatalf("runs=%d open=%t, want no run and palette still open", runs, state.Open)
	}
}

func TestCommandPaletteStandaloneCommandRetryWithoutOwnerGeneration(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	retries := 0
	errorText := "Could not load commands."
	tester := ui.NewTester(func() {
		retainedPaletteTestSource(state, func() (CommandPaletteData, CommandPaletteActions) {
			return CommandPaletteData{Error: errorText}, CommandPaletteActions{Retry: func() { retries++; errorText = "" }}
		})
	}, float32(800), float32(600))
	if !tester.HasText("Could not load commands.") {
		t.Fatalf("error state missing: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyTab)
	tester.Frame()
	if !tester.Focused("Retry commands") {
		t.Fatal("Tab did not focus the command retry control")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if retries != 1 || tester.HasText("Could not load commands.") {
		t.Fatalf("standalone retry=%d error visible=%t; want one retry and cleared error", retries, tester.HasText("Could not load commands."))
	}
}
