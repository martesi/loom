package nativeui

import (
	"fmt"
	"strings"
	"unicode/utf16"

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
func PromptLibrary(data PromptLibraryData, actions PromptLibraryActions) func(*ui.Context) {
	return func(c *ui.Context) {
		theme := c.Theme()
		query := data.Query
		width, height := c.Size()
		shortNarrow := width < 560 && height < 380
		renderContent := func(fill bool) {
			content := ui.Column(c).FillWidth()
			if fill {
				content = ui.Column(c).Fill()
			}
			content.Padding(20).Gap(12).Background(theme.Background).Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, "Prompt library").FontSize(18).FontWeight(650).TextColor(theme.Text)
					ui.Text(c, "Browse saved prompts for this repository.").FontSize(12).TextColor(theme.TextMuted)
				})
				input := ui.TextInput(c, &query).FillWidth().Label("Search prompts").Disabled(actions.Search == nil)
				if data.AutoFocusSearch {
					input.AutoFocus()
				}
				if input.Changed() && actions.Search != nil {
					actions.Search(query)
				}
				if data.Error != "" {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, data.Error).Role(ui.RoleAlert).TextColor(theme.Danger).Grow(1)
						if ui.Button(c, "Retry").Disabled(actions.Retry == nil).Clicked() && actions.Retry != nil {
							actions.Retry()
						}
					})
					return
				}
				if data.Loading {
					ui.Text(c, "Loading prompts…").TextColor(theme.TextMuted)
					return
				}
				visible := filterLibraryPromptsLocale(data.Items, data.Query, c.Locale())
				if len(visible) == 0 {
					message := "No saved prompts yet."
					if data.Query != "" {
						message = "No prompts match your search."
					}
					ui.Text(c, message).Padding(8).TextColor(theme.TextMuted)
					return
				}
				detailTextWidth := max(float32(160), width-80)
				list := func() {
					ui.Scroll(c).FillWidth().FillHeight().Children(func() {
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							for _, prompt := range visible {
								prompt := prompt
								label := fmt.Sprintf("%s, %d uses", libraryPromptName(prompt), prompt.UsageCount)
								row := ui.ButtonBase(c).FillWidth().MinWidth(0).Padding(10).Label(label).Disabled(actions.Select == nil).Children(func() {
									ui.Column(c).FillWidth().MinWidth(0).Gap(4).Children(func() {
										ui.Text(c, libraryPromptName(prompt)).FillWidth().SingleLine().Ellipsis("…").FontWeight(600).TextColor(theme.Text)
										ui.Text(c, fmt.Sprintf("%d uses", prompt.UsageCount)).FontSize(11).TextColor(theme.TextMuted)
									})
								})
								if prompt.ID == data.SelectedID {
									row.Border(1, theme.Accent)
								}
								if row.Clicked() && actions.Select != nil {
									actions.Select(prompt.ID)
								}
							}
						})
					})
				}
				details := func() {
					ui.Column(c).Fill().MinWidth(0).Background(theme.Surface).Label("Prompt details").Children(func() {
						selected, ok := findLibraryPrompt(visible, data.SelectedID)
						if !ok {
							ui.Text(c, "Select a prompt to inspect it.").Padding(16).TextColor(theme.TextMuted)
							return
						}
						content := ui.Scroll(c).FillWidth().MinHeight(0).Label("Prompt content")
						if width < 560 {
							content.Height(max(float32(60), min(float32(140), height-380)))
						} else {
							content.Grow(1).FillHeight()
						}
						content.Children(func() {
							ui.Column(c).FillWidth().MinWidth(0).Padding(16).Gap(10).Children(func() {
								ui.Text(c, libraryPromptDetailName(selected)).Role(ui.RoleHeading).Level(3).
									FontSize(16).FontWeight(650).TextColor(theme.Text)
								ui.Text(c, "Prompt").FontWeight(600).TextColor(theme.Text)
								ui.Text(c, selected.Text).FillWidth().MaxWidth(detailTextWidth).FontSize(12).TextColor(theme.TextMuted)
								ui.Text(c, "Negative prompt").FontWeight(600).TextColor(theme.Text)
								negative := selected.Negative
								if negative == "" {
									negative = "(None)"
								}
								ui.Text(c, negative).FillWidth().MaxWidth(detailTextWidth).FontSize(12).TextColor(theme.TextMuted)
								ui.Text(c, fmt.Sprintf("Used %d times", selected.UsageCount)).FontSize(11).TextColor(theme.TextMuted)
							})
						})
						if actions.Use != nil {
							ui.Row(c).FillWidth().Padding(8, 16).Children(func() {
								if ui.Button(c, "Use prompt").Label("Use prompt action").FocusRingColor(theme.Text).Clicked() {
									actions.Use(selected.ID)
								}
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
						ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
							ui.Box(c).Height(listHeight).FillWidth().Children(list)
							ui.Box(c).Height(190).FillWidth().Children(details)
						})
					} else {
						ui.Column(c).Fill().MinWidth(0).Gap(8).Children(func() {
							ui.Box(c).Height(listHeight).FillWidth().Children(list)
							ui.Box(c).Grow(1).FillWidth().MinHeight(0).Children(details)
						})
					}
				} else {
					ui.Row(c).Fill().MinWidth(0).Gap(12).Children(func() {
						ui.Box(c).Width(260).FillHeight().Children(list)
						ui.Box(c).Grow(1).MinWidth(0).FillHeight().Children(details)
					})
				}
			})
		}
		closeButton := func() {
			if actions.Close == nil && actions.Create == nil {
				return
			}
			ui.Row(c).FillWidth().Padding(8, 20).Children(func() {
				ui.Spacer(c).Grow(1)
				if actions.Create != nil && ui.Button(c, "New prompt").Clicked() {
					actions.Create()
				}
				if actions.Close != nil && ui.Button(c, "Close").Label("Close prompt library").Clicked() {
					actions.Close()
				}
			})
		}
		if shortNarrow {
			ui.Column(c).Fill().Children(func() {
				ui.Scroll(c).Fill().Label("Prompt library viewport").Children(func() { renderContent(false) })
				closeButton()
			})
		} else {
			ui.Column(c).Fill().Children(func() {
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
