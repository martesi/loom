package nativeui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func CommandPalette(state *CommandPaletteState, data CommandPaletteData, actions CommandPaletteActions) {
	commandPalette(state, func(query string) (CommandPaletteData, CommandPaletteActions) {
		state.Query = query
		return data, actions
	}, func(run func()) { run() })
}

func commandPalette(state *CommandPaletteState, supply func(string) (CommandPaletteData, CommandPaletteActions), run func(func())) {
	if state == nil || !state.Open {
		return
	}
	c := ui.Current()
	query := ui.NewSignal(state.Query)
	open := ui.NewSignal(true)
	type paletteCursor struct {
		generation uint64
		index      int
	}
	active := ui.NewSignal(paletteCursor{})
	changed := ui.NewSignal(0)
	var input *ui.TextInputElement
	var current paletteEmission
	var rows []ui.Element
	var liveData CommandPaletteData
	var liveActions CommandPaletteActions
	var snapshot paletteSnapshot
	var interacted, closedLocally bool
	var cursorGeneration uint64

	cursorIndex := func(cursor paletteCursor) int {
		if cursor.generation != cursorGeneration {
			return 0
		}
		return cursor.index
	}

	updateActive := func(index int) {
		active.Set(paletteCursor{generation: cursorGeneration, index: index})
		if snapshot.assetMode {
			state.assetNavigation.activeIndex = index
		} else {
			state.commandNavigation.index = index
		}
		if index >= 0 && index < len(rows) {
			input.ActiveDescendant(rows[index])
			rows[index].ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	}
	dismiss := func() {
		dismissCommandPalette(state, liveActions)
		closedLocally = true
		open.Set(false)
	}
	chooseOnUI := func(index int, focused bool) {
		if input.Composing() || !paletteOwnerCurrent(liveData, liveActions) ||
			index < 0 || index >= len(current.Options) {
			return
		}
		liveQuery, tooLong := boundedPaletteInput(query.Peek())
		liveContext := paletteActivationContext(state, liveData, liveQuery, tooLong, snapshot)
		if liveData.OwnerGenerationRequired && liveActions.CurrentOwnerGeneration != nil {
			liveContext.OwnerGeneration = liveActions.CurrentOwnerGeneration()
		}
		decision := decidePaletteActivation(paletteActivationInput{
			Previous: state.emission, Current: current, LiveContext: liveContext,
			Open: state.Open, Focused: focused, ChosenID: current.Options[index].ID, HasChosen: true,
		})
		if !decision.Activate {
			return
		}
		data, actions, selected := liveData, liveActions, snapshot
		dismiss()
		if !paletteOwnerCurrent(data, actions) {
			return
		}
		if decision.Asset {
			for _, asset := range selected.assets {
				if asset.id == decision.ID && actions.ChooseAsset != nil {
					actions.ChooseAsset(data.Assets[asset.index])
					return
				}
			}
			return
		}
		for _, action := range selected.commands {
			if action.id == decision.ID && action.enabled && actions.Run != nil {
				actions.Run(data.Actions[action.actionIndex])
				return
			}
		}
	}
	choose := func(index int, focused bool) { run(func() { chooseOnUI(index, focused) }) }
	ui.Watch(open.Get, func(value, _ bool) {
		if !value && !closedLocally {
			c.Post(func() { run(func() { dismissCommandPalette(state, liveActions) }) })
		}
	})
	ui.DialogBase(open, func(backdrop, dialog ui.Element) {
		background := func() s.Color { return paletteCardBackground(c.Theme()) }
		activeStyle := s.Dynamic(func() s.Attr {
			background := s.Background(paletteActiveBackground(c.Theme()))
			return s.Of(s.Focused(background), s.Checked(background))
		})
		width := func() float32 { return min(640, max(0, c.Size().Get().Width-24)) }
		top := func() float32 { return min(140, c.Size().Get().Height*.18) }
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .25)))
		dialog.Style(s.Position(s.Absolute), s.Left(func() float32 { return (c.Size().Get().Width - width()) / 2 }),
			s.Top(top), s.Width(width), s.MaxHeight(func() float32 { return min(620, c.Size().Get().Height*.75) }),
			s.Radius(12), s.Background(background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 15, Blur: 30, Color: s.RGBA(0, 0, 0, .25)}))
		dialog.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MinHeight(0), s.Gap(4)).Children(func() {
				assetMode := func() bool { return strings.HasPrefix(strings.TrimSpace(query.Get()), "@") }
				// The input shell is mounted once per palette opening. Results
				// subscribe in their Dynamic below, not during this initial read.
				data := ui.Untrack(func() CommandPaletteData {
					data, _ := supply(query.Peek())
					return data
				})
				dialog.Label(func() string { return titleForPalette(assetMode(), data.ShortcutsOnly) })
				ui.Row().Style(s.Width(s.Fill), s.Height(44), s.NoShrink(true), s.Gap(8), s.Align(s.Center),
					s.Padding(0, 14), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					ui.DynamicOn(func() string {
						q := strings.TrimSpace(query.Get())
						if strings.HasPrefix(q, "@") {
							return "@"
						}
						if strings.HasPrefix(q, ">") {
							return ">"
						}
						return ""
					}, func(prefix string) {
						switch prefix {
						case "@":
							ui.Text("@").Style(s.FontSize(14), s.FontWeight(650), s.TextColor(s.Palette.TextMuted)).AccessHidden(true)
						case ">":
							ui.Icon(paletteCommandIcon).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted)).AccessHidden(true)
						default:
							ui.Icon(paletteSearchIcon).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted)).AccessHidden(true)
						}
					})
					input = ui.TextInputBase(query)

					input.OnTextKey(func(event ui.TextKey) bool {
						if event.Mods != 0 {
							return false
						}
						switch event.Key {
						case ui.KeyUp, ui.KeyDown:
							if len(rows) == 0 {
								return true
							}
							step := 1
							if event.Key == ui.KeyUp {
								step = -1
							}
							interacted = true
							updateActive(max(0, min(len(rows)-1, cursorIndex(active.Peek())+step)))
						case ui.KeyEnter:
							if !liveData.ShortcutsOnly || interacted {
								choose(cursorIndex(active.Peek()), input.Focused())
							}
						case ui.KeyEscape:
							run(dismiss)
						default:
							return false
						}
						return true
					})
					input.AutoComplete(ui.AutoCompleteList).Placeholder(func() string {
						switch {
						case data.ShortcutsOnly:
							return "Search shortcuts"
						case assetMode() && data.AssetSearchUnavailable:
							return "Asset search unavailable"
						case assetMode() && data.ActiveAssetsOnly:
							return "Choose an active asset"
						case assetMode():
							return "Search assets by name, tag, or path"
						case data.AssetSearchUnavailable:
							return "Commands · > commands · @ availability"
						default:
							return "Commands · > commands · @ assets"
						}
					}).Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 4)).
						Label(func() string {
							if assetMode() {
								if data.ActiveAssetsOnly {
									return "Browse active assets"
								}
								return "Search repository assets"
							}
							if data.ShortcutsOnly {
								return "Search keyboard shortcuts"
							}
							return "Search commands"
						}).Role(ui.RoleComboBox).AutoFocus()
				})

				ui.Dynamic(func() {
					_ = changed.Get()
					queryAtRender := query.Get()
					liveData, liveActions = supply(queryAtRender)
					data, actions := liveData, liveActions
					snapshot = preparePaletteSnapshot(state, data)
					syncPaletteAssetNavigation(state, data, snapshot)
					state.resultViewport.sync(queryAtRender, snapshot.assetMode)
					bounded, tooLong := boundedPaletteInput(queryAtRender)
					context := paletteActivationContext(state, data, bounded, tooLong, snapshot)
					owner := paletteOwnerCurrent(data, actions)
					if current.Context != context {
						// A cursor belongs to the results it was moved in.
						// New results start at the first row without a render-time write.
						cursorGeneration++
						interacted = false
					}
					rows = nil
					current = paletteEmission{Context: context, PopupEmitted: true}
					renderPaletteResultHeader(snapshot, data)
					renderPaletteNotices(snapshot, data, owner)
					layout := paletteResultLayoutFor(snapshot, data, owner)
					list := ui.ScrollView().Style(s.Width(s.Fill), s.Shrink(1), s.MinHeight(0), s.Padding(6),
						s.MaxHeight(layout.listHeight)).Label("Palette result viewport").
						TrackScroll(state.resultViewport.scroll)
					list.Children(func() {
						options := ui.Column().Style(s.Width(s.Fill)).Role(ui.RoleListBox).Label("Palette results")
						state.resultList = options
						input.Controls(options).Expanded(true)
						options.Children(func() {
							register := func(item ui.Element) {
								index := len(rows)
								rows = append(rows, item)
								item.Style(activeStyle).
									Checked(func() bool { return cursorIndex(active.Get()) == index }).
									FocusRing(true).FocusRingOffset(-1).
									OnPointerMove(func(_, _ float32) {
										if current.Options[index].Enabled && paletteOwnerCurrent(data, actions) {
											interacted = true
											updateActive(index)
										}
									}).
									OnKey(func(event ui.KeyEvent) bool {
										if event.Mods != 0 || (event.Key != ui.KeyUp && event.Key != ui.KeyDown) {
											return false
										}
										step := 1
										if event.Key == ui.KeyUp {
											step = -1
										}
										for i := index + step; i >= 0 && i < len(rows); i += step {
											if current.Options[i].Enabled {
												updateActive(i)
												rows[i].Focus()
												break
											}
										}
										return true
									}).OnClick(func() { choose(index, item.Focused() || input.Focused()) })
							}
							renderCommand := func(result paletteResult) {
								register(renderCommandOption(result, paletteQuery(bounded), data.ShortcutsOnly, owner, &current.Options))
							}
							switch {
							case snapshot.queryTooLong, snapshot.commandError != "", snapshot.assetError != "":
							case snapshot.assetMode && snapshot.assetState != paletteAssetsReady:
							case snapshot.noMatchText != "":
								ui.Column().Style(s.Width(s.Fill), s.Height(layout.listHeight), s.Justify(s.Center), s.Align(s.Center)).
									Children(func() {
										ui.Text(snapshot.noMatchText).Role(ui.RoleStatus).
											Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
									})
							case snapshot.assetMode:
								for _, result := range snapshot.assets {
									id := assetOptionID(result.id)
									current.Options = append(current.Options, paletteEmittedOption{ID: id, Enabled: owner})
									register(renderPaletteAssetOption(id, result, owner))
								}
							case data.ShortcutsOnly:
								for _, group := range snapshot.commandGroups {
									ui.Text(group.Category).Role(ui.RoleHeading).Level(3).
										Style(s.Padding(8, 10, 4, 10), s.FontSize(10), s.FontWeight(650), s.TextColor(s.Palette.TextMuted))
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
					if len(rows) > 0 {
						index := min(cursorIndex(active.Peek()), len(rows)-1)
						input.ActiveDescendant(rows[index])
					}
					// Only options that finished mounting are eligible for activation.
					state.emission = paletteEmission{Context: current.Context, Options: slices.Clone(current.Options), PopupEmitted: true}
					retry := func(action func()) func() {
						return func() {
							input.Focus()
							if action != nil && paletteOwnerCurrent(data, actions) {
								action()
								changed.Update(func(n int) int { return n + 1 })
							}
						}
					}
					renderPaletteErrors(snapshot, actions, retry)
				})
				paletteKeyboardFooter(data.ShortcutsOnly)
			})
		})
	})
}

