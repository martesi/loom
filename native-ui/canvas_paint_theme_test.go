package nativeui

import (
	"fmt"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasPaintersFollowLiveTheme(t *testing.T) {
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	for _, size := range [][2]int{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			isolateConfigDir(t)
			f, viewport := seedCanvasEdgeSelectionFixture(t)
			d, q, v := openNativeArrangeJourney(t, f.path, size[0], size[1])
			a := canvasPointerCard(t, v, f, "a.png", false)
			b := canvasPointerCard(t, v, f, "b.png", false)
			from := ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2}
			to := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
			v.ClickAt(from)
			v.Frame()
			if canvasPointerCard(t, v, f, "a.png", true) != a {
				t.Fatal("selection changed the card bounds")
			}
			host := d.canvasHost
			drag := canvasLinkFixtureInput(t, d, v)
			for _, theme := range []string{"light", "dark"} {
				before := len(v.Untracked())
				if theme == "dark" {
					v.Key(ui.Cmd, ui.KeyComma)
					awaitSettingsLoad(t, d, v, q)
					if err := v.Click("Appearance"); err != nil {
						t.Fatal(err)
					}
					v.Frame()
					clickSettingsSelector(t, v, "Theme")
					if err := v.Click("Dark"); err != nil {
						t.Fatal(err)
					}
					v.Frame()
					awaitSettingsSave(t, d, v, q, SettingTheme)
					v.Key(0, ui.KeyEscape)
					v.Frame()
				}
				img := v.Image()
				y := int(a.Y + a.H/2)
				gap, paper := img.RGBAAt(int(a.X)-2, y), img.RGBAAt(int(a.X)-18, y)
				if gap != paper {
					t.Errorf("%s selection gap=%v, want paper %v", theme, gap, paper)
				}
				drag(ui.InputPointerDown, from, ui.Ctrl, false)
				drag(inputPointerMove, to, ui.Ctrl, false)
				v.Frame()
				if g := d.canvasPointer; !g.linkStarted() || g.linkTarget != f.ids["b.png"] || g.linkError == "" {
					t.Fatalf("fixture did not show the duplicate relationship drag: %+v", g)
				}
				img = v.Image()
				x, y := int((from.X+to.X)/2), int((from.Y+to.Y)/2)
				want := color.RGBA{220, 38, 38, 255}
				if theme == "dark" {
					want = color.RGBA{239, 68, 68, 255}
				}
				if got := img.RGBAAt(x, y); got != want {
					t.Errorf("%s duplicate-link stroke=%v, want %v", theme, got, want)
				}
				if reads := v.Untracked()[before:]; len(reads) != 0 {
					t.Errorf("drawing reported untracked reads: %v", reads)
				}
				drag(ui.InputPointerUp, to, ui.Ctrl, true)
				v.Frame()
				if d.arrangeCommandID != 0 || d.canvasHost != host || canvasPointerCard(t, v, f, "a.png", true) != a || d.workspace.Viewport != viewport || d.selectedID != f.ids["a.png"] {
					t.Fatal("canceled duplicate drag changed state")
				}
			}
		})
	}
}
