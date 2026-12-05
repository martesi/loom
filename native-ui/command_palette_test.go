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
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: actions, RecentIDs: []string{"open-assets"}}, CommandPaletteActions{
			Run: func(action CommandAction) { ran = action.ID },
		})
	}, 900, 700)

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
	if !tester.Focused("Close") {
		t.Fatal("Tab did not move focus away from command search")
	}
	tester.Key(ui.Shift, ui.KeyTab)
	tester.Frame()
	if !tester.Focused("Search commands") || !tester.HasText("Open Assets") {
		t.Fatalf("results did not reopen when focus returned: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if ran != "open-assets" || state.Open {
		t.Fatalf("run=%q open=%t, want open-assets and closed", ran, state.Open)
	}
}

func TestCommandPaletteWailsSearchParityFixture(t *testing.T) {
	fixture := []CommandAction{
		{ID: "prefix", Label: "Open", Enabled: true},
		{ID: "spaced", Label: "O p e n", Enabled: true},
		{ID: "accent", Label: "Café upload", Enabled: true},
	}
	results := paletteResults(fixture, nil, "open", false)
	if len(results) != 2 || results[0].ID != "prefix" || results[1].ID != "spaced" {
		t.Fatalf("Wails-compatible prefix ranking = %#v", results)
	}
	if got, want := normalizePaletteText("Café"), "cafe"; got != want {
		t.Fatalf("diacritic normalization = %q, want %q", got, want)
	}
	results = paletteResults(fixture, nil, "cafe", false)
	if len(results) != 1 || results[0].ID != "accent" {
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

func TestCommandPaletteAssetModeSearchLoadingErrorAndSelection(t *testing.T) {
	assets := []PaletteAsset{
		{ID: "portrait", FileName: "Café portrait.png", FilePath: "images/portraits/cafe.png", Tags: []string{"People", "Portrait"}},
		{ID: "landscape", FileName: "Landscape.jpg", FilePath: "images/landscape.jpg", Tags: []string{"Travel"}},
	}
	visibleAssets := []PaletteAsset{assets[0]}
	state := &CommandPaletteState{Open: true, Query: "@portrait", AssetRepositoryID: "repo-a", AssetRequestID: "portrait-1"}
	assetQuery, assetRequestID := "portrait", "portrait-1"
	var selected string
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Assets: visibleAssets, AssetRepositoryID: "repo-a", AssetQuery: assetQuery, AssetRequestID: assetRequestID}, CommandPaletteActions{
			ChooseAsset: func(asset PaletteAsset) { selected = asset.ID },
		})
	}, 900, 700)
	if !tester.HasText("Café portrait.png") || tester.HasText("Landscape.jpg") {
		t.Fatalf("@ search results = %q", tester.Texts())
	}
	state.Query = "@people"
	state.AssetRequestID, assetRequestID, assetQuery = "people-2", "people-2", "people"
	tester.Frame()
	if !tester.HasText("Café portrait.png") || tester.HasText("Landscape.jpg") {
		t.Fatalf("tag search results = %q", tester.Texts())
	}
	state.Query = "@images/portraits"
	state.AssetRequestID, assetRequestID, assetQuery = "path-3", "path-3", "images/portraits"
	tester.Frame()
	if !tester.HasText("Café portrait.png") || tester.HasText("Landscape.jpg") {
		t.Fatalf("path search results = %q", tester.Texts())
	}
	state.Query = "@missing-file"
	state.AssetRequestID, assetRequestID, assetQuery = "missing-4", "missing-4", "missing-file"
	visibleAssets = nil
	tester.Frame()
	if !tester.HasText("No matching assets") {
		t.Fatalf("asset empty state = %q", tester.Texts())
	}
	state.Query = "@portrait"
	state.AssetRequestID, assetRequestID, assetQuery = "portrait-5", "portrait-5", "portrait"
	visibleAssets = []PaletteAsset{assets[0]}
	tester.Frame()
	if err := tester.Click("Café portrait.png"); err != nil {
		t.Fatalf("choose asset: %v", err)
	}
	if selected != "portrait" || state.Open {
		t.Fatalf("selected=%q open=%t, want portrait and closed", selected, state.Open)
	}

	loadingState := &CommandPaletteState{Open: true, Query: "@"}
	loadingTester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, loadingState, CommandPaletteData{Assets: assets, AssetRepositoryID: "repo-a", AssetQuery: "", AssetRequestID: "load-1", AssetsLoading: true}, CommandPaletteActions{})
	}, 900, 700)
	if !loadingTester.HasText("Loading assets…") || loadingTester.HasText("No matching assets") {
		t.Fatalf("asset loading state = %q", loadingTester.Texts())
	}

	errorState := &CommandPaletteState{Open: true, Query: "@", AssetRepositoryID: "repo-a", AssetRequestID: "error-1"}
	var retries int
	assetsError := "Could not load assets."
	assetsLoading := false
	errorTester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, errorState, CommandPaletteData{
			Assets: visibleAssets, AssetRepositoryID: "repo-a", AssetQuery: "", AssetRequestID: "error-1",
			AssetsError: assetsError, AssetsLoading: assetsLoading,
		}, CommandPaletteActions{
			RetryAssets: func() { retries++; assetsLoading = true },
		})
	}, 900, 700)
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
	errorTester.Frame()
	if !errorTester.Focused("Search repository assets") || !errorTester.HasText("Café portrait.png") {
		t.Fatalf("focus=%t did not return to asset search and reopen results: %q", errorTester.Focused("Search repository assets"), errorTester.Texts())
	}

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
			staleTester := ui.NewTester(func(c *ui.Context) {
				CommandPalette(c, staleState, CommandPaletteData{
					Assets: assets[:1], AssetRepositoryID: test.dataRepo, AssetQuery: "portrait", AssetRequestID: test.dataRequest,
				}, CommandPaletteActions{ChooseAsset: func(PaletteAsset) { selected = true }})
			}, 900, 700)
			if !staleTester.HasText("Loading assets…") || staleTester.HasText("Café portrait.png") {
				t.Fatalf("stale asset results shown: %q", staleTester.Texts())
			}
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
				Assets:            []PaletteAsset{{ID: "portrait", FileName: "portrait.png", FilePath: "images/portrait.png"}},
				AssetRepositoryID: "repo-a", AssetQuery: "portrait", AssetRequestID: "request-portrait",
			}
			selected := false
			tester := ui.NewTester(func(c *ui.Context) {
				CommandPalette(c, state, data, CommandPaletteActions{ChooseAsset: func(PaletteAsset) { selected = true }})
			}, 900, 700)
			if !tester.HasText("portrait.png") {
				t.Fatal("initial current asset result is not visible")
			}
			tester.Key(0, ui.KeyDown)
			if test.switchRepo {
				state.AssetRepositoryID = "repo-b"
			} else {
				state.Query = test.staleQuery
				state.AssetRequestID = "request-landscape"
				data.AssetRequestID = "request-landscape"
			}
			tester.Frame()
			if tester.HasText("portrait.png") {
				t.Fatal("formerly visible result remained after its identity became stale")
			}
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if selected || !state.Open {
				t.Fatalf("stale keyboard selection fired=%t paletteOpen=%t", selected, state.Open)
			}
		})
	}
}

