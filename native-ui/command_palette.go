package nativeui

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

const paletteCoverageNotice = "Some results or ordering may be incomplete due to palette search limits."
const paletteDetailsNotice = "Some displayed or accessible details were truncated due to palette limits."
const paletteDiagnosticNotice = "Error details were truncated."
const paletteInvalidIdentityNotice = "A candidate with a missing or oversized ID was omitted; results may be incomplete."
const paletteOwnerNotice = "Action owner identity is unavailable; results are read-only."

// CommandAction is the display and eligibility data for one palette command.
// The palette does not discover commands or perform their work.
type CommandAction struct {
	ID             string
	Label          string
	Description    string
	Category       string
	Aliases        []string
	Shortcut       string
	Shortcuts      []string
	Context        string
	Enabled        bool
	DisabledReason string
}

// PaletteAsset is an asset row supplied by the caller for @ searches.
type PaletteAsset struct {
	ID       string
	FileName string
	FilePath string
	Tags     []string
}

// CommandPaletteState is view state owned by the caller.
type CommandPaletteState struct {
	Open              bool
	Query             string
	AssetRepositoryID string
	AssetRequestID    string

	optionsOpened bool
	inputFocused  bool
	restoreFocus  bool
	emission      paletteEmission
}

// CommandPaletteData is the command and asset data to show. RecentIDs are
// ordered from most recent to least recent and are promoted only for commands.
// Assets must already be query-matched and ordered by the caller's search
// provider. The UI does not reproduce Wails MiniSearch or its panel/palette
// ordering policy; the host integration must adapt that provider. The owner
// must set non-empty repository and request IDs. Repository IDs must change
// when the active repository changes. Request IDs must be unique for every
// search or refresh request within a repository and must not be reused while old results
// can still arrive. The component rejects missing or mismatched IDs, query,
// and repository, but cannot detect reuse of an opaque ID by its owner.
// Provider integration and ID-generation behavior need host-level tests.
// MyGo has no public initial-highlight setter. Plain command and asset Enter
// activate the first result without claiming it is highlighted; initial
// ArrowDown and active-descendant parity remain gaps. Grouped shortcut Enter
// fallback remains absent, unlike Wails.
// AssetSearchUnavailable is an explicit opt-out for hosts without a provider.
// Its zero value preserves standalone callers that supply asset data.
type CommandPaletteData struct {
	// Set OwnerGenerationRequired when the host must validate OwnerGeneration.
	// Standalone callers may omit it when action IDs keep stable callback owners.
	// When enabled, OwnerGeneration must be non-zero and change whenever the action owner,
	// session, catalog revision, callback target, or eligibility context changes.
	// In particular, a caller must change it if an action ID now targets a
	// different callback. Do not reuse a generation while old options may remain
	// emitted. When validation is required, a missing generation renders results read-only.
	OwnerGeneration         uint64
	OwnerGenerationRequired bool
	Actions                 []CommandAction
	Assets                  []PaletteAsset
	AssetRepositoryID       string
	AssetQuery              string
	AssetRequestID          string
	RecentIDs               []string
	Error                   string
	AssetsLoading           bool
	AssetsError             string
	ShortcutsOnly           bool
	// ActiveAssetsOnly labels a browse list from the already-loaded active
	// workspace snapshot. It does not enable text search or all-status coverage.
	ActiveAssetsOnly       bool
	AssetSearchUnavailable bool
}

// CommandPaletteActions contains side effects selected by the caller.
type CommandPaletteActions struct {
	// CurrentOwnerGeneration returns the live owner revision on the UI thread.
	// It is required when CommandPaletteData.OwnerGenerationRequired is true,
	// and must agree with CommandPaletteData.OwnerGeneration.
	CurrentOwnerGeneration func() uint64
	Run                    func(CommandAction)
	ChooseAsset            func(PaletteAsset)
	Retry                  func()
	RetryAssets            func()
	Dismiss                func()
}

