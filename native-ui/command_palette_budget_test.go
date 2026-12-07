package nativeui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPaletteQueryRemovesExactlyOneLeadingModePrefix(t *testing.T) {
	for _, test := range []struct {
		query string
		want  string
	}{
		{query: "@portrait", want: "portrait"},
		{query: "> commands", want: "commands"},
		{query: "@@portrait", want: "@portrait"},
		{query: ">@portrait", want: "@portrait"},
		{query: "@>portrait", want: ">portrait"},
	} {
		if got := paletteQuery(test.query); got != test.want {
			t.Errorf("paletteQuery(%q) = %q, want %q", test.query, got, test.want)
		}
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
}

func TestCommandPalettePastePreservesOverLimitAndRecovers(t *testing.T) {
	oversized := strings.Repeat("かな😀", 65)
	state := &CommandPaletteState{Open: true}
	var ran string
	actions := []CommandAction{{ID: "open-canvas", Label: "Open Canvas", Enabled: true}}
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{OwnerGeneration: 1, OwnerGenerationRequired: true, Actions: actions}, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, Run: func(action CommandAction) { ran = action.ID }})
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
		CommandPalette(c, state, CommandPaletteData{OwnerGeneration: 1, OwnerGenerationRequired: true, Actions: []CommandAction{{ID: "open-canvas", Label: "Open Canvas", Enabled: true}}}, CommandPaletteActions{
			CurrentOwnerGeneration: func() uint64 { return 1 },
			Run:                    func(action CommandAction) { ran = action.ID }, Dismiss: func() { dismissed++ },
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

func TestCommandPaletteOversizedQuerySuppressesStaleAssetActivation(t *testing.T) {
	asset := PaletteAsset{ID: "portrait", FileName: "portrait.png", FilePath: "images/portrait.png"}
	state := &CommandPaletteState{
		Open: true, Query: "@portrait", AssetRepositoryID: "repo-a", AssetRequestID: "request-portrait",
	}
	data := CommandPaletteData{
		OwnerGeneration: 1, OwnerGenerationRequired: true,
		Assets:            []PaletteAsset{asset},
		AssetRepositoryID: "repo-a", AssetQuery: "portrait", AssetRequestID: "request-portrait",
	}
	selected := false
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, data, CommandPaletteActions{CurrentOwnerGeneration: func() uint64 { return 1 }, ChooseAsset: func(PaletteAsset) { selected = true }})
	}, 900, 700)
	tester.Key(0, ui.KeyDown)
	state.Query = "@" + strings.Repeat("x", commandPaletteMaxInputUTF16)
	tester.Frame()
	if !tester.HasText("Search text exceeds the 256 UTF-16-unit limit. Shorten the query to see results.") {
		t.Fatalf("oversized @ query rendered stale options: %q", tester.Texts())
	}
	assertPaletteAssetListItem(t, tester, asset, false)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if selected || !state.Open {
		t.Fatalf("oversized query activated stale asset: selected=%t open=%t", selected, state.Open)
	}
}

