package nativeui

import (
	"fmt"
	"strings"
	"unicode/utf16"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// LibraryPrompt is the display-only data required by the native prompt picker.
type LibraryPrompt struct {
	ID         int64
	Name       string
	Text       string
	Negative   string
	UsageCount int
}

// PromptLibraryData is supplied by the caller. Query and SelectedID are controlled
// values: callers must pass updated data after Search or Select runs, retain a
// selection hidden by search, and clear it when the prompt is no longer present.
// This view does not load, save, or retain either value. Native controls use
// framework-neutral callbacks only; the caller owns create-and-attach, saving,
// and stale-target policy.
type PromptLibraryData struct {
	Items           []LibraryPrompt
	Query           string
	SelectedID      int64
	Loading         bool
	Error           string
	AutoFocusSearch bool
}

type PromptLibraryActions struct {
	// Search and Select are required for an interactive picker. Their controls
	// are disabled when the callbacks are nil.
	Search func(string)
	Select func(int64)
	// Retry is enabled only when a retry callback is supplied.
	Retry func()
	// Close is shown as a keyboard-accessible button when supplied.
	Close func()
	// Use is optional and is shown only when the caller supports attach mode.
	Use func(int64)
	// Create is optional and opens the create form for the current attachment.
	Create func()
}

// PromptLibrary renders a searchable, selectable prompt collection from injected data.
func PromptLibrary(data PromptLibraryData, actions PromptLibraryActions) func() {
	return promptLibraryView(func() *PromptLibraryData { return &data }, actions)
}

func promptLibraryView(source func() *PromptLibraryData, actions PromptLibraryActions) func() {
	return func() {
		c := ui.Current()
		query := source().Query
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		size := c.Size().Get()
		width, height := size.Width, size.Height
		shortNarrow := width < 560 && height < 380
		renderContent := func(fill bool) {
			content := ui.Column().Style(s.Width(s.Fill))
			if fill {
				content = ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
			}
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			content.Style(s.Padding(20)).Style(s.Gap(12)).Style(s.Background(s.Palette.Background)).Children(func() {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text("Prompt library").Style(s.FontSize(18), s.FontWeight(650), s.TextColor(s.Palette.Text))
					ui.Text("Browse saved prompts for this repository.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep query in a *ui.Signal and pass it
				search := ui.NewSignal(query)
				input := ui.TextInput(search).Style(s.Width(s.Fill)).Label("Search prompts").Disabled(actions.Search == nil)
				if source().AutoFocusSearch {
					input.AutoFocus()
				}
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if actions.Search != nil {
					input.OnChange(func() { actions.Search(search.Get()) })
				}
				ui.DynamicOn(source, func(data *PromptLibraryData) {
					if data.Error != "" {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(data.Error).Role(ui.RoleAlert).Style(s.TextColor(s.Palette.Danger), s.Grow(1))
							// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
							ui.Button("Retry").Disabled(actions.Retry == nil).OnClick(func() {
								if actions.Retry != nil {
									actions.Retry()
								}
							})
						})
						return
					}
					if data.Loading {
						ui.Text("Loading prompts…").Style(s.TextColor(s.Palette.TextMuted))
						return
					}
					visible := filterLibraryPromptsLocale(data.Items, data.Query, c.Locale())
					if len(visible) == 0 {
						message := "No saved prompts yet."
						if data.Query != "" {
							message = "No prompts match your search."
						}
						ui.Text(message).Style(s.Padding(8), s.TextColor(s.Palette.TextMuted))
						return
					}
					detailTextWidth := max(float32(160), width-80)
					list := func() {
						ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								for _, prompt := range visible {
									prompt := prompt
									label := fmt.Sprintf("%s, %d uses", libraryPromptName(prompt), prompt.UsageCount)
									row := ui.ButtonBase().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(10)).Label(label).Disabled(actions.Select == nil).Children(func() {
										ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4)).Children(func() {
											ui.Text(libraryPromptName(prompt)).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(600), s.TextColor(s.Palette.Text))
											ui.Textf("%d uses", prompt.UsageCount).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
										})
									})
									if prompt.ID == data.SelectedID {
										// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
										row.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Accent))
									}
									// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
									row.OnClick(func() {
										if actions.Select != nil {
											actions.Select(prompt.ID)
										}
									})
								}
							})
						})
					}
					details := func() {
						container := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Background(s.Palette.Surface)).Label("Prompt details")
						container.Children(func() {
							selected, ok := findLibraryPrompt(visible, data.SelectedID)
							if !ok {
								ui.Text("Select a prompt to inspect it.").Style(s.Padding(16), s.TextColor(s.Palette.TextMuted))
								return
							}
							content := ui.ScrollView().Style(s.Width(s.Fill), s.MinHeight(0)).Label("Prompt content")
							if width < 560 {
								// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
								content.Style(s.Height(max(float32(60), min(float32(140), height-380))))
							} else {
								// TODO(mygo 1.0): .FillHeight is an attribute now: put s.Height(s.Fill) in the element's Style, given a signal or a function of the state
								// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
								content.Style(s.Grow(1)).Style(s.Height(s.Fill))
							}
							content.Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(16), s.Gap(10)).Children(func() {
									ui.Text(libraryPromptDetailName(selected)).Role(ui.RoleHeading).Level(3).
										Style(s.FontSize(16), s.FontWeight(650), s.TextColor(s.Palette.Text))
									ui.Text("Prompt").Style(s.FontWeight(600), s.TextColor(s.Palette.Text))
									// TODO(mygo 1.0): .MaxWidth(detailTextWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(selected.Text).Style(s.Width(s.Fill), s.MaxWidth(detailTextWidth), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									ui.Text("Negative prompt").Style(s.FontWeight(600), s.TextColor(s.Palette.Text))
									negative := selected.Negative
									if negative == "" {
										negative = "(None)"
									}
									// TODO(mygo 1.0): .MaxWidth(detailTextWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(negative).Style(s.Width(s.Fill), s.MaxWidth(detailTextWidth), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									ui.Textf("Used %d times", selected.UsageCount).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								})
							})
							if actions.Use != nil {
								ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16)).Children(func() {
									ui.Button("Use prompt").Label("Use prompt action").FocusRingColor(s.Palette.Text).OnFocus(func(focused bool) {
										if focused && shortNarrow {
											container.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.End})
										}
									}).OnClick(func() { actions.Use(selected.ID) })
								})
							}
						})
					}
					if width < 560 {
						listHeight := float32(180)
						if shortNarrow {
							listHeight = max(float32(64), min(float32(180), height*0.25))
						}
						if shortNarrow {
							ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
								ui.Box().Style(s.Height(listHeight), s.Width(s.Fill)).Children(list)
								ui.Box().Style(s.Height(190), s.Width(s.Fill)).Children(details)
							})
						} else {
							ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
								ui.Box().Style(s.Height(listHeight), s.Width(s.Fill)).Children(list)
								ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(details)
							})
						}
					} else {
						ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Gap(12)).Children(func() {
							ui.Box().Style(s.Width(260), s.Height(s.Fill)).Children(list)
							ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(details)
						})
					}
				})
			})
		}
		closeButton := func() {
			if actions.Close == nil && actions.Create == nil {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 20)).Children(func() {
				ui.Spacer().Style(s.Grow(1))
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				if actions.Create != nil {
					ui.Button("New prompt").OnClick(func() {
						actions.Create()
					})
				}
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				if actions.Close != nil {
					ui.Button("Close").Label("Close prompt library").OnClick(func() {
						actions.Close()
					})
				}
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if shortNarrow {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Label("Prompt library viewport").Children(func() { renderContent(false) })
				closeButton()
			})
		} else {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				renderContent(true)
				closeButton()
			})
		}
	}
}