func renderPaletteResultHeader(snapshot paletteSnapshot, data CommandPaletteData) {
	section := "Commands"
	if snapshot.assetMode {
		section = "Repository assets"
	} else if data.ShortcutsOnly {
		section = "Keyboard shortcuts"
	}
	count := paletteResultCount(snapshot.resultCount)
	if snapshot.report.CoverageIncomplete || snapshot.report.InvalidIdentity {
		count = strings.TrimSuffix(strings.TrimSuffix(count, " result"), " results") + " shown"
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16), s.Justify(s.SpaceBetween), s.NoShrink(true)).Children(func() {
		ui.Text(section).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Text(count).Role(ui.RoleStatus).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}

func renderPaletteNotices(snapshot paletteSnapshot, data CommandPaletteData, owner bool) {
	if !owner {
		paletteStatus(paletteOwnerNotice)
	}
	if snapshot.queryTooLong {
		paletteStatus("Search text exceeds the 256 UTF-16-unit limit. Shorten the query to see results.")
	} else if snapshot.assetMode {
		switch snapshot.assetState {
		case paletteAssetsUnavailable:
			paletteStatus("Asset search is unavailable in this native window.")
		case paletteAssetsInvalidIdentity:
			paletteStatus("Asset search results have an invalid or oversized request identity.")
		case paletteAssetsInvalidQuery:
			paletteStatus("Asset search results have an oversized provider query.")
		case paletteAssetsLoading, paletteAssetsStale:
			paletteStatus("Loading assets…")
		}
		if snapshot.activeAssetsOnly {
			paletteStatus("Showing active assets from the current workspace. Text search is unavailable.")
		}
	}
	if snapshot.report.CoverageIncomplete {
		paletteStatus(paletteCoverageNotice)
	}
	if snapshot.report.DetailsTruncated {
		paletteStatus(paletteDetailsNotice)
	}
	if snapshot.report.InvalidIdentity {
		paletteStatus(paletteInvalidIdentityNotice)
	}
	if data.Notice != "" {
		paletteStatus(data.Notice)
	}
	if snapshot.assetMode && data.AssetResultTotal > len(snapshot.assets) {
		paletteStatus(fmt.Sprintf("Showing top %d of %d results.", len(snapshot.assets), data.AssetResultTotal))
	}
}

func renderPaletteErrors(snapshot paletteSnapshot, actions CommandPaletteActions, retry func(func()) func()) {
	if snapshot.commandError != "" {
		ui.Text(snapshot.commandError).Role(ui.RoleAlert).Style(s.TextColor(s.Palette.Danger))
	} else if snapshot.assetError != "" {
		ui.Text(snapshot.assetError).Role(ui.RoleAlert).Style(s.TextColor(s.Palette.Danger))
	}
	if snapshot.report.DiagnosticTruncated {
		paletteStatus(paletteDiagnosticNotice)
	}
	if snapshot.commandError != "" && actions.Retry != nil {
		ui.Button("Retry commands").OnClick(retry(actions.Retry))
	} else if snapshot.assetError != "" && actions.RetryAssets != nil {
		ui.Button("Retry assets").OnClick(retry(actions.RetryAssets))
	}
}

func renderPaletteAssetOption(id string, result paletteAssetResult, enabled bool) ui.Element {
	return ui.ButtonBase().Key(id).Role(ui.RoleOption).Label(result.label).Disabled(!enabled).
		Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(result.name).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true))
				ui.Text(result.path).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				if result.tags != "" {
					ui.Text(result.tags).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
			ui.Text("ASSET").Style(s.FontSize(10), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
	})
}
