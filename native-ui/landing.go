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
		theme := landingTheme(c.Theme())
		ui.Themed(c, theme).Fill().Background(ui.Transparent).Children(func() {
			ui.Box(c).Fill().Background(theme.Background).Children(func() {
				ui.Column(c).Fill().Children(func() {
					if errorText != "" {
						ui.Text(c, errorText).Padding(10, 16).TextColor(theme.Danger)
					}
					ui.Text(c, "Non-editable preview. Opening a repository updates its recent entry and may bootstrap metadata, register discovered images, repair dimensions, and permanently purge trash older than 30 days.").
						Padding(10, 16).FontSize(12).TextColor(theme.TextMuted)
					if loading {
						ui.Text(c, "Opening repository…").Padding(10, 16).TextColor(theme.TextMuted)
					}
					if len(repos) == 0 {
						emptyLanding(c, actions)
						return
					}
					recentLanding(c, repos, actions)
				})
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
			Background(theme.Surface).Radius(8).
			Shadow(0, 10, 15, -3, ui.RGBA(0, 0, 0, 0.1)).
			Shadow(0, 4, 6, -4, ui.RGBA(0, 0, 0, 0.1)).
			Border(1, ui.RGBA(0, 0, 0, 0.08)).
			Children(func() {
				ui.Image(c, landingMark).Size(landingWelcomeMarkSize, landingWelcomeMarkSize)
				ui.Text(c, "Welcome to Loom").FontSize(20).FontWeight(600).TextColor(theme.Text)
				ui.Text(c, "Open an image folder as a local Loom repository. Assets stay on disk, and only the images you place appear on the Canvas.").
					FillWidth().MaxWidth(340).FontSize(13).LineHeight(1.625).TextColor(theme.TextMuted).TextAlign(ui.Center)
				ui.Column(c).FillWidth().Gap(8).Padding(12).Radius(6).
					Background(theme.Background).
					Border(1, ui.RGBA(0, 0, 0, 0.06)).
					Children(func() {
						landingFeatureLine(c, theme, "Assets", "browse every file, including unplaced images.")
						landingFeatureLine(c, theme, "Canvas", "organizes selected images and source → derived links.")
						landingFeatureLine(c, theme, "Inspector", "edits metadata for the current selection.")
					})
				ui.Row(c).Gap(10).AlignItems(ui.Center).Margin(8, 0, 0, 0).Children(func() {
					if landingButton(c, "Open Folder", true, false).Clicked() && actions.OpenFolder != nil {
						actions.OpenFolder()
					}
					if landingButton(c, "Create New Repo", false, false).Clicked() && actions.CreateRepo != nil {
						actions.CreateRepo()
					}
				})
			})
	})
}

func landingFeatureLine(c *ui.Context, theme *ui.Theme, label, description string) {
	ui.RichText(c,
		ui.Span{Text: label, Weight: 600, Color: theme.Text},
		ui.Span{Text: " " + description},
	).FillWidth().FontSize(11.5).LineHeight(1.625).TextColor(theme.TextMuted)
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
		ui.Row(c).FillWidth().Padding(20, headerPadding).Justify(ui.SpaceBetween).AlignItems(ui.Center).
			Background(theme.Background).BorderWidth(0, 0, 1, 0).BorderColor(ui.RGBA(0, 0, 0, 0.06)).Children(func() {
			ui.Row(c).Gap(landingHeaderBrandGap).AlignItems(ui.Center).Children(func() {
				ui.Image(c, landingMark).Size(landingHeaderMarkSize, landingHeaderMarkSize)
				ui.Text(c, "Loom").FontSize(15).FontWeight(600).TextColor(theme.Text).SingleLine()
			})
			headerTheme := *theme
			headerTheme.Surface = theme.Background
			ui.Themed(c, &headerTheme).Background(ui.Transparent).Children(func() {
				ui.Row(c).Gap(landingHeaderActionGap).AlignItems(ui.Center).Children(func() {
					if landingButton(c, "Open Folder", false, true).Clicked() && actions.OpenFolder != nil {
						actions.OpenFolder()
					}
					if landingButton(c, "New Repo", true, true).Clicked() && actions.CreateRepo != nil {
						actions.CreateRepo()
					}
				})
			})
		})
		ui.Text(c, "RECENT").Padding(20, 28, 0, 28).FontSize(12).FontWeight(600).LetterSpacing(0.3).TextColor(landingSubtleText())
		listInset := float32(20)
		if narrow {
			listInset = 8
		}
		ui.Scroll(c).Fill().Padding(8, listInset).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				for _, repo := range repos {
					repo := repo
					label := fmt.Sprintf("%s, %s, %d images, %s", repo.Name, repo.Path, repo.ImageCount, repo.OpenedAt)
					if repo.ImageCount == 1 {
						label = fmt.Sprintf("%s, %s, 1 image, %s", repo.Name, repo.Path, repo.OpenedAt)
					}
					row := ui.ButtonBase(c).FillWidth().MinWidth(0).Padding(14, 12).Radius(6).Label(label)
					if row.Hovered() {
						row.Background(ui.RGBA(0, 0, 0, 0.03))
					}
					row.Children(func() {
						if narrow {
							narrowRepoRow(c, repo, theme)
							return
						}
						ui.Row(c).FillWidth().MinWidth(0).Gap(14).AlignItems(ui.Center).Children(func() {
							ui.Image(c, landingMark).Size(landingRepoMarkSize, landingRepoMarkSize).Radius(landingRecentMarkRadius)
							repoText(c, repo, theme)
							ui.Text(c, imageCount(repo.ImageCount)).FontSize(11.5).TextColor(landingSubtleText())
							ui.Text(c, repo.OpenedAt).Width(130).SingleLine().FontSize(11.5).TextAlign(ui.End).TextColor(landingSubtleText())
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
	ui.Row(c).FillWidth().MinWidth(0).Gap(14).AlignItems(ui.Center).Children(func() {
		ui.Image(c, landingMark).Size(landingRepoMarkSize, landingRepoMarkSize).Radius(landingRecentMarkRadius)
		ui.Column(c).FillWidth().MinWidth(0).Gap(4).Children(func() {
			repoText(c, repo, theme)
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, imageCount(repo.ImageCount)).FontSize(11.5).TextColor(landingSubtleText())
				ui.Spacer(c).Grow(1)
				ui.Text(c, repo.OpenedAt).MaxWidth(130).SingleLine().FontSize(11.5).TextColor(landingSubtleText())
			})
		})
	})
}

func repoText(c *ui.Context, repo repoapp.Repository, theme *ui.Theme) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Start).Children(func() {
		ui.Text(c, repo.Name).FillWidth().SingleLine().Ellipsis("…").FontSize(13.5).FontWeight(600).TextColor(theme.Text)
		ui.Text(c, repo.Path).FillWidth().SingleLine().TruncateMiddle().FontSize(11.5).TextColor(landingSubtleText())
	})
}

func landingButton(c *ui.Context, label string, primary, compact bool) ui.Element {
	var button ui.Element
	fontSize, height, horizontalPadding := float32(13), float32(34), float32(16)
	if primary {
		button = ui.PrimaryButton(c, label)
	} else {
		button = ui.Button(c, label)
	}
	if compact {
		fontSize, height, horizontalPadding = 12, 32, 12
	}
	return button.Height(height).Padding(0, horizontalPadding).Radius(4).FontSize(fontSize).FontWeight(600)
}

func imageCount(count int) string {
	unit := "images"
	if count == 1 {
		unit = "image"
	}
	return fmt.Sprintf("%d %s", count, unit)
}