func TestCommandPaletteReportsCommandSearchBudgets(t *testing.T) {
	longField := strings.Repeat("界", commandPaletteMaxFieldRunes) + "hidden-suffix"
	tooMany := make([]CommandAction, commandPaletteMaxResults+1)
	for index := range tooMany {
		tooMany[index] = CommandAction{ID: fmt.Sprint(index), Label: "Command", Enabled: true}
	}
	aliases := make([]string, 17)
	for index := range aliases {
		aliases[index] = fmt.Sprintf("alias-%d", index)
	}
	aliases[len(aliases)-1] = "hidden-alias"
	shortcuts := make([]string, 17)
	for index := range shortcuts {
		shortcuts[index] = fmt.Sprintf("shortcut-%d", index)
	}
	shortcuts[len(shortcuts)-1] = "HiddenShortcut"
	oversizedID := strings.Repeat("i", commandPaletteMaxFieldRunes+1)

	tests := []struct {
		name    string
		query   string
		actions []CommandAction
		recent  []string
		want    string
	}{
		{name: "aliases after search budget", query: "hidden-alias", actions: []CommandAction{{ID: "aliases", Label: "Other", Aliases: aliases, Enabled: true}}, want: "No matches among inspected candidates"},
		{name: "shortcuts after search budget", query: "HiddenShortcut", actions: []CommandAction{{ID: "shortcuts", Label: "Other", Shortcuts: shortcuts, Enabled: true}}, want: "No matches among inspected candidates"},
		{name: "oversized alias field suffix", query: "hidden-suffix", actions: []CommandAction{{ID: "alias-field", Label: "Other", Aliases: []string{longField}, Enabled: true}}, want: "No matches among inspected candidates"},
		{name: "oversized shortcut field suffix", query: "hidden-suffix", actions: []CommandAction{{ID: "shortcut-field", Label: "Other", Shortcuts: []string{longField}, Enabled: true}}, want: "No matches among inspected candidates"},
		{name: "searchable field suffix", query: "hidden-suffix", actions: []CommandAction{{ID: "field", Label: longField, Enabled: true}}, want: "No matches among inspected candidates"},
		{name: "oversized action ID", actions: []CommandAction{{ID: oversizedID, Label: "Open Canvas", Enabled: true}}, want: "No matches among inspected candidates"},
		{name: "candidate cap", actions: tooMany, want: "128 shown"},
		{name: "recent ID cap", actions: []CommandAction{{ID: "recent", Label: "Recent", Enabled: true}}, recent: makeRecentIDs(), want: "Some results or ordering may be incomplete"},
		{name: "oversized recent ID", actions: []CommandAction{{ID: "recent", Label: "Recent", Enabled: true}}, recent: []string{oversizedID}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := &CommandPaletteState{Open: true, Query: test.query}
			tester := ui.NewTester(func(c *ui.Context) {
				CommandPalette(c, state, CommandPaletteData{Actions: test.actions, RecentIDs: test.recent}, CommandPaletteActions{})
			}, 900, 700)
			if test.name == "oversized action ID" {
				if _, ok := tester.AccessByRole(ui.RoleStatus, paletteInvalidIdentityNotice); !ok || tester.HasText(paletteCoverageNotice) {
					t.Fatalf("invalid action ID was not reported distinctly: %q", tester.Texts())
				}
			} else if !tester.HasText(paletteCoverageNotice) {
				t.Fatalf("budget omission lacks accessible notice: %q", tester.Texts())
			}
			if test.want != "" && !tester.HasText(test.want) {
				t.Fatalf("budget result/status %q missing: %q", test.want, tester.Texts())
			}
		})
	}
}

func TestCommandPaletteReportsAssetDisplayBudgets(t *testing.T) {
	oversizedID := strings.Repeat("i", commandPaletteMaxFieldRunes+1)
	longName := strings.Repeat("界", commandPaletteMaxFieldRunes+1)
	longTag := strings.Repeat("界", commandPaletteMaxFieldRunes+1)
	tooManyTags := make([]string, 17)
	for index := range tooManyTags {
		tooManyTags[index] = fmt.Sprintf("tag-%d", index)
	}
	tests := []struct {
		name   string
		assets []PaletteAsset
		want   string
	}{
		{name: "oversized asset ID is omitted", assets: []PaletteAsset{{ID: oversizedID, FileName: "portrait.png", FilePath: "images/portrait.png"}}, want: "No matches among inspected candidates"},
		{name: "filename suffix is clipped", assets: []PaletteAsset{{ID: "name", FileName: longName, FilePath: "images/portrait.png"}}, want: strings.Repeat("界", commandPaletteMaxFieldRunes)},
		{name: "tag field is clipped", assets: []PaletteAsset{{ID: "tag", FileName: "portrait.png", FilePath: "images/portrait.png", Tags: []string{longTag}}}, want: strings.Repeat("界", commandPaletteMaxFieldRunes)},
		{name: "tags after count budget are omitted", assets: []PaletteAsset{{ID: "tags", FileName: "portrait.png", FilePath: "images/portrait.png", Tags: tooManyTags}}, want: "tag-15"},
		{name: "asset candidate cap", assets: manyPaletteAssets(), want: "128 shown"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := &CommandPaletteState{Open: true, Query: "@", AssetRepositoryID: "repo", AssetRequestID: "request"}
			tester := ui.NewTester(func(c *ui.Context) {
				CommandPalette(c, state, CommandPaletteData{
					Assets: test.assets, AssetRepositoryID: "repo", AssetQuery: "", AssetRequestID: "request",
				}, CommandPaletteActions{})
			}, 900, 700)
			if test.name == "oversized asset ID is omitted" {
				if _, ok := tester.AccessByRole(ui.RoleStatus, paletteInvalidIdentityNotice); !ok || tester.HasText(paletteCoverageNotice) {
					t.Fatalf("invalid asset ID was not reported distinctly: %q", tester.Texts())
				}
			} else if test.name == "asset candidate cap" && !tester.HasText(paletteCoverageNotice) {
				t.Fatalf("asset candidate omission lacks accessible coverage notice: %q", tester.Texts())
			}
			if test.name != "asset candidate cap" && test.name != "oversized asset ID is omitted" && !tester.HasText(paletteDetailsNotice) {
				t.Fatalf("asset display clipping lacks accessible detail notice: %q", tester.Texts())
			}
			if test.want != "" && !tester.HasText(test.want) {
				t.Fatalf("asset budget result/status %q missing: %q", test.want, tester.Texts())
			}
		})
	}
}

