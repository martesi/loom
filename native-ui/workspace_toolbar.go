package nativeui

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"loom/internal/repoapp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type workspaceToolbarMode string

const (
	workspaceToolbarView     workspaceToolbarMode = "view"
	workspaceToolbarEdit     workspaceToolbarMode = "edit"
	repositoryMenuLabelLimit                      = 128
)

// WorkspaceToolbarData is the read-only state shown by the native toolbar.
// The parent owns all state and applies any requested changes.
type WorkspaceToolbarData struct {
	Repository    repoapp.Repository
	Repositories  []repoapp.Repository
	ShortcutHints map[string]string
	Mode          string
	Ready         bool
	FocusCanvas   bool
	AssetsOpen    bool
	InspectorOpen bool
	Compact       bool
}

// WorkspaceToolbarActions routes user intent to the parent. A nil callback
// makes its control unavailable and disabled.
type WorkspaceToolbarActions struct {
	ChangeMode             func(string)
	OpenCommandPalette     func()
	ToggleAssets           func()
	ToggleInspector        func()
	OpenSettings           func()
	RepositoryActionsFocus *ui.Element
	OpenPromptLibrary      func()
	ImportMedia            func()
	ImportMediaAvailable   func() bool
	ToggleFocusCanvas      func()
	SelectRepository       func(string)
	ReadRepositories       func() []repoapp.Repository
	RepositoryMenuOpen     *ui.Signal[bool]
	RepoSwitcherOpen       *bool
	RepoSwitcherFocus      *ui.Element
	RefreshRepoSwitcher    func()
	RepoWindowIsOpen       func(string) bool
}

// WorkspaceToolbar renders the canvas toolbar using injected state and
// callbacks only. It does not access Desktop, navigation, configuration, or
// storage. The parent supplies recent repositories, window state, and
// shortcut hints. The toolbar asks it to refresh when the switcher opens.
func WorkspaceToolbar(data WorkspaceToolbarData, actions WorkspaceToolbarActions) func() {
	return func() {
		c := ui.Current()
		theme := c.Theme()
		size := c.Size().Get()
		width, height := size.Width, size.Height
		if data.FocusCanvas {
			top := max(float32(0), height/2-16)
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(top)).Role(ui.RoleToolbar).Label("Canvas workspace controls").Children(func() {
				button := toolbarButton("Exit Focus Canvas", "Leave Focus Canvas mode", data.ShortcutHints["toggle-focus-canvas"], theme, actions.ToggleFocusCanvas != nil)
				button.OnClick(func() {
					if actions.ToggleFocusCanvas != nil {
						actions.ToggleFocusCanvas()
					}
				})
			})
			return
		}

		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(6), s.Background(s.Palette.Surface)).
			Role(ui.RoleToolbar).Label("Canvas workspace controls").Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(data.Repository.Name).Style(s.FontSize(14), s.FontWeight(650), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
					ui.Text(data.Repository.Path).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).TruncateMiddle()
				})
				switchRepository(data, actions, theme)
				repositoryActions(actions, theme)
			})

			if width < 520 {
				ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					modeControls(data, actions, theme)
					commandPaletteControl(data, actions, theme)
					assetsControl(data, actions, theme)
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					inspectorControl(data, actions, theme)
					focusControl(actions, theme)
				})
				return
			}

			ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
				modeControls(data, actions, theme)
				commandPaletteControl(data, actions, theme)
				assetsControl(data, actions, theme)
				inspectorControl(data, actions, theme)
				focusControl(actions, theme)
			})
		})
	}
}

func modeControls(data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	ui.Row().Role(ui.RoleGroup).Label("Canvas mode").Style(s.Gap(4)).Children(func() {
		modeButton("View", workspaceToolbarView, data, actions, theme)
		modeButton("Edit", workspaceToolbarEdit, data, actions, theme)
	})
}

func modeButton(label string, mode workspaceToolbarMode, data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	button := toolbarButton(label, label+" mode", "", theme, data.Ready && actions.ChangeMode != nil).
		Role(ui.RoleToggleButton).Checked(data.Mode == string(mode))
	if data.Mode == string(mode) {
		button.Style(s.Background(theme.Accent))
	}
	button.OnClick(func() {
		if data.Ready && actions.ChangeMode != nil {
			actions.ChangeMode(string(mode))
		}
	})
}

func commandPaletteControl(data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	if !extendedWorkspace {
		return
	}
	button := toolbarButton("Show commands", "Open the command palette", data.ShortcutHints["show-commands"], theme, actions.OpenCommandPalette != nil)
	button.OnClick(func() {
		if actions.OpenCommandPalette != nil {
			actions.OpenCommandPalette()
		}
	})
}

func assetsControl(data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	toggleControl("Assets", "Toggle Assets", data.ShortcutHints["toggle-assets"], data.AssetsOpen, actions.ToggleAssets, theme)
}

