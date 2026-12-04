package nativeui

import (
	"fmt"

	"loom/internal/repoapp"

	"github.com/egoist/mygo/ui"
)

type workspaceToolbarMode string

const (
	workspaceToolbarView workspaceToolbarMode = "view"
	workspaceToolbarEdit workspaceToolbarMode = "edit"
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
}

// WorkspaceToolbarActions routes user intent to the parent. A nil callback
// makes its control unavailable and disabled.
type WorkspaceToolbarActions struct {
	ChangeMode         func(string)
	OpenCommandPalette func()
	ToggleAssets       func()
	ToggleInspector    func()
	OpenSettings       func()
	OpenPromptLibrary  func()
	ImportMedia        func()
	ToggleFocusCanvas  func()
	SelectRepository   func(string)
}

// WorkspaceToolbar renders the canvas toolbar using injected state and
// callbacks only. It does not access Desktop, navigation, configuration, or
// storage. The parent must supply recent repositories and shortcut hints. It
// does not refresh recent entries, focus another open window, or show the
// Wails frontend's open-elsewhere badge and toast. The focus exit stays visible
// at the left-center edge rather than revealing its label on hover. Shortcut
// hints are omitted when the parent does not provide them.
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
		actions.OpenSettings != nil || actions.OpenPromptLibrary != nil || actions.ImportMedia != nil)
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
	choices := otherRepositories(data.Repository, data.Repositories)
	button := toolbarButton(c, "Switch repository", "Switch to another repository", "", theme,
		actions.SelectRepository != nil && len(choices) > 0)
	button.PopoverMenuButton(func(menu *ui.Menu) {
		current := data.Repository.Name
		if current == "" {
			current = data.Repository.Path
		}
		menu.Item(current + " · Current").Disabled(true)
		menu.Separator()
		for _, repository := range choices {
			label := repository.Name
			if label == "" {
				label = repository.Path
			}
			if menu.Item(label).Disabled(actions.SelectRepository == nil).Chosen() && actions.SelectRepository != nil {
				actions.SelectRepository(repository.Path)
			}
		}
	})
}

// otherRepositories preserves input order and keeps the first entry for each
// non-current path or ID. A path is required because it is the selection value.
func otherRepositories(current repoapp.Repository, repositories []repoapp.Repository) []repoapp.Repository {
	seenPaths := make(map[string]struct{}, len(repositories)+1)
	seenIDs := make(map[string]struct{}, len(repositories)+1)
	if current.Path != "" {
		seenPaths[current.Path] = struct{}{}
	}
	if current.ID != "" {
		seenIDs[current.ID] = struct{}{}
	}

	choices := make([]repoapp.Repository, 0, len(repositories))
	for _, repository := range repositories {
		if repository.Path == "" {
			continue
		}
		if _, exists := seenPaths[repository.Path]; exists {
			continue
		}
		if repository.ID != "" {
			if _, exists := seenIDs[repository.ID]; exists {
				continue
			}
			seenIDs[repository.ID] = struct{}{}
		}
		seenPaths[repository.Path] = struct{}{}
		choices = append(choices, repository)
	}
	return choices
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