func filterLibraryPrompts(items []LibraryPrompt, query string) []LibraryPrompt {
	return filterLibraryPromptsLocale(items, query, "")
}

func filterLibraryPromptsLocale(items []LibraryPrompt, query, locale string) []LibraryPrompt {
	tag := language.Und
	if locale != "" {
		if parsed, err := language.Parse(locale); err == nil {
			tag = parsed
		}
	}
	lower := cases.Lower(tag)
	query = lower.String(query)
	if query == "" {
		return items
	}
	filtered := make([]LibraryPrompt, 0, len(items))
	for _, item := range items {
		if strings.Contains(lower.String(item.Name), query) ||
			strings.Contains(lower.String(item.Text), query) ||
			strings.Contains(lower.String(item.Negative), query) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func libraryPromptName(prompt LibraryPrompt) string {
	if prompt.Name != "" {
		return prompt.Name
	}
	if prompt.Text != "" {
		text := utf16.Encode([]rune(prompt.Text))
		if len(text) > 80 {
			text = text[:80]
		}
		return string(utf16.Decode(text))
	}
	return "(Unnamed)"
}

func libraryPromptDetailName(prompt LibraryPrompt) string {
	if prompt.Name != "" {
		return prompt.Name
	}
	return "(Unnamed)"
}

func findLibraryPrompt(items []LibraryPrompt, id int64) (LibraryPrompt, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return LibraryPrompt{}, false
}
