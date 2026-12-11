package nativeui

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"loom/internal/repoapp"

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
	RepositoryActionsFocus *ui.Handle
	OpenPromptLibrary      func()
	ImportMedia            func()
	ToggleFocusCanvas      func()
	SelectRepository       func(string)
	RepoSwitcherOpen       *bool
	RepoSwitcherFocus      *ui.Handle
	RefreshRepoSwitcher    func()
	RepoWindowIsOpen       func(string) bool
}

// WorkspaceToolbar renders the canvas toolbar using injected state and
// callbacks only. It does not access Desktop, navigation, configuration, or
// storage. The parent supplies recent repositories, window state, and
// shortcut hints. The toolbar asks it to refresh when the switcher opens.
func WorkspaceToolbar(data WorkspaceToolbarData, actions WorkspaceToolbarActions) func(*ui.Context) {
	return func(c *ui.Context) {
		theme := c.Theme()
		width, height := c.Size()
		if data.FocusCanvas {
			top := max(float32(0), height/2-16)
			ui.Box(c).Absolute().Left(0).Top(top).Role(ui.RoleToolbar).Label("Canvas workspace controls").Children(func() {
				button := toolbarButton(c, "Exit Focus Canvas", "Leave Focus Canvas mode", data.ShortcutHints["toggle-focus-canvas"], theme, actions.ToggleFocusCanvas != nil)
				if button.Clicked() && actions.ToggleFocusCanvas != nil {
					actions.ToggleFocusCanvas()
				}
			})
			return
		}

		ui.Column(c).FillWidth().Padding(8, 12).Gap(6).Background(theme.Surface).
			Role(ui.RoleToolbar).Label("Canvas workspace controls").Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, data.Repository.Name).FontSize(14).FontWeight(650).TextColor(theme.Text).SingleLine().Ellipsis("…")
					ui.Text(c, data.Repository.Path).FontSize(11).TextColor(theme.TextMuted).SingleLine().TruncateMiddle()
				})
				switchRepository(c, data, actions, theme)
				repositoryActions(c, actions, theme)
			})

			if width < 520 {
				ui.Row(c).FillWidth().Gap(4).Children(func() {
					modeControls(c, data, actions, theme)
					commandPaletteControl(c, data, actions, theme)
					assetsControl(c, data, actions, theme)
				})
				ui.Row(c).FillWidth().Gap(4).Children(func() {
					inspectorControl(c, data, actions, theme)
					focusControl(c, actions, theme)
				})
				return
			}

			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				modeControls(c, data, actions, theme)
				commandPaletteControl(c, data, actions, theme)
				assetsControl(c, data, actions, theme)
				inspectorControl(c, data, actions, theme)
				focusControl(c, actions, theme)
			})
		})
	}
}

func modeControls(c *ui.Context, data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	ui.Row(c).Role(ui.RoleGroup).Label("Canvas mode").Gap(4).Children(func() {
		modeButton(c, "View", workspaceToolbarView, data, actions, theme)
		modeButton(c, "Edit", workspaceToolbarEdit, data, actions, theme)
	})
}

func modeButton(c *ui.Context, label string, mode workspaceToolbarMode, data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	button := toolbarButton(c, label, label+" mode", "", theme, data.Ready && actions.ChangeMode != nil).
		Role(ui.RoleToggleButton).Checked(data.Mode == string(mode))
	if data.Mode == string(mode) {
		button.Background(theme.Accent)
	}
	if button.Clicked() && data.Ready && actions.ChangeMode != nil {
		actions.ChangeMode(string(mode))
	}
}

func commandPaletteControl(c *ui.Context, data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	button := toolbarButton(c, "Show commands", "Open the command palette", data.ShortcutHints["show-commands"], theme, actions.OpenCommandPalette != nil)
	if button.Clicked() && actions.OpenCommandPalette != nil {
		actions.OpenCommandPalette()
	}
}

func assetsControl(c *ui.Context, data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	toggleControl(c, "Assets", "Toggle Assets", data.ShortcutHints["toggle-assets"], data.AssetsOpen, actions.ToggleAssets, theme)
}

func inspectorControl(c *ui.Context, data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	toggleControl(c, "Inspector", "Toggle Inspector", data.ShortcutHints["toggle-inspector"], data.InspectorOpen, actions.ToggleInspector, theme)
}

func toggleControl(c *ui.Context, label, description, shortcut string, pressed bool, action func(), theme *ui.Theme) {
	button := toolbarButton(c, label, description, shortcut, theme, action != nil).
		Role(ui.RoleToggleButton).Checked(pressed)
	if pressed {
		button.Background(theme.Accent)
	}
	if button.Clicked() && action != nil {
		action()
	}
}