func TestCommandPaletteOversizedQuerySuppressesStaleAssetActivation(t *testing.T) {
	state := &CommandPaletteState{
		Open: true, Query: "@portrait", AssetRepositoryID: "repo-a", AssetRequestID: "request-portrait",
	}
	data := CommandPaletteData{
		Assets:            []PaletteAsset{{ID: "portrait", FileName: "portrait.png", FilePath: "images/portrait.png"}},
		AssetRepositoryID: "repo-a", AssetQuery: "portrait", AssetRequestID: "request-portrait",
	}
	selected := false
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, data, CommandPaletteActions{ChooseAsset: func(PaletteAsset) { selected = true }})
	}, 900, 700)
	tester.Key(0, ui.KeyDown)
	state.Query = "@" + strings.Repeat("x", commandPaletteMaxInputUTF16)
	tester.Frame()
	if !tester.HasText("Search text exceeds the 256 UTF-16-unit limit. Shorten the query to see results.") || tester.HasText("portrait.png") {
		t.Fatalf("oversized @ query rendered stale options: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if selected || !state.Open {
		t.Fatalf("oversized query activated stale asset: selected=%t open=%t", selected, state.Open)
	}
}

func TestCommandPaletteShortcutOnlyGroupsAndFilters(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	data := CommandPaletteData{
		ShortcutsOnly: true,
		Actions: []CommandAction{
			{ID: "zoom", Label: "Zoom in", Category: "Canvas", Shortcut: "+", Enabled: true},
			{ID: "select", Label: "Select all", Category: "Selection", Shortcuts: []string{"Mod+A"}, Enabled: true},
			{ID: "disabled", Label: "Delete asset", Category: "Assets", Shortcut: "Delete", Enabled: false},
			{ID: "no-shortcut", Label: "Open panel", Category: "Workspace", Enabled: true},
		},
	}
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, data, CommandPaletteActions{})
	}, 900, 700)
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
}