func preparePaletteSnapshot(state *CommandPaletteState, data CommandPaletteData) paletteSnapshot {
	snapshot := paletteSnapshot{assetState: paletteAssetsLoading}
	boundedQuery, queryTooLong := boundedPaletteInput(state.Query)
	if queryTooLong {
		snapshot.queryTooLong = true
		return snapshot
	}
	snapshot.assetMode = strings.HasPrefix(strings.TrimSpace(boundedQuery), "@")
	snapshot.query = paletteQuery(boundedQuery)
	if !snapshot.assetMode {
		if data.Error != "" {
			snapshot.commandError, snapshot.report.DiagnosticTruncated = boundedPaletteText(data.Error, commandPaletteMaxFieldRunes)
			return snapshot
		}
		snapshot.commands = paletteResultsWithBudget(data.Actions, data.RecentIDs, snapshot.query, data.ShortcutsOnly, &snapshot.report)
		if data.ShortcutsOnly {
			snapshot.commandGroups = groupPaletteResults(snapshot.commands, &snapshot.report)
		}
		snapshot.resultCount = len(snapshot.commands)
		if snapshot.resultCount == 0 {
			snapshot.noMatchText = "No matching commands"
			if snapshot.report.CoverageIncomplete || snapshot.report.InvalidIdentity {
				snapshot.noMatchText = "No matches among inspected candidates; results may be incomplete."
			}
		}
		return snapshot
	}
	snapshot.activeAssetsOnly = data.ActiveAssetsOnly && snapshot.query == ""
	if data.AssetSearchUnavailable || data.ActiveAssetsOnly && snapshot.query != "" {
		snapshot.assetState = paletteAssetsUnavailable
		return snapshot
	}
	_, providerQueryTooLong := boundedPaletteInput(data.AssetQuery)
	if !paletteFieldWithinLimit(state.AssetRepositoryID) ||
		!paletteFieldWithinLimit(data.AssetRepositoryID) || !paletteFieldWithinLimit(state.AssetRequestID) ||
		!paletteFieldWithinLimit(data.AssetRequestID) {
		snapshot.assetState = paletteAssetsInvalidIdentity
		return snapshot
	}
	if providerQueryTooLong {
		snapshot.assetState = paletteAssetsInvalidQuery
		return snapshot
	}
	if state.AssetRepositoryID == "" || data.AssetRepositoryID == "" || state.AssetRequestID == "" || data.AssetRequestID == "" {
		snapshot.assetState = paletteAssetsLoading
		return snapshot
	}
	if state.AssetRepositoryID != data.AssetRepositoryID || state.AssetRequestID != data.AssetRequestID || data.AssetQuery != snapshot.query {
		snapshot.assetState = paletteAssetsStale
		return snapshot
	}
	if data.AssetsLoading {
		snapshot.assetState = paletteAssetsLoading
		return snapshot
	}
	if data.AssetsError != "" {
		snapshot.assetState = paletteAssetsFailed
		snapshot.assetError, snapshot.report.DiagnosticTruncated = boundedPaletteText(data.AssetsError, commandPaletteMaxFieldRunes)
		return snapshot
	}
	snapshot.assetState = paletteAssetsReady
	snapshot.assets = boundedPaletteAssets(data.Assets, &snapshot.report)
	snapshot.resultCount = len(snapshot.assets)
	if snapshot.resultCount == 0 {
		snapshot.noMatchText = "No matching assets"
		if snapshot.activeAssetsOnly {
			snapshot.noMatchText = "No active assets are available under the current filters."
		}
		if snapshot.report.CoverageIncomplete || snapshot.report.InvalidIdentity {
			snapshot.noMatchText = "No matches among inspected candidates; results may be incomplete."
		}
	}
	return snapshot
}

