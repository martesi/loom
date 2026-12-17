package nativeui

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	fileOpenIcon, _   = mygo.NewMenuIconSVG(openFolderGlyph, true)
	fileCreateIcon, _ = mygo.NewMenuIconSVG(createRepoGlyph, true)
	fileRecentIcon, _ = mygo.NewMenuIconSVG(ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>`)), true)
)

func repositoryFileMenu(data *WorkspaceData, actions workspaceActions) {
	button := canvasIconControl("Repository actions", moreIcon, false, actions.SelectRepository != nil).Tooltip("File & Application Menu")
	if actions.RepositoryMenuReady != nil {
		button.Disabled(func() bool { return actions.SelectRepository == nil || !actions.RepositoryMenuReady() })
	}
	if !extendedWorkspace {
		button.Style(s.Width(28), s.Height(28))
	}
	if actions.RepositoryActionsFocus != nil {
		button.Ref(actions.RepositoryActionsFocus)
	}
	if actions.RepoSwitcherFocus != nil {
		button.Ref(actions.RepoSwitcherFocus)
	}
	button.PopoverMenuButton(func(menu *ui.Menu) {
		menu.Item("Open Repository…").Icon(fileOpenIcon).Disabled(actions.PickRepository == nil).OnClick(func() { actions.PickRepository("Open Repository") })
		menu.Submenu("Open Recent", func(sub *ui.Menu) {
			sub.MaxWidth(224)
			current := data.Repository
			label := truncateRepositoryLabel(repositoryDisplayName(current), repositoryMenuLabelLimit)
			sub.ItemStyle(s.Checked(s.TextColor(s.Palette.Accent)))
			sub.Item(label).Checked(true).Disabled(true).Content(func(ui.MenuItemContent) {
				ui.Text(label).Style(s.SingleLine(true), s.TextColor(s.Palette.Text))
			})
			repos := actions.Repositories
			if actions.ReadRepositories != nil {
				repos = actions.ReadRepositories()
			}
			choices := repositoryMenuChoices(current, repos)
			labels := repositoryMenuLabels(current, choices)
			for i, repo := range choices {
				item := sub.Item(labels[i]).ID(repo.Path).Disabled(actions.SelectRepository == nil).OnClick(func() { actions.SelectRepository(repo.Path) })
				if actions.RepoWindowIsOpen != nil && actions.RepoWindowIsOpen(repo.Path) {
					item.Trailing("Open")
				}
			}
		}).Icon(fileRecentIcon)
		menu.Item("Create New Repo…").Icon(fileCreateIcon).Disabled(actions.PickRepository == nil).OnClick(func() { actions.PickRepository("Create New Repo") })
		menu.Separator()
		const settingsTitle, settingsScope = "Settings…", "Repo · App"
		menu.Item(settingsTitle).Subtitle(settingsScope).Disabled(actions.OpenSettings == nil).OnClick(actions.OpenSettings).Content(func(item ui.MenuItemContent) {
			// MyGo's generic trailing label wraps when its flex allocation is tight.
			// Give the smaller scope label its own single line and let the title shrink first.
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(settingsTitle).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.Text(settingsScope).Style(s.FontSize(10.5), s.SingleLine(true), s.NoShrink(true),
					s.Dynamic(func() s.Attr {
						if item.Highlighted.Get() && !item.Disabled {
							return s.Attr{} // Inherit the selected row's contrast-safe text color.
						}
						return s.TextColor(s.Palette.TextMuted)
					}))
			})
		})
		menu.Item("Import media").Disabled(actions.ImportMedia == nil || actions.ImportMediaAvailable != nil && !actions.ImportMediaAvailable()).OnClick(actions.ImportMedia)
	}, ui.PopoverMenuButtonOptions{
		Open:      actions.RepositoryMenuOpen,
		Placement: ui.Placement{Align: s.End, Offset: 8},
		Panel:     s.Of(s.Width(236), s.Padding(6), s.Gap(2), s.Radius(16)),
		Item:      s.Of(s.Height(32), s.Padding(0, 10), s.Radius(12), s.FontSize(12.5), s.FontWeight(400)),
	})
}
