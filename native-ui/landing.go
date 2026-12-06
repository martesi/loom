package nativeui

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

type LandingActions struct {
	OpenFolder func()
	CreateRepo func()
	SelectRepo func(string)
}

// Landing renders recent repositories supplied by the framework-neutral app.
func Landing(repos []repoapp.Repository, actions LandingActions) func(*ui.Context) {
	return landingState(repos, actions, "", false)
}

func landingState(repos []repoapp.Repository, actions LandingActions, errorText string, loading bool) func(*ui.Context) {
	return func(c *ui.Context) {
		ui.Box(c).Fill().Background(c.Theme().Background).Children(func() {
			ui.Column(c).Fill().Children(func() {
				if errorText != "" {
					ui.Text(c, errorText).Padding(10, 16).TextColor(c.Theme().Danger)
				}
				ui.Text(c, "Non-editable preview. Opening a repository updates its recent entry and may bootstrap metadata, register discovered images, repair dimensions, and permanently purge trash older than 30 days.").
					Padding(10, 16).FontSize(12).TextColor(c.Theme().TextMuted)
				if loading {
					ui.Text(c, "Opening repository…").Padding(10, 16).TextColor(c.Theme().TextMuted)
				}
				if len(repos) == 0 {
					emptyLanding(c, actions)
					return
				}
				recentLanding(c, repos, actions)
			})
		})
	}
}

func emptyLanding(c *ui.Context, actions LandingActions) {
	theme := c.Theme()
	width, _ := c.Size()
	cardWidth := min(float32(420), max(float32(240), width-32))
	narrow := width < 480
	padding, gap := float32(40), float32(20)
	if narrow {
		padding, gap = 24, 16
	}
	ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(cardWidth).Padding(padding).Gap(gap).AlignItems(ui.Center).
			Background(theme.Surface).Border(1, theme.Border).
			Children(func() {
				ui.Image(c, landingMark).Size(landingWelcomeMarkSize, landingWelcomeMarkSize)
				ui.Text(c, "Welcome to Loom").FontSize(20).FontWeight(600).TextColor(theme.Text)
				ui.Text(c, "Open an image folder as a local Loom repository. Assets stay on disk, and only the images you place appear on the Canvas.").
					FontSize(13).TextColor(theme.TextMuted).MaxWidth(340)
				ui.Column(c).FillWidth().Gap(8).Padding(12).Background(theme.Background).Children(func() {
					ui.Text(c, "Assets — browse every file, including unplaced images.").FontSize(12).TextColor(theme.TextMuted)
					ui.Text(c, "Canvas — view placed images and their saved positions.").FontSize(12).TextColor(theme.TextMuted)
				})
				buttons := ui.Row(c)
				if narrow {
					buttons = ui.Column(c).AlignItems(ui.Stretch)
				}
				buttons.Gap(10).AlignItems(ui.Center).Children(func() {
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

func recentLanding(c *ui.Context, repos []repoapp.Repository, actions LandingActions) {
	theme := c.Theme()
	width, _ := c.Size()
	narrow := width < 560
	headerPadding := float32(28)
	if narrow {
		headerPadding = 16
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().Padding(20, headerPadding).Gap(12).AlignItems(ui.Center).
			Background(theme.Background).Border(0, theme.Border).Children(func() {
			ui.Image(c, landingMark).Size(landingHeaderMarkSize, landingHeaderMarkSize)
			ui.Text(c, "Loom").FontSize(16).FontWeight(650).TextColor(theme.Text).Grow(1).MinWidth(0).SingleLine()
			if ui.Button(c, "Open Folder").Clicked() && actions.OpenFolder != nil {
				actions.OpenFolder()
			}
			if ui.Button(c, "New Repo").Clicked() && actions.CreateRepo != nil {
				actions.CreateRepo()
			}
		})
		ui.Text(c, "RECENT").Padding(20, 28, 0, 28).FontSize(12).FontWeight(650).TextColor(theme.TextMuted)
		listInset := float32(20)
		if narrow {
			listInset = 8
		}
		ui.Scroll(c).Fill().Padding(12, listInset).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				for _, repo := range repos {
					repo := repo
					label := fmt.Sprintf("%s, %s, %d images, %s", repo.Name, repo.Path, repo.ImageCount, repo.OpenedAt)
					if repo.ImageCount == 1 {
						label = fmt.Sprintf("%s, %s, 1 image, %s", repo.Name, repo.Path, repo.OpenedAt)
					}
					row := ui.ButtonBase(c).FillWidth().MinWidth(0).Padding(12).Label(label).Children(func() {
						if narrow {
							narrowRepoRow(c, repo, theme)
							return
						}
						ui.Row(c).FillWidth().MinWidth(0).Gap(14).AlignItems(ui.Center).Children(func() {
							ui.Image(c, landingMark).Size(landingRepoMarkSize, landingRepoMarkSize)
							repoText(c, repo, theme)
							ui.Text(c, imageCount(repo.ImageCount)).FontSize(12).TextColor(theme.TextMuted)
							ui.Text(c, repo.OpenedAt).Width(130).SingleLine().FontSize(12).TextColor(theme.TextMuted)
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

func narrowRepoRow(c *ui.Context, repo repoapp.Repository, theme *ui.Theme) {
	ui.Row(c).FillWidth().MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Image(c, landingMark).Size(landingRepoMarkSize, landingRepoMarkSize)
		ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
			repoText(c, repo, theme)
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, imageCount(repo.ImageCount)).FontSize(12).TextColor(theme.TextMuted)
				ui.Spacer(c).Grow(1)
				ui.Text(c, repo.OpenedAt).MaxWidth(130).SingleLine().FontSize(12).TextColor(theme.TextMuted)
			})
		})
	})
}

func repoText(c *ui.Context, repo repoapp.Repository, theme *ui.Theme) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Start).Children(func() {
		ui.Text(c, repo.Name).FillWidth().SingleLine().Ellipsis("…").FontSize(14).FontWeight(600).TextColor(theme.Text)
		ui.Text(c, repo.Path).FillWidth().SingleLine().TruncateMiddle().FontSize(12).TextColor(theme.TextMuted)
	})
}

func imageCount(count int) string {
	unit := "images"
	if count == 1 {
		unit = "image"
	}
	return fmt.Sprintf("%d %s", count, unit)
}
