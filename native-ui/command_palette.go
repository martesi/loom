package nativeui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

const palettePartialResultsNotice = "Partial results: candidates or fields were omitted or clipped by palette limits (128 candidates, 16 aliases/shortcuts, 16 tags, 1,024 runes per field)."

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
}

// CommandPaletteData is the command and asset data to show. RecentIDs are
// ordered from most recent to least recent and are promoted only for commands.
// Assets must already be query-matched and ordered by the caller's search
// provider. The UI does not reproduce Wails MiniSearch or its panel/palette
// ordering policy; the host integration must adapt that provider. The owner
// must set non-empty repository and request IDs. Repository IDs must change
// when the active repository changes. Request IDs must be unique for every
// search request within a repository and must not be reused while old results
// can still arrive. The component rejects missing or mismatched IDs, query,
// and repository, but cannot detect reuse of an opaque ID by its owner.
// Provider integration and ID-generation behavior need host-level tests.
// AssetSearchUnavailable is an explicit opt-out for hosts without a provider.
// Its zero value preserves standalone callers that supply asset data.
type CommandPaletteData struct {
	Actions                []CommandAction
	Assets                 []PaletteAsset
	AssetRepositoryID      string
	AssetQuery             string
	AssetRequestID         string
	RecentIDs              []string
	Error                  string
	AssetsLoading          bool
	AssetsError            string
	ShortcutsOnly          bool
	AssetSearchUnavailable bool
}

// CommandPaletteActions contains side effects selected by the caller.
type CommandPaletteActions struct {
	Run         func(CommandAction)
	ChooseAsset func(PaletteAsset)
	Retry       func()
	RetryAssets func()
	Dismiss     func()
}