func TestCommandPaletteLongResultsScrollByPointerAndKeyboard(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	actions := make([]CommandAction, 80)
	for index := range actions {
		actions[index] = CommandAction{ID: fmt.Sprintf("action-%02d", index), Label: fmt.Sprintf("Command %02d", index), Enabled: true}
	}
	var ran string
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: actions}, CommandPaletteActions{
			Run: func(action CommandAction) { ran = action.ID },
		})
	}, 900, 700)
	firstBefore := mustFind(t, tester, "Command 00")
	tester.Scroll(firstBefore.X+firstBefore.W/2, firstBefore.Y+firstBefore.H/2, 0, 320)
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
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: actions}, CommandPaletteActions{Dismiss: func() { dismissed++ }})
	}, 800, 600)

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

func TestCommandPaletteBoundsTypedQuery(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{}, CommandPaletteActions{})
	}, 900, 700)
	oversized := strings.Repeat("界", commandPaletteMaxInputUTF16+1)
	tester.Type(oversized)
	tester.Frame()
	if state.Query != oversized || !tester.HasText("Search text exceeds the 256 UTF-16-unit limit. Shorten the query to see results.") {
		t.Fatalf("over-limit typed query changed or lacked status: len=%d text=%q", len([]rune(state.Query)), tester.Texts())
	}
	if got, tooLong := boundedPaletteInput(oversized); !tooLong || got != strings.Repeat("界", commandPaletteMaxInputUTF16) {
		t.Fatalf("bounded Unicode query prefix = %q, tooLong=%t", got, tooLong)
	}
	if got, tooLong := boundedPaletteInput(strings.Repeat("😀", commandPaletteMaxInputUTF16/2)); tooLong || got != strings.Repeat("😀", commandPaletteMaxInputUTF16/2) {
		t.Fatalf("exact UTF-16 boundary rejected: len=%d tooLong=%t", len(got), tooLong)
	}
	if _, tooLong := boundedPaletteInput(strings.Repeat("😀", commandPaletteMaxInputUTF16/2) + "x"); !tooLong {
		t.Fatal("UTF-16 query one code unit over the boundary was accepted")
	}
	spacedQuery := strings.Repeat(" ", commandPaletteMaxInputUTF16+1) + "Open"
	state.Query = spacedQuery
	tester.Frame()
	if state.Query != spacedQuery || !tester.HasText("Search text exceeds the 256 UTF-16-unit limit. Shorten the query to see results.") || tester.HasText("Open Canvas") {
		t.Fatalf("oversized whitespace query was trimmed/searched: text=%q", tester.Texts())
	}
	fields := make([]CommandAction, commandPaletteMaxResults+1)
	for i := range fields {
		fields[i] = CommandAction{ID: fmt.Sprint(i), Label: "Command", Enabled: true}
	}
	if got := len(paletteResults(fields, nil, "", false)); got != commandPaletteMaxResults {
		t.Fatalf("rendered command results = %d, want %d", got, commandPaletteMaxResults)
	}
}

func TestBoundedPaletteTagsClipBeforeJoining(t *testing.T) {
	longTag := strings.Repeat("界", commandPaletteMaxFieldRunes+300)
	joined := boundedPaletteTags([]string{longTag, strings.Repeat("z", commandPaletteMaxFieldRunes)})
	if got := len([]rune(joined)); got != commandPaletteMaxFieldRunes {
		t.Fatalf("joined tag runes = %d, want %d", got, commandPaletteMaxFieldRunes)
	}
	if joined != strings.Repeat("界", commandPaletteMaxFieldRunes) {
		t.Fatal("bounded tag rendering joined later tags or split Unicode text")
	}
}

