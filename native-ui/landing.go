package nativeui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

type LandingActions struct {
	OpenFolder func()
	CreateRepo func()
	SelectRepo func(string)
}

// Landing renders recent repositories supplied by the framework-neutral app.
func Landing(repos []repoapp.Repository, actions LandingActions) func() {
	return landingState(repos, actions, "", false)
}

func landingState(repos []repoapp.Repository, actions LandingActions, errorText string, loading bool) func() {
	return func() {
		c := ui.Current()
		ui.Themed(func() *ui.Theme { return landingTheme(c.Theme()) }).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Transparent)).Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					if errorText != "" {
						ui.Text(errorText).Style(s.Padding(10, 16), s.TextColor(s.Palette.Danger))
					}
					if loading {
						ui.Text("Opening repository…").Style(s.Padding(10, 16), s.TextColor(s.Palette.TextMuted))
					}
					if len(repos) == 0 {
						emptyLanding(actions)
						return
					}
					recentLanding(repos, actions)
				})
			})
		})
	}
}

func emptyLanding(actions LandingActions) {
	c := ui.Current()
	cardWidth := func() float32 { return min(420, max(240, c.Size().Get().Width-32)) }
	cardPadding := func() s.Edges {
		if cardWidth() < 420 {
			return s.Pad(40, 20)
		}
		return s.Pad(40)
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(cardWidth), s.Padding(cardPadding), s.Gap(20), s.Align(s.Center), s.Background(s.Palette.Surface), s.Radius(8), s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 15, Spread: -3, Color: s.RGBA(0, 0, 0, 0.1)}, s.BoxShadow{X: 0, Y: 4, Blur: 6, Spread: -4, Color: s.RGBA(0, 0, 0, 0.1)}), s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, 0.08))).
			Children(func() {
				ui.Image(landingMark).Style(s.Width(landingWelcomeMarkSize), s.Height(landingWelcomeMarkSize))
				ui.Text("Welcome to Loom").Style(s.FontSize(20), s.FontWeight(600), s.TextColor(s.Palette.Text))
				ui.Text("Open an image folder as a local Loom repository. Assets stay on disk, and only the images you place appear on the Canvas.").
					Style(s.Width(s.Fill), s.MaxWidth(340), s.FontSize(13), s.LineHeight(1.625), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(12), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, 0.06))).
					Children(func() {
						landingFeatureLine("Assets", "browse every file, including unplaced images.")
						landingFeatureLine("Canvas", "organizes selected images and source → derived links.")
						landingFeatureLine("Inspector", "edits metadata for the current selection.")
					})
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Margin(8, 0, 0, 0)).Children(func() {
					landingButton("Open Folder", true, false).OnClick(actions.OpenFolder)
					landingButton("Create New Repo", false, false).OnClick(actions.CreateRepo)
				})
			})
	})
}

func landingFeatureLine(label, description string) {
	ui.RichText(func() {
		ui.Text(label).Style(s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Text(" " + description)
	}).Style(s.Width(s.Fill), s.FontSize(11.5), s.LineHeight(1.625), s.TextColor(s.Palette.TextMuted))
}

func recentLanding(repos []repoapp.Repository, actions LandingActions) {
	c := ui.Current()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(20, 28), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Background(s.Palette.Background), s.BorderColor(s.RGBA(0, 0, 0, 0.06)), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(s.Gap(landingHeaderBrandGap), s.Align(s.Center)).Children(func() {
				ui.Image(landingMark).Style(s.Width(landingHeaderMarkSize), s.Height(landingHeaderMarkSize))
				ui.Text("Loom").Style(s.FontSize(15), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
			})
			ui.Themed(func() *ui.Theme {
				theme := *c.Theme()
				theme.Surface = theme.Background
				return &theme
			}).Style(s.Background(s.Transparent)).Children(func() {
				ui.Row().Style(s.Gap(landingHeaderActionGap), s.Align(s.Center)).Children(func() {
					landingButton("Open Folder", false, true).OnClick(actions.OpenFolder)
					landingButton("New Repo", true, true).OnClick(actions.CreateRepo)
				})
			})
		})
		ui.Text("RECENT").Style(s.Padding(20, 28, 0, 28), s.FontSize(12), s.FontWeight(600), s.LetterSpacing(0.3), s.TextColor(landingSubtleText()))
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8, 20)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, repo := range repos {
					repo := repo
					label := fmt.Sprintf("%s, %s, %d images, %s", repo.Name, repo.Path, repo.ImageCount, repo.OpenedAt)
					if repo.ImageCount == 1 {
						label = fmt.Sprintf("%s, %s, 1 image, %s", repo.Name, repo.Path, repo.OpenedAt)
					}
					row := ui.ButtonBase().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(14, 12), s.Radius(6)).Label(label).
						Style(s.Hover(s.Background(s.RGBA(0, 0, 0, 0.03))))
					row.Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(14), s.Align(s.Center)).Children(func() {
							ui.Image(landingMark).Style(s.Width(landingRepoMarkSize), s.Height(landingRepoMarkSize), s.Radius(landingRecentMarkRadius))
							repoText(repo)
							ui.Text(imageCount(repo.ImageCount)).Style(s.NoShrink(true), s.FontSize(11.5), s.TextColor(landingSubtleText()))
							ui.Text(repo.OpenedAt).Style(s.Width(130), s.NoShrink(true), s.SingleLine(true), s.FontSize(11.5), s.TextAlign(s.End), s.TextColor(landingSubtleText()))
						})
					})
					if actions.SelectRepo != nil {
						row.OnClick(func() { actions.SelectRepo(repo.ID) })
					}
				}
			})
		})
	})
}

func repoText(repo repoapp.Repository) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4), s.Align(s.Start)).Children(func() {
		ui.Text(repo.Name).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(13.5), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Text(repo.Path).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11.5), s.TextColor(landingSubtleText()))
	})
}

func landingButton(label string, primary, compact bool) ui.Element {
	var button ui.Element
	fontSize, height, horizontalPadding := float32(13), float32(34), float32(16)
	if primary {
		button = ui.PrimaryButton(label).Style(s.Background(s.Hex("#0067c6")), s.TextColor(s.Hex("#ffffff")),
			s.Hover(s.Background(s.Hex("#005ba8"))), s.Pressed(s.Background(s.Hex("#005094"))))
	} else {
		button = ui.Button(label)
	}
	if compact {
		fontSize, height, horizontalPadding = 12, 32, 12
	}
	return button.Style(s.Height(height), s.Padding(0, horizontalPadding), s.Radius(4), s.FontSize(fontSize), s.FontWeight(600))
}

func imageCount(count int) string {
	unit := "images"
	if count == 1 {
		unit = "image"
	}
	return fmt.Sprintf("%d %s", count, unit)
}