// CommandPalette renders a searchable command or asset dialog from injected data.
func CommandPalette(c *ui.Context, state *CommandPaletteState, data CommandPaletteData, actions CommandPaletteActions) {
	if state == nil {
		return
	}
	if !state.Open {
		state.optionsOpened = false
		state.inputFocused = false
		return
	}

	boundedQuery, queryTooLong := boundedPaletteInput(state.Query)
	assetMode, query := false, ""
	var commandResults []paletteResult
	var assetResults []PaletteAsset
	partialResults := false
	if !queryTooLong {
		assetMode = strings.HasPrefix(strings.TrimSpace(boundedQuery), "@")
		query = paletteQuery(boundedQuery)
		if assetMode {
			assetResults, partialResults = boundedPaletteAssets(data.Assets)
			_, resultQueryTooLong := boundedPaletteInput(data.AssetQuery)
			partialResults = partialResults || resultQueryTooLong || !paletteFieldWithinLimit(state.AssetRepositoryID) ||
				!paletteFieldWithinLimit(data.AssetRepositoryID) || !paletteFieldWithinLimit(state.AssetRequestID) ||
				!paletteFieldWithinLimit(data.AssetRequestID)
		} else {
			commandResults, partialResults = paletteResultsWithBudget(data.Actions, data.RecentIDs, query, data.ShortcutsOnly)
		}
	}
	assetResultsCurrent := !assetMode
	if assetMode {
		_, resultQueryTooLong := boundedPaletteInput(data.AssetQuery)
		assetResultsCurrent = !resultQueryTooLong && paletteFieldWithinLimit(state.AssetRepositoryID) &&
			paletteFieldWithinLimit(data.AssetRepositoryID) && paletteFieldWithinLimit(state.AssetRequestID) &&
			paletteFieldWithinLimit(data.AssetRequestID) && state.AssetRepositoryID != "" && data.AssetRepositoryID != "" &&
			data.AssetRepositoryID == state.AssetRepositoryID && state.AssetRequestID != "" &&
			data.AssetRequestID != "" && data.AssetQuery == query && data.AssetRequestID == state.AssetRequestID
	}
	shortcutGroups := groupPaletteResults(commandResults)
	resultCount := len(commandResults)
	if assetMode {
		resultCount = len(assetResults)
		if data.AssetSearchUnavailable || !assetResultsCurrent || data.AssetsLoading || data.AssetsError != "" {
			resultCount = 0
		}
	} else if data.Error != "" {
		resultCount = 0
	}
	if queryTooLong {
		resultCount = 0
	}
	resultCountLabel := paletteResultCount(resultCount)
	if !queryTooLong && assetMode && len(data.Assets) > commandPaletteMaxResults {
		resultCountLabel = "First 128 asset candidates · " + resultCountLabel
	} else if !queryTooLong && !assetMode && len(data.Actions) > commandPaletteMaxResults {
		resultCountLabel = "First 128 command candidates · " + resultCountLabel
	} else if !queryTooLong && !assetMode && len(data.RecentIDs) > commandPaletteMaxResults {
		resultCountLabel = "Recent order uses first 128 IDs · " + resultCountLabel
	}
	layoutRows := max(1, resultCount)
	if !assetMode && data.ShortcutsOnly {
		layoutRows += len(shortcutGroups)
	}
	listHeight := min(float32(360), float32(min(layoutRows, 6))*56+8)
	panelHeight := min(float32(520), listHeight+160)
	var chosenID string
	var hasChosen bool
	var dismissOnEscape bool
	modal := ui.Modal(c, &state.Open, func() {
		theme := c.Theme()
		windowWidth, windowHeight := c.Size()
		panelWidth := min(float32(640), max(float32(0), windowWidth-80))
		panelHeight = min(panelHeight, max(float32(0), windowHeight-80))
		listHeight = min(listHeight, max(float32(0), panelHeight-160))
		title := "Command palette"
		if assetMode {
			title = "Repository assets"
		} else if data.ShortcutsOnly {
			title = "Keyboard shortcuts"
		}
		description := "Search commands by name, description, category, or shortcut; type @ to check asset-search availability."
		if !data.AssetSearchUnavailable {
			description = "Search commands by name, description, category, or shortcut; type @ to search assets."
		}
		if assetMode {
			if !data.AssetSearchUnavailable {
				description = "Search repository assets by filename, tag, or path."
			} else {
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
			if assetMode {
				label = "Search repository assets"
				if !data.AssetSearchUnavailable {
					placeholder = "Search assets by name, tag, or path"
				} else {
					placeholder = "Asset search unavailable"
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
			wasFocused := state.inputFocused
			if !state.optionsOpened || (inputFocused && !wasFocused) {
				combobox.SetOpen(true)
				state.optionsOpened = true
			}
			state.inputFocused = inputFocused
			combobox.Popup(func(list ui.Element) {
				list.Width(max(float32(0), panelWidth-32)).Padding(0).Background(theme.Surface).Border(1, theme.Border)
				ui.Scroll(c).FillWidth().MaxHeight(listHeight).Padding(4).Gap(2).
					Label("Palette result viewport").Children(func() {
					if partialResults {
						ui.Text(c, palettePartialResultsNotice).Role(ui.RoleStatus).Padding(8, 10).TextColor(theme.TextMuted)
					}
					switch {
					case queryTooLong:
						ui.Text(c, "Search text exceeds the 256 UTF-16-unit limit. Shorten the query to see results.").Role(ui.RoleStatus).Padding(10).TextColor(theme.TextMuted)
					case assetMode && data.AssetSearchUnavailable:
						ui.Text(c, "Asset search is unavailable in this native window.").Role(ui.RoleStatus).Padding(10).TextColor(theme.TextMuted)
					case assetMode && (!assetResultsCurrent || data.AssetsLoading):
						ui.Text(c, "Loading assets…").Role(ui.RoleStatus).Padding(10).TextColor(theme.TextMuted)
					case assetMode && data.AssetsError != "" && assetResultsCurrent:
						ui.Text(c, "Asset search failed").Role(ui.RoleStatus).Padding(10).TextColor(theme.TextMuted)
					case !assetMode && data.Error != "":
						ui.Text(c, "Command search failed").Role(ui.RoleStatus).Padding(10).TextColor(theme.TextMuted)
					case assetMode && len(assetResults) == 0:
						ui.Text(c, "No matching assets").Padding(10).TextColor(theme.TextMuted)
					case !assetMode && len(commandResults) == 0:
						ui.Text(c, "No matching commands").Padding(10).TextColor(theme.TextMuted)
					case assetMode:
						for _, result := range assetResults {
							result := result
							item := combobox.Item(assetOptionID(result.ID)).FillWidth().Padding(9, 10).
								Label(paletteDisplayText(paletteDisplayText(result.FileName) + ", " + paletteDisplayText(result.FilePath)))
							if item.Highlighted() {
								item.Background(theme.Selection)
							}
							item.Children(func() {
								ui.Column(c).FillWidth().MinWidth(0).Gap(3).Children(func() {
									ui.Text(c, paletteDisplayText(result.FileName)).FontSize(13).FontWeight(600).TextColor(theme.Text)
									ui.Text(c, paletteDisplayText(result.FilePath)).FontSize(11).TextColor(theme.TextMuted)
									if len(result.Tags) > 0 {
										tags, _ := boundedPaletteTags(result.Tags)
										ui.Text(c, tags).FontSize(10).TextColor(theme.TextMuted)
									}
								})
							})
						}
					case data.ShortcutsOnly:
						for _, group := range shortcutGroups {
							ui.Text(c, group.Category).Role(ui.RoleHeading).Level(3).
								Padding(8, 10, 4, 10).FontSize(10).FontWeight(650).TextColor(theme.TextMuted)
							for _, result := range group.Results {
								renderCommandOption(c, combobox, result)
							}
						}
					default:
						for _, result := range commandResults {
							renderCommandOption(c, combobox, result)
						}
					}
				})
			})
			if assetMode && assetResultsCurrent && !data.AssetsLoading && data.AssetsError != "" {
				ui.Text(c, paletteDisplayText(data.AssetsError)).Role(ui.RoleAlert).TextColor(c.Theme().Danger)
				if actions.RetryAssets != nil && ui.Button(c, "Retry assets").Clicked() {
					state.restoreFocus = true
					actions.RetryAssets()
				}
			} else if !assetMode && data.Error != "" {
				ui.Text(c, paletteDisplayText(data.Error)).Role(ui.RoleAlert).TextColor(c.Theme().Danger)
				if actions.Retry != nil && ui.Button(c, "Retry commands").Clicked() {
					state.restoreFocus = true
					actions.Retry()
				}
			}
			chosenID, hasChosen = combobox.Chosen()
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
	modal.Label(titleForPalette(assetMode, data.ShortcutsOnly))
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
	if !hasChosen {
		return
	}
	if queryTooLong {
		return
	}
	if assetMode {
		if queryTooLong || data.AssetSearchUnavailable || !assetResultsCurrent || data.AssetsLoading || data.AssetsError != "" {
			return
		}
		id := strings.TrimPrefix(chosenID, "asset:")
		for _, asset := range assetResults {
			if asset.ID == id {
				dismissCommandPalette(state, actions)
				if actions.ChooseAsset != nil {
					actions.ChooseAsset(asset)
				}
				return
			}
		}
		return
	}
	id := strings.TrimPrefix(chosenID, "command:")
	for _, action := range commandResults {
		if action.ID == id && action.Enabled {
			dismissCommandPalette(state, actions)
			if actions.Run != nil {
				actions.Run(action.CommandAction)
			}
			return
		}
	}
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