func TestBoundedPaletteTagsClipBeforeJoining(t *testing.T) {
	longTag := strings.Repeat("界", commandPaletteMaxFieldRunes+300)
	var report paletteRenderReport
	joined := boundedPaletteTags([]string{longTag, strings.Repeat("z", commandPaletteMaxFieldRunes)}, &report)
	if got := len([]rune(joined)); got != commandPaletteMaxFieldRunes {
		t.Fatalf("joined tag runes = %d, want %d", got, commandPaletteMaxFieldRunes)
	}
	if joined != strings.Repeat("界", commandPaletteMaxFieldRunes) || !report.DetailsTruncated {
		t.Fatal("bounded tag rendering did not report and preserve only the bounded Unicode prefix")
	}
}

func TestPaletteAssetCombinedLabelBoundaryAndUnicode(t *testing.T) {
	for _, test := range []struct {
		name      string
		nameRunes int
		pathRunes int
		wantClip  bool
	}{
		{name: "exact combined limit", nameRunes: 500, pathRunes: commandPaletteMaxFieldRunes - 502},
		{name: "below combined limit", nameRunes: 500, pathRunes: commandPaletteMaxFieldRunes - 503},
		{name: "above combined limit", nameRunes: 500, pathRunes: commandPaletteMaxFieldRunes - 501, wantClip: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			asset := PaletteAsset{
				ID: "asset", FileName: strings.Repeat("界", test.nameRunes),
				FilePath: strings.Repeat("😀", test.pathRunes),
			}
			var report paletteRenderReport
			results := boundedPaletteAssets([]PaletteAsset{asset}, &report)
			if len(results) != 1 {
				t.Fatalf("bounded assets = %d, want 1", len(results))
			}
			wantLength := min(commandPaletteMaxFieldRunes, test.nameRunes+2+test.pathRunes)
			if got := len([]rune(results[0].label)); got != wantLength {
				t.Fatalf("combined label has %d runes, want %d", got, wantLength)
			}
			if report.DetailsTruncated != test.wantClip {
				t.Fatalf("details truncated=%t, want %t", report.DetailsTruncated, test.wantClip)
			}
		})
	}
}

func TestPaletteAssetReadinessPreventsCandidateScanning(t *testing.T) {
	assets := []PaletteAsset{{ID: "asset", FileName: "portrait.png"}}
	for _, test := range []struct {
		name  string
		state CommandPaletteState
		data  CommandPaletteData
		want  paletteAssetState
	}{
		{name: "unavailable wins", state: CommandPaletteState{Query: "@portrait"}, data: CommandPaletteData{AssetSearchUnavailable: true, Assets: assets}, want: paletteAssetsUnavailable},
		{name: "missing identity loads", state: CommandPaletteState{Query: "@portrait"}, data: CommandPaletteData{Assets: assets}, want: paletteAssetsLoading},
		{name: "invalid oversized identity", state: CommandPaletteState{Query: "@portrait", AssetRepositoryID: strings.Repeat("r", commandPaletteMaxFieldRunes+1), AssetRequestID: "request"}, data: CommandPaletteData{Assets: assets, AssetRepositoryID: "repo", AssetRequestID: "request", AssetQuery: "portrait"}, want: paletteAssetsInvalidIdentity},
		{name: "stale identity", state: CommandPaletteState{Query: "@portrait", AssetRepositoryID: "repo", AssetRequestID: "new"}, data: CommandPaletteData{Assets: assets, AssetRepositoryID: "repo", AssetRequestID: "old", AssetQuery: "portrait"}, want: paletteAssetsStale},
		{name: "loading", state: CommandPaletteState{Query: "@portrait", AssetRepositoryID: "repo", AssetRequestID: "request"}, data: CommandPaletteData{Assets: assets, AssetRepositoryID: "repo", AssetRequestID: "request", AssetQuery: "portrait", AssetsLoading: true}, want: paletteAssetsLoading},
		{name: "error", state: CommandPaletteState{Query: "@portrait", AssetRepositoryID: "repo", AssetRequestID: "request"}, data: CommandPaletteData{Assets: assets, AssetRepositoryID: "repo", AssetRequestID: "request", AssetQuery: "portrait", AssetsError: "failed"}, want: paletteAssetsFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := preparePaletteSnapshot(&test.state, test.data)
			if snapshot.assetState != test.want || snapshot.report.AssetCandidates != 0 || len(snapshot.assets) != 0 {
				t.Fatalf("state=%d scanned=%d results=%d, want state=%d and no scan", snapshot.assetState, snapshot.report.AssetCandidates, len(snapshot.assets), test.want)
			}
		})
	}
}