func CommandPalette(c *ui.Context, state *CommandPaletteState, data CommandPaletteData, actions CommandPaletteActions) {
	if state == nil {
		return
	}
	if !state.Open {
		state.optionsOpened = false
		state.inputFocused = false
		state.emission = paletteEmission{}
		return
	}

	queryAtRender := state.Query
	snapshot := preparePaletteSnapshot(state, data)
	ownerCurrentAtRender := paletteOwnerCurrent(data, actions)
	queryAtRenderBounded, queryTooLongAtRender := boundedPaletteInput(queryAtRender)
	contextAtRender := paletteActivationContext(state, data, queryAtRenderBounded, queryTooLongAtRender, snapshot)
	resultCountLabel := paletteResultCount(snapshot.resultCount)
	if snapshot.report.CoverageIncomplete || snapshot.report.InvalidIdentity {
		resultCountLabel = strings.TrimSuffix(resultCountLabel, " result")
		resultCountLabel = strings.TrimSuffix(resultCountLabel, " results") + " shown"
	}
	layoutRows := max(1, snapshot.resultCount)
	if !snapshot.assetMode && data.ShortcutsOnly {
		layoutRows += len(snapshot.commandGroups)
	}
	listHeight := min(float32(360), float32(min(layoutRows, 6))*56+8)
	statusRows := 0
	if snapshot.queryTooLong || snapshot.assetMode && snapshot.assetState != paletteAssetsReady {
		statusRows++
	}
	if snapshot.assetMode && snapshot.activeAssetsOnly {
		statusRows++
	}
	if snapshot.report.CoverageIncomplete {
		statusRows++
	}
	if snapshot.report.DetailsTruncated {
		statusRows++
	}
	if snapshot.report.InvalidIdentity {
		statusRows++
	}
	if snapshot.commandError != "" || snapshot.assetError != "" {
		statusRows++
	}
	if snapshot.report.DiagnosticTruncated {
		statusRows++
	}
	if snapshot.noMatchText != "" {
		statusRows++
	}
	if !ownerCurrentAtRender {
		statusRows++
	}
	panelHeight := min(float32(520), listHeight+160+float32(statusRows)*24)
	var chosenID string
	var hasChosen bool
	var dismissOnEscape bool
	var inputSubmitted, inputComposing, optionHighlighted bool
	var inputStillFocused bool
	var currentOptions []paletteEmittedOption
	var popupEmitted bool
	var liveContext paletteEmissionContext
	modal := ui.Modal(c, &state.Open, func() {
		theme := c.Theme()
		windowWidth, windowHeight := c.Size()
		panelWidth := min(float32(640), max(float32(0), windowWidth-80))
		panelHeight = min(panelHeight, max(float32(0), windowHeight-80))
		listHeight = min(listHeight, max(float32(0), panelHeight-160-float32(statusRows)*24))
		title := titleForPalette(snapshot.assetMode, data.ShortcutsOnly)
		description := "Search commands by name, description, category, or shortcut; type @ to check asset-search availability."
		if !data.AssetSearchUnavailable {
			description = "Search commands by name, description, category, or shortcut; type @ to search assets."
		}
		if snapshot.assetMode {
			description = "Search repository assets by filename, tag, or path."
			if snapshot.activeAssetsOnly {
				description = "Browse active assets already loaded for this workspace. Text search is unavailable."
			}
			if snapshot.assetState == paletteAssetsUnavailable {
				description = "Asset search is unavailable in this native window."
			}
		} else if data.ShortcutsOnly {
			description = "Search available keyboard shortcuts."
		}
		panel := ui.Column(c).Width(panelWidth).MaxWidth(panelWidth).MinHeight(panelHeight).Gap(10).Padding(16).
			Background(theme.Surface).Border(1, theme.Border).Label(title)
		panel.Children(func() {
			ui.Text(c, title).Role(ui.RoleHeading).Level(2).FontSize(17).FontWeight(650).TextColor(theme.Text)
			ui.Text(c, description).FontSize(12).TextColor(theme.TextMuted)

			combobox := ui.ComboboxBase(c, &state.Query)
			label, placeholder := "Search commands", "Commands · > commands · @ availability"
			if !data.AssetSearchUnavailable {
				placeholder = "Commands · > commands · @ assets"
			}
			if snapshot.assetMode {
				label = "Search repository assets"
				if snapshot.assetState == paletteAssetsUnavailable {
					placeholder = "Asset search unavailable"
				} else if snapshot.activeAssetsOnly {
					label = "Browse active assets"
					placeholder = "Choose an active asset"
				} else {
					placeholder = "Search assets by name, tag, or path"
				}
			} else if data.ShortcutsOnly {
				label, placeholder = "Search keyboard shortcuts", "Search shortcuts"
			}
			combobox.Input.FillWidth().Label(label).Placeholder(placeholder).AutoComplete(ui.AutoCompleteList).
				AutoFocus().Padding(10, 12).Background(theme.Background).Border(1, theme.Border)
			if state.restoreFocus {
				combobox.Input.Focus()
				state.restoreFocus = false
			}
			inputFocused := combobox.Input.Focused()
			inputSubmitted = combobox.Input.Submitted()
			inputComposing = combobox.Input.Composing()
			var keyboardChosenID string
			var keyboardHasChosen bool
			if inputFocused && !combobox.Open() {
				// A keyboard choice closes the combobox before Popup can emit this
				// frame's items. Preflight only that closed-popup case, reopen it,
				// then still read Chosen after Popup for the authoritative result.
				keyboardChosenID, keyboardHasChosen = combobox.Chosen()
				if keyboardHasChosen {
					combobox.SetOpen(true)
				}
			}
			wasFocused := state.inputFocused
			if !state.optionsOpened || (inputFocused && !wasFocused) {
				combobox.SetOpen(true)
				state.optionsOpened = true
			}
			state.inputFocused = inputFocused
			ownerCurrent := paletteOwnerCurrent(data, actions)
			if !ownerCurrent {
				paletteStatus(c, paletteOwnerNotice, theme)
			}

			if snapshot.queryTooLong {
				paletteStatus(c, "Search text exceeds the 256 UTF-16-unit limit. Shorten the query to see results.", theme)
			} else if snapshot.assetMode {
				switch snapshot.assetState {
				case paletteAssetsUnavailable:
					paletteStatus(c, "Asset search is unavailable in this native window.", theme)
				case paletteAssetsInvalidIdentity:
					paletteStatus(c, "Asset search results have an invalid or oversized request identity.", theme)
				case paletteAssetsInvalidQuery:
					paletteStatus(c, "Asset search results have an oversized provider query.", theme)
				case paletteAssetsLoading, paletteAssetsStale:
					paletteStatus(c, "Loading assets…", theme)
				}
				if snapshot.activeAssetsOnly {
					paletteStatus(c, "Showing active assets from the current workspace. Text search is unavailable.", theme)
				}
			}
			if snapshot.report.CoverageIncomplete {
				paletteStatus(c, paletteCoverageNotice, theme)
			}
			if snapshot.report.DetailsTruncated {
				paletteStatus(c, paletteDetailsNotice, theme)
			}
			if snapshot.report.InvalidIdentity {
				paletteStatus(c, paletteInvalidIdentityNotice, theme)
			}
			if snapshot.noMatchText != "" {
				paletteStatus(c, snapshot.noMatchText, theme)
			}

			popup := combobox.Popup(func(list ui.Element) {
				list.Width(max(float32(0), panelWidth-32)).Padding(0).Background(theme.Surface).Border(1, theme.Border)
				ui.Scroll(c).FillWidth().MaxHeight(listHeight).Padding(4).Gap(2).
					Label("Palette result viewport").Children(func() {
					switch {
					case snapshot.queryTooLong, snapshot.commandError != "", snapshot.assetError != "":
					case snapshot.assetMode && snapshot.assetState != paletteAssetsReady:
					case snapshot.assetMode:
						for _, result := range snapshot.assets {
							result := result
							id := assetOptionID(result.id)
							item := combobox.Item(id)
							currentOptions = append(currentOptions, paletteEmittedOption{ID: id, Enabled: ownerCurrent})
							item.FillWidth().Padding(9, 10).Label(result.label)
							item.Disabled(!ownerCurrent)
							if item.Highlighted() {
								optionHighlighted = true
								item.Background(theme.Selection)
							}
							item.Children(func() {
								ui.Column(c).FillWidth().MinWidth(0).Gap(3).Children(func() {
									ui.Text(c, result.name).FontSize(13).FontWeight(600).TextColor(theme.Text)
									ui.Text(c, result.path).FontSize(11).TextColor(theme.TextMuted)
									if result.tags != "" {
										ui.Text(c, result.tags).FontSize(10).TextColor(theme.TextMuted)
									}
								})
							})
						}
					case data.ShortcutsOnly:
						for _, group := range snapshot.commandGroups {
							ui.Text(c, group.Category).Role(ui.RoleHeading).Level(3).
								Padding(8, 10, 4, 10).FontSize(10).FontWeight(650).TextColor(theme.TextMuted)
							for _, result := range group.Results {
								renderCommandOption(c, combobox, result, &optionHighlighted, ownerCurrent, &currentOptions)
							}
						}
					default:
						for _, result := range snapshot.commands {
							renderCommandOption(c, combobox, result, &optionHighlighted, ownerCurrent, &currentOptions)
						}
					}
				})
			})
			popupEmitted = popup.Valid()

			if snapshot.commandError != "" {
				ui.Text(c, snapshot.commandError).Role(ui.RoleAlert).TextColor(c.Theme().Danger)
				if snapshot.report.DiagnosticTruncated {
					paletteStatus(c, paletteDiagnosticNotice, theme)
				}
				if actions.Retry != nil && ui.Button(c, "Retry commands").Clicked() {
					state.restoreFocus = true
					if paletteOwnerCurrent(data, actions) {
						actions.Retry()
					}
				}
			} else if snapshot.assetError != "" {
				ui.Text(c, snapshot.assetError).Role(ui.RoleAlert).TextColor(c.Theme().Danger)
				if snapshot.report.DiagnosticTruncated {
					paletteStatus(c, paletteDiagnosticNotice, theme)
				}
				if actions.RetryAssets != nil && ui.Button(c, "Retry assets").Clicked() {
					state.restoreFocus = true
					if paletteOwnerCurrent(data, actions) {
						actions.RetryAssets()
					}
				}
			} else if snapshot.report.DiagnosticTruncated {
				paletteStatus(c, paletteDiagnosticNotice, theme)
			}

			chosenID, hasChosen = combobox.Chosen()
			if !hasChosen && keyboardHasChosen {
				chosenID, hasChosen = keyboardChosenID, true
			}
			inputStillFocused = combobox.Input.Focused()
			liveQuery, liveQueryTooLong := boundedPaletteInput(state.Query)
			liveContext = paletteActivationContext(state, data, liveQuery, liveQueryTooLong, snapshot)
			liveContext.OwnerGeneration = 0
			if data.OwnerGenerationRequired && actions.CurrentOwnerGeneration != nil {
				liveContext.OwnerGeneration = actions.CurrentOwnerGeneration()
			}
			chosenOption, chosenOptionFound := findPaletteOption(currentOptions, chosenID)
			if hasChosen && inputStillFocused && state.Open &&
				(!paletteEmissionsAgree(state.emission, paletteEmission{Context: contextAtRender, Options: currentOptions, PopupEmitted: popupEmitted}) ||
					contextAtRender != liveContext || inputComposing || !ownerCurrent || !chosenOptionFound || !chosenOption.Enabled) {
				// A stale chosen value closes MyGo's popup. Reopen it, but keep the
				// raw choice marked so the transaction cannot turn it into fallback.
				combobox.SetOpen(true)
			}
			dismissOnEscape = wasFocused && inputFocused && !combobox.Open() && !hasChosen
			ui.Spacer(c).Grow(1)
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, resultCountLabel).Role(ui.RoleStatus).FontSize(10).TextColor(theme.TextMuted).Grow(1)
				if ui.Button(c, "Close").Clicked() {
					dismissCommandPalette(state, actions)
				}
			})
		})
	})
	modal.Label(titleForPalette(snapshot.assetMode, data.ShortcutsOnly))
	if modal.Dismissed() {
		state.Query = ""
		state.optionsOpened = false
		state.inputFocused = false
		if actions.Dismiss != nil {
			actions.Dismiss()
		}
	}
	if dismissOnEscape {
		dismissCommandPalette(state, actions)
	}
	decision := decidePaletteActivation(paletteActivationInput{
		Previous: state.emission, Current: paletteEmission{
			Context: contextAtRender, Options: currentOptions, PopupEmitted: popupEmitted,
		}, LiveContext: liveContext,
		Open: state.Open, Focused: inputStillFocused, Composing: inputComposing,
		ChosenID: chosenID, HasChosen: hasChosen, Submitted: inputSubmitted,
		OptionHighlighted: optionHighlighted,
	})
	// Keep the previous emission immutable through the activation decision. The
	// bounded current emission becomes the next frame's baseline only afterward.
	if state.Open {
		state.emission = paletteEmission{
			Context:      contextAtRender,
			Options:      slices.Clone(currentOptions),
			PopupEmitted: popupEmitted,
		}
	} else {
		state.emission = paletteEmission{}
	}
	if !decision.Activate {
		return
	}
	if decision.Asset {
		for _, asset := range snapshot.assets {
			if asset.id == decision.ID {
				dismissCommandPalette(state, actions)
				if !paletteOwnerCurrent(data, actions) {
					return
				}
				if actions.ChooseAsset != nil {
					actions.ChooseAsset(data.Assets[asset.index])
				}
				return
			}
		}
		return
	}
	for _, action := range snapshot.commands {
		if action.id == decision.ID && action.enabled {
			dismissCommandPalette(state, actions)
			if !paletteOwnerCurrent(data, actions) {
				return
			}
			if actions.Run != nil {
				actions.Run(data.Actions[action.actionIndex])
			}
			return
		}
	}
}

func paletteStatus(c *ui.Context, text string, theme *ui.Theme) {
	ui.Text(c, text).Role(ui.RoleStatus).Padding(4, 0).TextColor(theme.TextMuted)
}

func paletteOwnerCurrent(data CommandPaletteData, actions CommandPaletteActions) bool {
	if !data.OwnerGenerationRequired {
		return true
	}
	return data.OwnerGeneration != 0 && actions.CurrentOwnerGeneration != nil &&
		actions.CurrentOwnerGeneration() == data.OwnerGeneration
}

func titleForPalette(assetMode, shortcutsOnly bool) string {
	if assetMode {
		return "Repository assets"
	}
	if shortcutsOnly {
		return "Keyboard shortcuts"
	}
	return "Command palette"
}
