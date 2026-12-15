package nativeui

import (
	"fmt"
	"strings"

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
	launcher(nil, actions)
}

func recentLanding(repos []repoapp.Repository, actions LandingActions) {
	launcher(repos, actions)
}

var (
	openFolderGlyph = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M5 19a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v1M5 19h14a2 2 0 0 0 2-2l1-5H7l-2 7z"/></svg>`))
	createRepoGlyph = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>`))
)

func launcher(repos []repoapp.Repository, actions LandingActions) {
	c := ui.Current()
	recent := len(repos) > 0
	maxWidth, px, py, mark, heading, gap, space := float32(380), float32(32), float32(36), float32(landingWelcomeMarkSize), float32(20), float32(16), float32(24)
	if recent {
		maxWidth, px, py, mark, heading, gap, space = 460, 28, 28, landingHeaderMarkSize, 19, 12, 16
	}
	width := func() float32 { return min(maxWidth, c.Size().Get().Width-32) }
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(width), s.MaxHeight(s.Fill), s.Padding(py, px), s.Align(s.Center), s.Background(s.Palette.Surface), s.Radius(16), s.Shadow(s.BoxShadow{Y: 4, Blur: 20, Color: s.RGBA(15, 23, 42, .05)}), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Image(landingMark).Style(s.Width(mark), s.Height(mark), s.NoShrink(true))
			ui.Text("Welcome to Loom").Style(s.Margin(gap, 0, space, 0), s.FontSize(heading), s.FontWeight(600), s.TextColor(s.Palette.Text))
			var buttons ui.Element
			if recent {
				buttons = ui.Row()
			} else {
				buttons = ui.Column()
			}
			buttons.Style(s.Width(s.Fill), s.Gap(10), s.NoShrink(true)).Children(func() {
				landingButton("Open Folder", true, recent).OnClick(actions.OpenFolder)
				landingButton("Create New Repo", false, recent).OnClick(actions.CreateRepo)
			})
			if recent {
				recentList(repos, actions)
			}
		})
	})
}

func recentList(repos []repoapp.Repository, actions LandingActions) {
	c := ui.Current()
	ui.Divider().Style(s.Margin(20, 0, 16, 0), s.Width(s.Fill))
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Padding(0, 4), s.Margin(0, 0, 8, 0)).Children(func() {
		ui.Text("RECENT REPOSITORIES").Style(s.FontSize(11), s.FontWeight(600), s.LetterSpacing(.5), s.TextColor(s.Palette.TextMuted))
		ui.Text("↵ to open").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
	selected := ui.NewSignal(0)
	rows := make([]ui.Element, len(repos))
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(func() float32 { return min(float32(len(repos)*60-4), max(56, c.Size().Get().Height-288)) }), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			for i, repo := range repos {
				label := fmt.Sprintf("%s, %s, %s, %s", repo.Name, repo.Path, imageCount(repo.ImageCount), repo.OpenedAt)
				row := ui.ButtonBase().Label(label).Tooltip(repo.Path).Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 12), s.Radius(12), s.BorderWidth(1),
					s.Background(func() s.Color {
						if selected.Get() == i {
							return c.Theme().Accent.Alpha(.08)
						}
						return s.Transparent
					}),
					s.BorderColor(func() s.Color {
						if selected.Get() == i {
							return c.Theme().Accent.Alpha(.25)
						}
						return s.Transparent
					}),
					s.Hover(s.Background(s.Palette.SurfaceHover)))
				rows[i] = row
				row.OnFocus(func(on bool) {
					if on {
						selected.Set(i)
					}
				}).OnKey(func(e ui.KeyEvent) bool {
					if e.Mods != 0 || (e.Key != ui.KeyDown && e.Key != ui.KeyUp) {
						return false
					}
					next := i + 1
					if e.Key == ui.KeyUp {
						next = i - 1
					}
					if next >= 0 && next < len(rows) {
						rows[next].Focus()
					}
					return true
				}).OnClick(func() {
					selected.Set(i)
					if actions.SelectRepo != nil {
						actions.SelectRepo(repo.ID)
					}
				})
				row.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
						repoText(repo)
						ui.Text(func() string {
							when := strings.TrimPrefix(repo.OpenedAt, "Opened ")
							if selected.Get() == i {
								return when + " · ↵"
							}
							return when
						}).Style(s.NoShrink(true), s.FontSize(11), s.TextColor(func() s.Color {
							if selected.Get() == i {
								return c.Theme().Accent
							}
							return c.Theme().TextMuted
						}))
					})
				})
			}
		})
	})
}

func repoText(repo repoapp.Repository) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Align(s.Start)).Children(func() {
		ui.Text(repo.Name).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Text(repo.Path).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}

func landingButton(label string, primary, inline bool) ui.Element {
	button := ui.ButtonBase().Label(label).Style(s.Height(36), s.Radius(8), s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.SurfaceHover)))
	if inline {
		button.Style(s.Grow(1), s.Width(0))
	}
	glyph := createRepoGlyph
	color := ui.Current().Theme().Text
	if primary {
		glyph = openFolderGlyph
		color = s.Hex("#ffffff")
		button.Style(s.Background(s.Palette.Accent), s.BorderWidth(0), s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
	}
	return button.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
			ui.Box().Style(s.Width(16), s.Height(16)).Draw(func(p *ui.Painter, b ui.Rect) { p.Icon(glyph, b, color) })
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(color), s.SingleLine(true))
		})
	})
}

func imageCount(count int) string {
	unit := "images"
	if count == 1 {
		unit = "image"
	}
	return fmt.Sprintf("%d %s", count, unit)
}