func TestPaletteOversizedQueryPrecedesProviderErrorsAndStaleChoices(t *testing.T) {
	state := CommandPaletteState{
		Query:             "@" + strings.Repeat("x", commandPaletteMaxInputUTF16),
		AssetRepositoryID: "repo", AssetRequestID: "new-request",
	}
	snapshot := preparePaletteSnapshot(&state, CommandPaletteData{
		Assets:            []PaletteAsset{{ID: "stale", FileName: "stale.png"}},
		AssetRepositoryID: "repo", AssetRequestID: "old-request", AssetQuery: "old",
		AssetsError: strings.Repeat("error", commandPaletteMaxFieldRunes),
	})
	if !snapshot.queryTooLong || snapshot.assetState != paletteAssetsLoading || snapshot.report.AssetCandidates != 0 ||
		snapshot.assetError != "" || snapshot.report.DiagnosticTruncated {
		t.Fatalf("oversized query did not stop before stale/error processing: %#v", snapshot)
	}
}

func TestPaletteEmptyEligibleIDsReportIncompleteCoverage(t *testing.T) {
	t.Run("matching command", func(t *testing.T) {
		state := &CommandPaletteState{Open: true, Query: "open"}
		tester := ui.NewTester(func(c *ui.Context) {
			CommandPalette(c, state, CommandPaletteData{
				Actions: []CommandAction{{Label: "Open Canvas", Enabled: true}},
			}, CommandPaletteActions{})
		}, 900, 700)
		if _, ok := tester.AccessByRole(ui.RoleStatus, paletteInvalidIdentityNotice); !ok ||
			tester.HasText(paletteCoverageNotice) || !tester.HasText("No matches among inspected candidates") {
			t.Fatalf("empty command ID was omitted without an honest warning: %q", tester.Texts())
		}
	})
	t.Run("unrelated command has no false warning", func(t *testing.T) {
		state := &CommandPaletteState{Open: true, Query: "open"}
		tester := ui.NewTester(func(c *ui.Context) {
			CommandPalette(c, state, CommandPaletteData{
				Actions: []CommandAction{{Label: "Delete", Enabled: true}},
			}, CommandPaletteActions{})
		}, 900, 700)
		if tester.HasText(paletteCoverageNotice) || tester.HasText(paletteInvalidIdentityNotice) ||
			!tester.HasText("No matching commands") {
			t.Fatalf("unmatched empty command ID generated a warning: %q", tester.Texts())
		}
	})
	t.Run("clipped fields retain identity uncertainty", func(t *testing.T) {
		state := &CommandPaletteState{Open: true, Query: "hidden"}
		alias := strings.Repeat("x", commandPaletteMaxFieldRunes) + "hidden"
		tester := ui.NewTester(func(c *ui.Context) {
			CommandPalette(c, state, CommandPaletteData{
				Actions: []CommandAction{{Label: "Delete", Aliases: []string{alias}, Enabled: true}},
			}, CommandPaletteActions{})
		}, 900, 700)
		if !tester.HasText(paletteCoverageNotice) || !tester.HasText(paletteInvalidIdentityNotice) {
			t.Fatalf("clipped search field hid possible empty-ID match: %q", tester.Texts())
		}
	})
	t.Run("asset", func(t *testing.T) {
		state := &CommandPaletteState{Open: true, Query: "@portrait", AssetRepositoryID: "repo", AssetRequestID: "request"}
		tester := ui.NewTester(func(c *ui.Context) {
			CommandPalette(c, state, CommandPaletteData{
				Assets: []PaletteAsset{{FileName: "portrait.png"}}, AssetRepositoryID: "repo",
				AssetQuery: "portrait", AssetRequestID: "request",
			}, CommandPaletteActions{})
		}, 900, 700)
		if _, ok := tester.AccessByRole(ui.RoleStatus, paletteInvalidIdentityNotice); !ok ||
			tester.HasText(paletteCoverageNotice) || !tester.HasText("No matches among inspected candidates") {
			t.Fatalf("empty asset ID was omitted without an honest warning: %q", tester.Texts())
		}
	})
}

