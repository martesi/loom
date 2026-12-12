package nativeui

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNativeRelationshipMenuRemoveIsDestructiveAndSingleLine(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			fixture, _ := seedCanvasMultiEdgeFixture(t)
			recorder := &canvasCurveRecorder{}
			d, _, _ := openNativeArrangeJourney(t, fixture.path, 1200, 800, recorder)
			d.runOnUI(func() { d.appearanceState().values.Theme = theme })
			baseTheme := ui.LightTheme()
			if theme == "dark" {
				baseTheme = ui.DarkTheme()
			}
			alternate := *baseTheme
			alternate.Danger = s.RGB(8, 220, 35)
			menuTheme := ui.NewSignal(baseTheme)
			window := ui.NewTester(func() {
				c := ui.Current()
				d.View()
				ui.Effect(func() { c.SetTheme(menuTheme.Get()) })
			}, float32(1200), float32(800))
			window.Frame()
			original := canvasRelationshipFixtureSnapshot(t, fixture.path)
			history := countNativeArrangeHistory(t, fixture.path)
			rightClickPaintedContextEdge(t, d, window, recorder, original.Relationships[0].ID)

			reverse, reverseFound := window.AccessByRole(ui.RoleMenuItem, "Reverse relationship")
			remove, found := window.AccessByRole(ui.RoleMenuItem, "Remove selected relationships")
			if !reverseFound || reverse.Disabled || !found || remove.Disabled {
				t.Fatalf("the relationship menu did not expose enabled actions: reverse=%+v remove=%+v", reverse, remove)
			}
			if remove.Bounds.H != reverse.Bounds.H {
				t.Errorf("remove row wraps: height=%v, normal row=%v", remove.Bounds.H, reverse.Bounds.H)
			}

			checkColors := func() {
				t.Helper()
				frame := window.Image()
				redPixels := relationshipMenuInkPixels(remove.Bounds, func(x, y int) bool {
					pixel := frame.RGBAAt(x, y)
					return int(pixel.R)-int(pixel.G) > 80 && int(pixel.R)-int(pixel.B) > 80
				})
				if redPixels < 12 {
					t.Errorf("remove label has %d destructive-color pixels", redPixels)
				}

				// ClearType can give neutral glyphs red fringes. Repaint with
				// only the danger token changed, then compare the same pixels.
				menuTheme.Set(&alternate)
				window.Frame()
				alternateFrame := window.Image()
				snapshotChanged := func(r ui.Rect) int {
					return relationshipMenuInkPixels(r, func(x, y int) bool {
						return frame.RGBAAt(x, y) != alternateFrame.RGBAAt(x, y)
					})
				}
				if n := snapshotChanged(remove.Bounds); n < 12 {
					t.Errorf("remove label did not follow the danger token: %d changed pixels", n)
				}
				if n := snapshotChanged(reverse.Bounds); n != 0 {
					t.Errorf("reverse label inherited the danger token: %d changed pixels", n)
				}
				menuTheme.Set(baseTheme)
				window.Frame()
			}
			checkColors()
			window.Key(0, ui.KeyHome)
			window.Key(0, ui.KeyDown)
			window.Frame()
			checkColors()
			window.Key(0, ui.KeyEscape)
			assertCanvasMenuClosed(t, d, window)
			if len(canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships) != len(original.Relationships) ||
				countNativeArrangeHistory(t, fixture.path) != history {
				t.Fatal("opening, navigating and dismissing the menu changed relationships")
			}
		})
	}
}

func relationshipMenuInkPixels(r ui.Rect, match func(x, y int) bool) int {
	// Stay inside the row, away from its focus border.
	count := 0
	for y := int(r.Y) + 5; y < int(r.Y+r.H)-5; y++ {
		for x := int(r.X) + 6; x < int(r.X+r.W)-6; x++ {
			if match(x, y) {
				count++
			}
		}
	}
	return count
}
