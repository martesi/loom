package nativeui

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type LandingActions struct {
	OpenFolder func()
	CreateRepo func()
	SelectRepo func(string)
}

// Landing renders the repository entry surface with the repository service's
// recent-repository records. Callers own the native dialog and window handoff.
func Landing(repos []service.RepoInfo, actions LandingActions) func(*ui.Context) {
	return func(c *ui.Context) {
		ui.Box(c).Fill().Background(c.Theme().Background).Children(func() {
			if len(repos) == 0 {
				emptyLanding(c, actions)
				return
			}
			recentLanding(c, repos, actions)
		})
	}
}

func emptyLanding(c *ui.Context, actions LandingActions) {
	theme := c.Theme()
	ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(420).Padding(40).Gap(20).AlignItems(ui.Center).
			Background(theme.Surface).Border(1, theme.Border).
			Children(func() {
				ui.Text(c, "Loom").FontSize(24).FontWeight(650).TextColor(theme.Text)
				ui.Text(c, "Welcome to Loom").FontSize(20).FontWeight(600).TextColor(theme.Text)
				ui.Text(c, "Open an image folder as a local Loom repository. Assets stay on disk, and only the images you place appear on the Canvas.").
					FontSize(13).TextColor(theme.TextMuted).MaxWidth(340)
				ui.Column(c).FillWidth().Gap(8).Padding(12).Background(theme.Background).Children(func() {
					ui.Text(c, "Assets — browse every file, including unplaced images.").FontSize(12).TextColor(theme.TextMuted)
					ui.Text(c, "Canvas — organizes selected images and source → derived links.").FontSize(12).TextColor(theme.TextMuted)
					ui.Text(c, "Inspector — edits metadata for the current selection.").FontSize(12).TextColor(theme.TextMuted)
				})
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if ui.Button(c, "Open Folder").Clicked() && actions.OpenFolder != nil {
						actions.OpenFolder()
					}
					if ui.Button(c, "Create New Repo").Clicked() && actions.CreateRepo != nil {
						actions.CreateRepo()
					}
				})
			})
	})
}

func recentLanding(c *ui.Context, repos []service.RepoInfo, actions LandingActions) {
	theme := c.Theme()
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().Padding(28, 20).Gap(12).AlignItems(ui.Center).
			Background(theme.Background).Border(0, theme.Border).Children(func() {
			ui.Text(c, "Loom").FontSize(16).FontWeight(650).TextColor(theme.Text).Grow(1)
			if ui.Button(c, "Open Folder").Clicked() && actions.OpenFolder != nil {
				actions.OpenFolder()
			}
			if ui.Button(c, "New Repo").Clicked() && actions.CreateRepo != nil {
				actions.CreateRepo()
			}
		})
		ui.Text(c, "RECENT").Padding(20, 28, 0, 28).FontSize(12).FontWeight(650).TextColor(theme.TextMuted)
		ui.Scroll(c).Fill().Padding(20, 10).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				for _, repo := range repos {
					repo := repo
					label := fmt.Sprintf("%s, %s, %d images, %s", repo.Name, repo.Path, repo.ImageCount, repo.OpenedAt)
					if repo.ImageCount == 1 {
						label = fmt.Sprintf("%s, %s, 1 image, %s", repo.Name, repo.Path, repo.OpenedAt)
					}
					row := ui.ButtonBase(c).FillWidth().Padding(12).Label(label).Children(func() {
						ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).Gap(4).AlignItems(ui.Start).Children(func() {
								ui.Text(c, repo.Name).FontSize(14).FontWeight(600).TextColor(theme.Text)
								ui.Text(c, repo.Path).FontSize(12).TextColor(theme.TextMuted)
							})
							count := "images"
							if repo.ImageCount == 1 {
								count = "image"
							}
							ui.Text(c, fmt.Sprintf("%d %s", repo.ImageCount, count)).FontSize(12).TextColor(theme.TextMuted)
							ui.Text(c, repo.OpenedAt).Width(130).FontSize(12).TextColor(theme.TextMuted)
						})
					})
					if row.Clicked() && actions.SelectRepo != nil {
						actions.SelectRepo(repo.ID)
					}
				}
			})
		})
	})
}