func TestShortcutPaletteUnknownEligibilityReportsInvalidIdentity(t *testing.T) {
	shortcuts := make([]string, commandPaletteMaxSearchTerms+1)
	shortcuts[len(shortcuts)-1] = "Mod+X"
	action := CommandAction{Label: "Open Canvas", Shortcuts: shortcuts, Enabled: true}
	state := &CommandPaletteState{Open: true, Query: "open"}
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{ShortcutsOnly: true, Actions: []CommandAction{action}}, CommandPaletteActions{})
	}, 900, 700)
	if _, ok := tester.AccessByRole(ui.RoleStatus, paletteInvalidIdentityNotice); !ok ||
		!tester.HasText(paletteCoverageNotice) || !tester.HasText("0 shown") || tester.HasText("Open Canvas") {
		t.Fatalf("uncertain shortcut eligibility hid the invalid identity or count warning: %q", tester.Texts())
	}
}

func TestShortcutPaletteIneligibleEmptyIDsDoNotReportIdentity(t *testing.T) {
	noShortcut := CommandAction{Label: "Open Canvas", Shortcuts: make([]string, commandPaletteMaxSearchTerms), Enabled: true}
	disabledShortcut := CommandAction{
		Label: "Open Canvas", Shortcuts: []string{"", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "Mod+X"},
		Enabled: false,
	}
	for _, action := range []CommandAction{noShortcut, disabledShortcut} {
		state := &CommandPaletteState{Open: true, Query: "open"}
		tester := ui.NewTester(func(c *ui.Context) {
			CommandPalette(c, state, CommandPaletteData{ShortcutsOnly: true, Actions: []CommandAction{action}}, CommandPaletteActions{})
		}, 900, 700)
		if tester.HasText(paletteInvalidIdentityNotice) || tester.HasText(paletteCoverageNotice) || tester.HasText("Open Canvas") {
			t.Fatalf("ineligible empty-ID action produced a warning or result: %q", tester.Texts())
		}
	}
}

func TestPaletteDuplicateIDsAreOmittedAndReported(t *testing.T) {
	commandReport := paletteRenderReport{}
	commands := paletteResultsWithBudget([]CommandAction{
		{ID: "same", Label: "Open Canvas", Enabled: true},
		{ID: "same", Label: "Open Camera", Enabled: true},
	}, nil, "open", false, &commandReport)
	if len(commands) != 0 || !commandReport.InvalidIdentity {
		t.Fatalf("duplicate command identities were emitted: results=%#v report=%#v", commands, commandReport)
	}
	assetReport := paletteRenderReport{}
	assets := boundedPaletteAssets([]PaletteAsset{
		{ID: "same", FileName: "first.png"},
		{ID: "same", FileName: "second.png"},
	}, &assetReport)
	if len(assets) != 0 || !assetReport.InvalidIdentity {
		t.Fatalf("duplicate asset identities were emitted: results=%#v report=%#v", assets, assetReport)
	}
}

func TestPaletteClippedLabelReportsDetailTruncationWithoutOrderingUncertainty(t *testing.T) {
	sharedPrefix := strings.Repeat("界", commandPaletteMaxFieldRunes)
	actions := []CommandAction{
		{ID: "first", Label: sharedPrefix + "z", Enabled: true},
		{ID: "second", Label: sharedPrefix + "a", Enabled: true},
	}
	state := &CommandPaletteState{Open: true}
	var snapshot paletteSnapshot
	tester := ui.NewTester(func(c *ui.Context) {
		CommandPalette(c, state, CommandPaletteData{Actions: actions}, CommandPaletteActions{})
		snapshot = preparePaletteSnapshot(state, CommandPaletteData{Actions: actions})
	}, 900, 700)
	if snapshot.report.CoverageIncomplete || !snapshot.report.DetailsTruncated || len(snapshot.commands) != 2 ||
		snapshot.commands[0].actionIndex != 0 || snapshot.commands[1].actionIndex != 1 {
		t.Fatalf("clipped-label truncation report/order = %#v", snapshot)
	}
	if tester.HasText(paletteCoverageNotice) || !tester.HasText(paletteDetailsNotice) {
		t.Fatalf("clipped-label detail notice/ordering status was incorrect: %q", tester.Texts())
	}
}

func makeRecentIDs() []string {
	ids := make([]string, commandPaletteMaxResults+1)
	for index := range ids {
		ids[index] = fmt.Sprintf("recent-%d", index)
	}
	return ids
}

func manyPaletteAssets() []PaletteAsset {
	assets := make([]PaletteAsset, commandPaletteMaxResults+1)
	for index := range assets {
		assets[index] = PaletteAsset{ID: fmt.Sprintf("asset-%d", index), FileName: "Asset", FilePath: "assets/asset.png"}
	}
	return assets
}