func inspectorControl(data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	if !extendedWorkspace {
		return
	}
	toggleControl("Inspector", "Toggle Inspector", data.ShortcutHints["toggle-inspector"], data.InspectorOpen, actions.ToggleInspector, theme)
}

func toggleControl(label, description, shortcut string, pressed bool, action func(), theme *ui.Theme) {
	button := toolbarButton(label, description, shortcut, theme, action != nil).
		Role(ui.RoleToggleButton).Checked(pressed)
	if pressed {
		button.Style(s.Background(theme.Accent))
	}
	button.OnClick(func() {
		if action != nil {
			action()
		}
	})
}

func repositoryActions(actions WorkspaceToolbarActions, theme *ui.Theme) {
	button := toolbarButton("Repository actions", "Open repository actions", "", theme,
		actions.OpenSettings != nil || actions.OpenPromptLibrary != nil || actions.ImportMedia != nil)
	if actions.RepositoryActionsFocus != nil {
		button.Ref(actions.RepositoryActionsFocus)
	}
	button.PopoverMenuButton(func(menu *ui.Menu) {
		menu.Item("Settings…").Disabled(actions.OpenSettings == nil).OnClick(actions.OpenSettings)
		if extendedWorkspace {
			menu.Item("Prompt library…").Disabled(actions.OpenPromptLibrary == nil).OnClick(actions.OpenPromptLibrary)
		}
		menu.Item("Import media").Disabled(actions.ImportMedia == nil ||
			actions.ImportMediaAvailable != nil && !actions.ImportMediaAvailable()).OnClick(actions.ImportMedia)
	})
}

func switchRepository(data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	c := ui.Current()
	repositories := func() []repoapp.Repository {
		if actions.ReadRepositories != nil {
			return actions.ReadRepositories()
		}
		return data.Repositories
	}
	canSwitch := func() bool {
		return actions.RefreshRepoSwitcher != nil || actions.SelectRepository != nil && slices.ContainsFunc(repositories(), func(repo repoapp.Repository) bool {
			return repo.Path != "" && repo.Path != data.Repository.Path
		})
	}
	var button ui.Element
	if data.Compact {
		width := c.Size().Get().Width
		button = ui.ButtonBase().Key("canvas-repository-switcher").Label("Switch repository").
			Tooltip(data.Repository.Path).Style(s.Width(min(208, width*.34)), s.Height(32), s.Padding(0, 12), s.Radius(16), s.BorderWidth(1), s.BorderColor(theme.Border))
		button.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(repositoryDisplayName(data.Repository)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12))
				ui.Box().Style(s.Width(12), s.Height(12)).Draw(func(p *ui.Painter, b ui.Rect) { p.Icon(chevronDownIcon, b, theme.TextMuted) })
			})
		})
	} else {
		button = toolbarButton("Switch repository", "Switch to another repository", "", theme, true)
	}
	button.Disabled(func() bool { return !canSwitch() })
	if actions.RepoSwitcherFocus != nil {
		button.Ref(actions.RepoSwitcherFocus)
	}
	open := actions.RepositoryMenuOpen
	if state := actions.RepoSwitcherOpen; open == nil && state != nil {
		open = ui.NewSignal(*state)
		ui.Watch(open.Get, func(show, _ bool) {
			*state = show
			if show && actions.RefreshRepoSwitcher != nil {
				actions.RefreshRepoSwitcher()
			}
		})
	}
	if open == nil {
		open = ui.NewSignal(false)
	}
	// MenuBase skips the non-actionable Current and path rows on all platforms.
	menu := button.MenuBase(open)
	menu.Popup(func(panel ui.Element) {
		panel.Style(s.Width(func() float32 { return min(400, c.Size().Get().Width-16) }),
			s.MaxHeight(func() float32 { return max(80, min(288, c.Size().Get().Height-44)) }),
			s.Padding(4), s.Radius(8), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, .16)}))
		row := func(label, trailing string, disabled bool) ui.Element {
			item := menu.Item().Label(label).Description(trailing).Disabled(disabled).
				Style(s.Width(s.Fill), s.MinHeight(24), s.Padding(4, 8), s.Radius(5))
			item.Style(s.Focused(s.Background(s.Palette.Accent)))
			textColor := func(muted bool) func() s.Color {
				return func() s.Color {
					if item.Focused() {
						return s.Palette.AccentText
					}
					if disabled || muted {
						return s.Palette.TextMuted
					}
					return s.Palette.Text
				}
			}
			return item.Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(13), s.TextColor(textColor(false)))
					if trailing != "" {
						ui.Text(trailing).Style(s.NoShrink(true), s.FontSize(11), s.TextColor(textColor(true)))
					}
				})
			})
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			row(truncateRepositoryLabel(repositoryDisplayName(data.Repository), repositoryMenuLabelLimit), "Current", true)
			ui.Divider()
			type repositoryChoice struct{ path, label, trailing string }
			ui.For(func() []repositoryChoice {
				choices := repositoryMenuChoices(data.Repository, repositories())
				labels := repositoryMenuLabels(data.Repository, choices)
				items := make([]repositoryChoice, len(choices))
				for i, repository := range choices {
					items[i] = repositoryChoice{path: repository.Path, label: labels[i]}
					if actions.RepoWindowIsOpen != nil && actions.RepoWindowIsOpen(repository.Path) {
						items[i].trailing = "Open"
					}
				}
				return items
			}, func(choice repositoryChoice) string { return choice.path }, func(choice repositoryChoice) {
				row(choice.label, choice.trailing, actions.SelectRepository == nil).OnClick(func() {
					if actions.SelectRepository != nil {
						actions.SelectRepository(choice.path)
					}
				})
			})
			if path := data.Repository.Path; path != "" {
				const hint = "Imports land at the repository root without placing them on the Canvas."
				ui.Divider()
				menu.Item().Label(path).Disabled(true).Tooltip(path).Description(hint).Style(s.Width(s.Fill), s.Padding(4, 8)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.Text(path).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.FontWeight(600), s.TextColor(theme.Text))
						ui.Text(hint).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(theme.TextMuted))
					})
				})
			}
		})
	})
}