func TestCommandPalettePastePreservesOverLimitAndRecovers(t *testing.T) {
	oversized := strings.Repeat("かな😀", 65)
	state := &CommandPaletteState{Open: true}
	var ran string
	actions := []CommandAction{{ID: "open-canvas", Label: "Open Canvas", Enabled: true}}
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: actions}, CommandPaletteActions{Run: func(action CommandAction) { ran = action.ID }})
	}, 900, 700)
	tester.SetClipboard(oversized)
	tester.Command("paste")
	tester.Frame()
	if state.Query != oversized || !tester.HasText("Search text exceeds the 256 UTF-16-unit limit. Shorten the query to see results.") || tester.HasText("Open Canvas") || ran != "" {
		t.Fatalf("oversized paste was not preserved/refused safely: queryLen=%d ran=%q text=%q", len([]rune(state.Query)), ran, tester.Texts())
	}
	tester.Command("selectAll")
	tester.SetClipboard("open canvas")
	tester.Command("paste")
	tester.Frame()
	if state.Query != "open canvas" || !tester.HasText("Open Canvas") || tester.HasText("exceeds the 256") {
		t.Fatalf("palette did not recover after shortening the query: query=%q text=%q", state.Query, tester.Texts())
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "open-canvas" || state.Open {
		t.Fatalf("recovered result could not be activated: ran=%q open=%t", ran, state.Open)
	}
}

func TestCommandPaletteCompositionDefersKeyboardActions(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var ran string
	var dismissed int
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: []CommandAction{{ID: "open-canvas", Label: "Open Canvas", Enabled: true}}}, CommandPaletteActions{
			Run: func(action CommandAction) { ran = action.ID }, Dismiss: func() { dismissed++ },
		})
	}, 900, 700)
	tester.Compose("open canvas", len([]rune("open canvas")))
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if ran != "" || dismissed != 0 || !state.Open {
		t.Fatalf("keyboard action escaped active composition: ran=%q dismissed=%d open=%t", ran, dismissed, state.Open)
	}
	tester.Type("open canvas")
	tester.Frame()
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if ran != "open-canvas" || state.Open {
		t.Fatalf("committed composition query did not activate result: ran=%q open=%t", ran, state.Open)
	}
}

func TestWindowPaletteShortcutWaitsBehindOtherModal(t *testing.T) {
	modalOpen := false
	opens := 0
	tester := ui.NewTester(func(c *ui.Context) {
		c.OnWindowShortcut(ui.Cmd, ui.KeyK, func() { opens++ })
		if modalOpen {
			ui.Modal(c, &modalOpen, func() {
				ui.Column(c).Padding(12).Children(func() {
					ui.Text(c, "Other modal")
					ui.Button(c, "Modal action")
				})
			})
		}
	}, 800, 600)
	modalOpen = true
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if opens != 0 || !modalOpen {
		t.Fatalf("window shortcut escaped another modal scope: opens=%d modalOpen=%t", opens, modalOpen)
	}
}

func TestCommandPaletteOutsideDismisses(t *testing.T) {
	state := &CommandPaletteState{}
	tester := ui.NewTester(func(c *ui.Context) {
		if ui.Button(c, "Show commands").AutoFocus().Clicked() {
			state.Open = true
		}
		CommandPalette(c, state, CommandPaletteData{}, CommandPaletteActions{})
	}, 800, 600)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !state.Open {
		t.Fatal("palette did not open")
	}
	tester.ClickAt(4, 4)
	tester.Frame()
	if state.Open {
		t.Fatalf("outside click did not dismiss: open=%t texts=%q", state.Open, tester.Texts())
	}
}

func TestCommandPaletteErrorRetryAndDisabledAction(t *testing.T) {
	state := &CommandPaletteState{Open: true}
	var retries, runs int
	errorText := "Could not load commands."
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{
			Actions: []CommandAction{{ID: "delete", Label: "Delete asset", Enabled: false, DisabledReason: "Select an asset"}},
			Error:   errorText,
		}, CommandPaletteActions{Retry: func() { retries++; errorText = "" }, Run: func(CommandAction) { runs++ }})
	}, 800, 600)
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
