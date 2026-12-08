package nativeui

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"

	"loom/internal/repoapp"

	"github.com/egoist/mygo/ui"
)

type workspaceToolbarMode string

const (
	workspaceToolbarView      workspaceToolbarMode = "view"
	workspaceToolbarEdit      workspaceToolbarMode = "edit"
	repositoryMenuLimit                            = 24
	repositoryMenuScanLimit                        = 128
	repositoryMenuLabelLimit                       = 128
	repositoryMenuRecentLabel                      = "Open all recent repositories…"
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
	OpenRecentRepositories func()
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
	choices, hasMore := repositoryMenuChoices(data.Repository, data.Repositories)
	labels := repositoryMenuLabels(data.Repository, choices, hasMore)
	button := toolbarButton(c, "Switch repository", "Switch to another repository", "", theme,
		(actions.SelectRepository != nil && len(choices) > 0) || (actions.OpenRecentRepositories != nil && hasMore))
	button.PopoverMenuButton(func(menu *ui.Menu) {
		menu.Item(truncateRepositoryLabel(repositoryDisplayName(data.Repository)+" · Current", repositoryMenuLabelLimit)).Disabled(true)
		menu.Separator()
		for i, repository := range choices {
			label := labels[i]
			if menu.Item(label).Disabled(actions.SelectRepository == nil).Chosen() && actions.SelectRepository != nil {
				actions.SelectRepository(repository.Path)
			}
		}
		if hasMore {
			if menu.Item(repositoryMenuRecentLabel).Disabled(actions.OpenRecentRepositories == nil).Chosen() && actions.OpenRecentRepositories != nil {
				actions.OpenRecentRepositories()
			}
		}
	})
}

// repositoryMenuChoices uses path identity and caps both candidate iteration
// and menu size. Recent loading itself is owned by repoapp and is not bounded
// by this menu.
func repositoryMenuChoices(current repoapp.Repository, repositories []repoapp.Repository) ([]repoapp.Repository, bool) {
	seenPaths := make(map[string]struct{}, repositoryMenuLimit+1)
	if current.Path != "" {
		seenPaths[current.Path] = struct{}{}
	}
	choices := make([]repoapp.Repository, 0, repositoryMenuLimit)
	limit := min(len(repositories), repositoryMenuScanLimit)
	for i := 0; i < limit; i++ {
		repository := repositories[i]
		if repository.Path == "" {
			continue
		}
		if _, exists := seenPaths[repository.Path]; exists {
			continue
		}
		seenPaths[repository.Path] = struct{}{}
		if len(choices) == repositoryMenuLimit {
			return choices, true
		}
		choices = append(choices, repository)
	}
	return choices, len(repositories) > limit
}

func repositoryMenuLabels(current repoapp.Repository, repositories []repoapp.Repository, hasMore bool) []string {
	bases := make([]string, len(repositories))
	currentBase := truncateRepositoryLabel(repositoryDisplayName(current), repositoryMenuLabelLimit)
	counts := make(map[string]int, len(repositories)+1)
	counts[currentBase]++
	for i, repository := range repositories {
		bases[i] = truncateRepositoryLabel(repositoryDisplayName(repository), repositoryMenuLabelLimit)
		counts[bases[i]]++
	}

	labels := make([]string, len(repositories))
	used := make(map[string]int, len(repositories))
	reserved := map[string]struct{}{
		truncateRepositoryLabel(repositoryDisplayName(current)+" · Current", repositoryMenuLabelLimit): {},
	}
	if hasMore {
		reserved[repositoryMenuRecentLabel] = struct{}{}
	}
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
		for duplicate := 2; used[label] > 0 || isReservedRepositoryMenuLabel(label, reserved); duplicate++ {
			suffix := fmt.Sprintf(" · %d", duplicate)
			label = truncateRepositoryLabel(baseLabel, repositoryMenuLabelLimit-len([]rune(suffix))) + suffix
		}
		used[label] = 1
		labels[i] = label
	}
	return labels
}

func isReservedRepositoryMenuLabel(label string, reserved map[string]struct{}) bool {
	_, exists := reserved[label]
	return exists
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