// repositoryMenuChoices preserves saved order, excluding the current workspace,
// malformed paths and duplicate records for the same path.
func repositoryMenuChoices(current repoapp.Repository, repositories []repoapp.Repository) []repoapp.Repository {
	seen := map[string]struct{}{current.Path: {}}
	choices := make([]repoapp.Repository, 0, len(repositories))
	for _, repository := range repositories {
		if repository.Path == "" {
			continue
		}
		if _, exists := seen[repository.Path]; exists {
			continue
		}
		seen[repository.Path] = struct{}{}
		choices = append(choices, repository)
	}
	return choices
}

func repositoryMenuLabels(current repoapp.Repository, repositories []repoapp.Repository) []string {
	bases := make([]string, len(repositories))
	currentBase := truncateRepositoryLabel(repositoryDisplayName(current), repositoryMenuLabelLimit)
	counts := make(map[string]int, len(repositories)+1)
	counts[currentBase]++
	for i, repository := range repositories {
		bases[i] = truncateRepositoryLabel(repositoryDisplayName(repository), repositoryMenuLabelLimit)
		counts[bases[i]]++
	}

	labels := make([]string, len(repositories))
	used := make(map[string]bool, len(repositories))
	currentLabel := currentBase
	for i, repository := range repositories {
		label := bases[i]
		if counts[label] > 1 {
			pathHint := filepath.Base(filepath.Dir(filepath.Clean(repository.Path)))
			if pathHint == "." || pathHint == string(filepath.Separator) {
				pathHint = filepath.Base(filepath.Clean(repository.Path))
			}
			digest := sha256.Sum256([]byte(repository.Path))
			suffix := fmt.Sprintf(" — %s · %x", truncateRepositoryLabel(pathHint, 32), digest[:4])
			label = truncateRepositoryLabel(label, repositoryMenuLabelLimit-len([]rune(suffix))) + suffix
		}
		baseLabel := label
		for duplicate := 2; used[label] || label == currentLabel; duplicate++ {
			suffix := fmt.Sprintf(" · %d", duplicate)
			label = truncateRepositoryLabel(baseLabel, repositoryMenuLabelLimit-len([]rune(suffix))) + suffix
		}
		used[label] = true
		labels[i] = label
	}
	return labels
}

func repositoryDisplayName(repository repoapp.Repository) string {
	if repository.Name != "" {
		return repository.Name
	}
	return repository.Path
}

func truncateRepositoryLabel(label string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := make([]rune, 0, limit+1)
	for _, r := range strings.TrimSpace(label) {
		runes = append(runes, r)
		if len(runes) > limit {
			return string(runes[:limit-1]) + "…"
		}
	}
	return string(runes)
}

func focusControl(actions WorkspaceToolbarActions, theme *ui.Theme) {
	button := toolbarButton("Focus Canvas", "Toggle Focus Canvas mode", "", theme, actions.ToggleFocusCanvas != nil)
	button.OnClick(func() {
		if actions.ToggleFocusCanvas != nil {
			actions.ToggleFocusCanvas()
		}
	})
}

func toolbarButton(label, description, shortcut string, theme *ui.Theme, enabled bool) ui.Element {
	if shortcut != "" {
		description = fmt.Sprintf("%s · %s", description, shortcut)
	}
	button := ui.ButtonBase().Label(label).Tooltip(description).
		Style(s.Padding(6, 9), s.Radius(6), s.Background(theme.Background), s.BorderWidth(1), s.BorderColor(theme.Border), s.TextColor(theme.Text)).Disabled(!enabled)
	button.Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.SingleLine(true))
	})
	return button
}
