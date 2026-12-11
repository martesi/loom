package nativeui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

func CommandPalette(c *ui.Context, state *CommandPaletteState, data CommandPaletteData, actions CommandPaletteActions) {
	if state == nil {
		return
	}
	if !state.Open {
		state.optionsOpened = false
		state.inputFocused = false
		state.emission = paletteEmission{}
		state.assetNavigation = paletteAssetNavigation{}
		state.commandNavigation = paletteCommandNavigation{}
		state.resultViewport.reset()
		state.rejectedChoiceID = ""
		state.rejectedChoiceContext = paletteEmissionContext{}
		return
	}

	queryAtRender := state.Query
	snapshot := preparePaletteSnapshot(state, data)
	syncPaletteAssetNavigation(state, data, snapshot)
	state.resultViewport.sync(queryAtRender, snapshot.assetMode)
	assetSelectionChanged := snapshot.assetMode && snapshot.assetState == paletteAssetsReady && (!state.assetNavigation.hasRenderedIndex ||
		state.assetNavigation.lastRenderedIndex != state.assetNavigation.activeIndex)
	ownerCurrentAtRender := paletteOwnerCurrent(data, actions)
	queryAtRenderBounded, queryTooLongAtRender := boundedPaletteInput(queryAtRender)
	contextAtRender := paletteActivationContext(state, data, queryAtRenderBounded, queryTooLongAtRender, snapshot)
	commandNav := &state.commandNavigation
	if state.emission.Context != contextAtRender || snapshot.assetMode || !contextAtRender.Ready {
		*commandNav = paletteCommandNavigation{}
	}
	commandNav.index = min(commandNav.index, max(0, snapshot.resultCount-1))
	resultCountLabel := paletteResultCount(snapshot.resultCount)
	if snapshot.report.CoverageIncomplete || snapshot.report.InvalidIdentity {
		resultCountLabel = strings.TrimSuffix(resultCountLabel, " result")
		resultCountLabel = strings.TrimSuffix(resultCountLabel, " results") + " shown"
	}
	layout := paletteResultLayoutFor(snapshot, data, ownerCurrentAtRender)
	listHeight, panelHeight, statusRows := layout.listHeight, layout.panelHeight, layout.statusRows
	var chosenID string
	var hasChosen bool
	var dismissOnEscape bool
	var inputSubmitted, inputComposing, optionHighlighted bool
	var inputStillFocused, resultFocused bool
	var currentOptions []paletteEmittedOption
	var popupEmitted bool
	var liveContext paletteEmissionContext
	modal := ui.DialogBase(c, &state.Open, func(backdrop, dialog ui.Element) {
		theme := c.Theme()
		background := paletteCardBackground(theme)
		windowWidth, windowHeight := c.Size()
		panelWidth := min(float32(640), max(float32(0), windowWidth-24))
		panelTop := min(float32(140), windowHeight*.18)
		panelHeight = min(panelHeight, min(float32(620), windowHeight*.75))
		backdrop.Background(ui.RGBA(0, 0, 0, .25))
		dialog.Absolute().Left((windowWidth-panelWidth)/2).Top(panelTop).Width(panelWidth).
			MaxHeight(panelHeight).Radius(12).Background(background).Border(1, theme.Border).
			Shadow(0, 15, 30, 0, ui.RGBA(0, 0, 0, .25))
		listHeight = min(listHeight, max(float32(0), panelHeight-paletteChromeHeight-float32(statusRows)*24))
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
		dialog.Label(title).Description(description)
		panel := ui.Column(c).Width(panelWidth).MaxWidth(panelWidth).MinHeight(panelHeight).Gap(4)
		panel.Children(func() {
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
			var combobox ui.ComboboxParts
			ui.Row(c).FillWidth().Height(44).Shrink(0).Gap(8).AlignItems(ui.Center).Padding(0, 14).
				BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
				switch {
				case snapshot.assetMode:
					ui.Text(c, "@").FontSize(14).FontWeight(650).TextColor(theme.TextMuted).AccessHidden(true)
				case strings.HasPrefix(strings.TrimSpace(queryAtRender), ">"):
					ui.Icon(c, paletteCommandIcon).Size(16, 16).TextColor(theme.TextMuted).AccessHidden(true)
				default:
					ui.Icon(c, paletteSearchIcon).Size(16, 16).TextColor(theme.TextMuted).AccessHidden(true)
				}
				combobox = ui.ComboboxBase(c, &state.Query)
				combobox.Input.Grow(1).MinWidth(0).Label(label).Placeholder(placeholder).
					AutoComplete(ui.AutoCompleteList).AutoFocus().Padding(0, 4)
			})
			section := "Commands"
			if snapshot.assetMode {
				section = "Repository assets"
			} else if data.ShortcutsOnly {
				section = "Keyboard shortcuts"
			}
			sectionHeader := ui.Row(c).FillWidth().Padding(8, 16).Justify(ui.SpaceBetween).Shrink(0).Children(func() {
				ui.Text(c, section).FontSize(11).TextColor(theme.TextMuted)
				ui.Text(c, resultCountLabel).Role(ui.RoleStatus).FontSize(11).TextColor(theme.TextMuted)
			})
			if state.restoreFocus {
				combobox.Input.Focus()
				state.restoreFocus = false
			}
			// Read the key before the combobox moves its independent highlight.
			combobox.Input.ObserveInput(func(event ui.InputEvent) {
				if event.Kind == ui.InputKeyDown || event.Kind == ui.InputPointerDown {
					state.rejectedChoiceID = ""
					state.rejectedChoiceContext = paletteEmissionContext{}
				}
				if event.Kind != ui.InputKeyDown || event.Mods != 0 || inputComposing || !paletteOwnerCurrent(data, actions) {
					return
				}
				if !snapshot.assetMode {
					if contextAtRender.Ready {
						commandNav.key(event, snapshot.resultCount)
					}
					return
				}
				if snapshot.assetState != paletteAssetsReady {
					return
				}
				switch event.Key {
				case ui.KeyDown:
					movePaletteAssetNavigation(state, len(snapshot.assets), 1)
				case ui.KeyUp:
					movePaletteAssetNavigation(state, len(snapshot.assets), -1)
				case ui.KeyEnter:
					state.assetNavigation.pendingEnter = true
				}
			})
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
			resultHadFocus := state.resultList.FocusWithin(c)
			// The base combobox closes on blur; preserve options while a row has focus.
			if resultHadFocus && contextAtRender.Ready && ownerCurrent && snapshot.resultCount > 0 {
				combobox.SetOpen(true)
			} else if resultHadFocus {
				combobox.Input.Focus()
			}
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
			if data.Notice != "" {
				paletteStatus(c, data.Notice, theme)
			}
			if snapshot.assetMode && data.AssetResultTotal > len(snapshot.assets) {
				paletteStatus(c, fmt.Sprintf("Showing top %d of %d results.", len(snapshot.assets), data.AssetResultTotal), theme)
			}
			var activeAssetOption, activeCommandOption ui.Element
			var resultRows []ui.Element
			focusedRow := -1
			registerResult := func(item ui.Element, index int) bool {
				option := currentOptions[index]
				resultRows = append(resultRows, item)
				if !option.Enabled || !contextAtRender.Ready {
					return false
				}
				item.Focusable().FocusRing(true).FocusRingOffset(-1)
				if !item.Focused() {
					return false
				}
				focusedRow = index
				return true
			}
			renderCommand := func(result paletteResult) {
				index := len(currentOptions)
				item := renderCommandOption(c, combobox, result, paletteQuery(queryAtRenderBounded), data.ShortcutsOnly, ownerCurrent, &currentOptions)
				focused := registerResult(item, index)
				if focused {
					commandNav.index = index
					commandNav.interacted = true
				} else if ownerCurrent && !resultHadFocus {
					commandNav.pointAt(item, index)
				}
				active := focused || ownerCurrent && !resultHadFocus && index == commandNav.index
				item.Checked(active)
				if active {
					activeCommandOption = item
					item.Background(paletteActiveBackground(theme))
					if !commandNav.rendered || commandNav.renderedIndex != index {
						item.ScrollIntoView()
					}
				}
			}
			hasActiveAssetOption := false
			popup := combobox.Popup(func(list ui.Element) {
				list.Bind(&state.resultList)
				list.AttachTo(sectionHeader, ui.AnchorBottomStart, ui.AnchorTopStart).
					Width(panelWidth).Padding(0).Background(background)
				ui.Scroll(c).FillWidth().MaxHeight(listHeight).Padding(6).Gap(0).
					TrackScroll(&state.resultViewport.scroll).
					Label("Palette result viewport").Children(func() {
					switch {
					case snapshot.queryTooLong, snapshot.commandError != "", snapshot.assetError != "":
					case snapshot.assetMode && snapshot.assetState != paletteAssetsReady:
					case snapshot.noMatchText != "":
						ui.Column(c).FillWidth().Height(listHeight).Justify(ui.Center).AlignItems(ui.Center).
							Children(func() {
								ui.Text(c, snapshot.noMatchText).Role(ui.RoleStatus).FontSize(13).
									TextColor(theme.TextMuted).TextAlign(ui.Center).Wrap()
							})
					case snapshot.assetMode:
						for assetIndex, result := range snapshot.assets {
							result := result
							id := assetOptionID(result.id)
							item := combobox.Item(id)
							currentOptions = append(currentOptions, paletteEmittedOption{ID: id, Enabled: ownerCurrent})
							item.FillWidth().Padding(10, 12).Radius(6).Label(result.label)
							item.Disabled(!ownerCurrent)
							focused := registerResult(item, assetIndex)
							if snapshot.assetState == paletteAssetsReady {
								if focused {
									state.assetNavigation.activeIndex = assetIndex
								} else if !resultHadFocus {
									observePaletteAssetPointer(item, state, assetIndex, data, actions)
								}
								active := focused || !resultHadFocus && assetIndex == state.assetNavigation.activeIndex
								item.Checked(active)
								if active {
									activeAssetOption, hasActiveAssetOption = item, true
									item.Background(paletteActiveBackground(theme))
									if assetSelectionChanged {
										item.ScrollIntoView()
									}
								}
							} else if item.Highlighted() {
								optionHighlighted = true
								item.Background(paletteActiveBackground(theme))
							}
							item.Children(func() {
								ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
									ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
										ui.Text(c, result.name).FontSize(13).FontWeight(500).TextColor(theme.Text).SingleLine()
										ui.Text(c, result.path).FontSize(11).TextColor(theme.TextMuted).SingleLine()
										if result.tags != "" {
											ui.Text(c, result.tags).FontSize(10).TextColor(theme.TextMuted).SingleLine()
										}
									})
									ui.Text(c, "ASSET").FontSize(10).FontWeight(500).TextColor(theme.TextMuted).Shrink(0)
								})
							})
						}
					case data.ShortcutsOnly:
						for _, group := range snapshot.commandGroups {
							ui.Text(c, group.Category).Role(ui.RoleHeading).Level(3).
								Padding(8, 10, 4, 10).FontSize(10).FontWeight(650).TextColor(theme.TextMuted)
							for _, result := range group.Results {
								renderCommand(result)
							}
						}
					default:
						for _, result := range snapshot.commands {
							renderCommand(result)
						}
					}
				})
			})
			popupEmitted = popup.Valid()
			resultFocused = focusedRow >= 0
			if resultFocused && (state.emission.Context != contextAtRender || !slices.Equal(state.emission.Options, currentOptions)) {
				// A different result can reuse a list position. Return focus to
				// search instead of activating a replacement row selected by Tab.
				combobox.Input.Focus()
				resultFocused = false
			}
			if resultFocused {
				row := resultRows[focusedRow]
				delta := 0
				if row.Shortcut(0, ui.KeyUp) {
					delta = -1
				} else if row.Shortcut(0, ui.KeyDown) {
					delta = 1
				}
				if delta != 0 {
					for i := focusedRow + delta; i >= 0 && i < len(resultRows); i += delta {
						if currentOptions[i].Enabled {
							resultRows[i].Focus()
							break
						}
					}
				}
			}
			if snapshot.assetMode && snapshot.assetState == paletteAssetsReady && hasActiveAssetOption {
				combobox.Input.ActiveDescendant(activeAssetOption)
			} else if activeCommandOption.Valid() {
				combobox.Input.ActiveDescendant(activeCommandOption)
				commandNav.rendered, commandNav.renderedIndex = true, commandNav.index
			}
			if snapshot.assetMode && snapshot.assetState == paletteAssetsReady {
				state.assetNavigation.lastRenderedIndex = state.assetNavigation.activeIndex
				state.assetNavigation.hasRenderedIndex = true
			}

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
			commandEnter := commandNav.pendingEnter
			commandNav.pendingEnter = false
			if !snapshot.assetMode && commandEnter && (!data.ShortcutsOnly || commandNav.interacted) &&
				inputStillFocused && !inputComposing && commandNav.index < len(currentOptions) {
				chosenID, hasChosen = currentOptions[commandNav.index].ID, true
			}
			assetEnter := state.assetNavigation.pendingEnter
			state.assetNavigation.pendingEnter = false
			if snapshot.assetMode && snapshot.assetState == paletteAssetsReady && (assetEnter || inputSubmitted) && inputStillFocused && !inputComposing {
				index := state.assetNavigation.activeIndex
				if index >= 0 && index < len(snapshot.assets) {
					chosenID, hasChosen = assetOptionID(snapshot.assets[index].id), true
				}
			}
			liveQuery, liveQueryTooLong := boundedPaletteInput(state.Query)
			liveContext = paletteActivationContext(state, data, liveQuery, liveQueryTooLong, snapshot)
			liveContext.OwnerGeneration = 0
			if data.OwnerGenerationRequired && actions.CurrentOwnerGeneration != nil {
				liveContext.OwnerGeneration = actions.CurrentOwnerGeneration()
			}
			if state.rejectedChoiceID != "" && state.rejectedChoiceContext != contextAtRender {
				state.rejectedChoiceID = ""
				state.rejectedChoiceContext = paletteEmissionContext{}
			}
			if hasChosen && state.rejectedChoiceID != "" && chosenID == state.rejectedChoiceID {
				hasChosen = false
				optionHighlighted = true
			}
			chosenOption, chosenOptionFound := findPaletteOption(currentOptions, chosenID)
			if hasChosen && inputStillFocused && state.Open &&
				(!paletteEmissionsAgree(state.emission, paletteEmission{Context: contextAtRender, Options: currentOptions, PopupEmitted: popupEmitted}) ||
					contextAtRender != liveContext || inputComposing || !ownerCurrent || !chosenOptionFound || !chosenOption.Enabled) {
				// A stale chosen value closes MyGo's popup. Reopen it, but keep the
				// raw choice marked so the transaction cannot turn it into fallback.
				if commandEnter {
					commandNav.index, commandNav.interacted = 0, false
				}
				state.rejectedChoiceID = chosenID
				state.rejectedChoiceContext = contextAtRender
				hasChosen = false
				optionHighlighted = true
				combobox.SetOpen(true)
			}
			dismissOnEscape = wasFocused && inputFocused && !combobox.Open() && !hasChosen
			ui.Spacer(c).Grow(1)
			paletteKeyboardFooter(c, data.ShortcutsOnly)
		})
	})
	modal.Label(titleForPalette(snapshot.assetMode, data.ShortcutsOnly))
	if modal.Dismissed() {
		state.Query = ""
		state.resultViewport.reset()
		state.optionsOpened = false
		state.inputFocused = false
		state.rejectedChoiceID = ""
		state.rejectedChoiceContext = paletteEmissionContext{}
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
		Open: state.Open, Focused: inputStillFocused || resultFocused, Composing: inputComposing,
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