func repositoryActions(c *ui.Context, actions WorkspaceToolbarActions, theme *ui.Theme) {
	button := toolbarButton(c, "Repository actions", "Open repository actions", "", theme,
		actions.OpenSettings != nil || actions.OpenPromptLibrary != nil || actions.ImportMedia != nil).
		Bind(actions.RepositoryActionsFocus)
	button.PopoverMenuButton(func(menu *ui.Menu) {
		if menu.Item("Settings…").Disabled(actions.OpenSettings == nil).Chosen() && actions.OpenSettings != nil {
			actions.OpenSettings()
		}
		if menu.Item("Prompt library…").Disabled(actions.OpenPromptLibrary == nil).Chosen() && actions.OpenPromptLibrary != nil {
			actions.OpenPromptLibrary()
		}
		if menu.Item("Import media").Disabled(actions.ImportMedia == nil).Chosen() && actions.ImportMedia != nil {
			actions.ImportMedia()
		}
	})
}

func switchRepository(c *ui.Context, data WorkspaceToolbarData, actions WorkspaceToolbarActions, theme *ui.Theme) {
	enabled := actions.RefreshRepoSwitcher != nil || actions.SelectRepository != nil && slices.ContainsFunc(data.Repositories, func(repo repoapp.Repository) bool {
		return repo.Path != "" && repo.Path != data.Repository.Path
	})
	var button ui.Element
	if data.Compact {
		width, _ := c.Size()
		button = ui.ButtonBase(c.Key("canvas-repository-switcher")).Label("Switch repository").
			Description(data.Repository.Path).Tooltip(data.Repository.Path).Width(min(208, width*.34)).Height(32).
			Padding(0, 12).Radius(16).Border(1, theme.Border).Disabled(!enabled)
		button.Children(func() {
			ui.Row(c).Fill().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, repositoryDisplayName(data.Repository)).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(12)
				ui.Box(c).Size(12, 12).Draw(func(p *ui.Painter, b ui.Rect) { p.Icon(chevronDownIcon, b, theme.TextMuted) })
			})
		})
	} else {
		button = toolbarButton(c, "Switch repository", "Switch to another repository", "", theme, enabled)
	}
	if actions.RepoSwitcherFocus != nil {
		button.Bind(actions.RepoSwitcherFocus)
	}
	open := actions.RepoSwitcherOpen
	wasOpen := open != nil && *open
	button.PopoverMenuButton(func(menu *ui.Menu) {
		menu.MaxWidth(280)
		menu.Item(truncateRepositoryLabel(repositoryDisplayName(data.Repository), repositoryMenuLabelLimit)).Disabled(true).Trailing("Current")
		menu.Separator()
		// The native popover scrolls within the window. Build the full list
		// here, not during the closed toolbar's normal frame build.
		choices := repositoryMenuChoices(data.Repository, data.Repositories)
		labels := repositoryMenuLabels(data.Repository, choices)
		for i, repository := range choices {
			item := menu.Item(labels[i]).ID(repository.Path).Disabled(actions.SelectRepository == nil)
			if actions.RepoWindowIsOpen != nil && actions.RepoWindowIsOpen(repository.Path) {
				item.Trailing("Open")
			}
			if item.Chosen() && actions.SelectRepository != nil {
				actions.SelectRepository(repository.Path)
			}
		}
		if path := data.Repository.Path; path != "" {
			const hint = "Imports land at the repository root without placing them on the Canvas."
			menu.Separator()
			menu.Item(path).Disabled(true).Tooltip(path).Subtitle(hint).Content(func(item ui.MenuItemContent) {
				ui.Text(item.Context, path).FillWidth().SingleLine().Ellipsis("…").FontSize(11).FontWeight(600).TextColor(theme.Text)
				ui.Text(item.Context, hint).FillWidth().Wrap().FontSize(11).TextColor(theme.TextMuted)
			})
		}
	}, ui.PopoverMenuButtonOptions{Open: open})
	if open == nil {
		return
	}
	if wasOpen && !*open {
		button.Focus()
	} else if !wasOpen && *open && actions.RefreshRepoSwitcher != nil {
		actions.RefreshRepoSwitcher()
	}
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

func focusControl(c *ui.Context, actions WorkspaceToolbarActions, theme *ui.Theme) {
	button := toolbarButton(c, "Focus Canvas", "Toggle Focus Canvas mode", "", theme, actions.ToggleFocusCanvas != nil)
	if button.Clicked() && actions.ToggleFocusCanvas != nil {
		actions.ToggleFocusCanvas()
	}
}

func toolbarButton(c *ui.Context, label, description, shortcut string, theme *ui.Theme, enabled bool) ui.Element {
	if shortcut != "" {
		description = fmt.Sprintf("%s · %s", description, shortcut)
	}
	button := ui.ButtonBase(c).Label(label).Description(description).Tooltip(description).
		Padding(6, 9).Radius(6).Background(theme.Background).Border(1, theme.Border).
		TextColor(theme.Text).Disabled(!enabled)
	button.Children(func() {
		ui.Text(c, label).FontSize(12).SingleLine()
	})
	return button
}
