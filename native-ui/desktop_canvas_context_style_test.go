package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeRelationshipMenuRemoveIsDestructiveAndSingleLine(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			fixture, _ := seedCanvasMultiEdgeFixture(t)
			recorder := &canvasCurveRecorder{}
			d, _, window := openNativeArrangeJourney(t, fixture.path, 1200, 800, recorder)
			d.runOnUI(func() { d.appearanceState().values.Theme = theme })
			window.Frame()
			original := canvasRelationshipFixtureSnapshot(t, fixture.path)
			history := countNativeArrangeHistory(t, fixture.path)
			rightClickPaintedContextEdge(t, d, window, recorder, original.Relationships[0].ID)

			reverse, _ := window.AccessByRole(ui.RoleMenuItem, "Reverse relationship")
			remove, found := window.AccessByRole(ui.RoleMenuItem, "Remove selected relationships")
			if !found || remove.Disabled {
				t.Fatalf("the relationship menu did not expose enabled removal: %+v", remove)
			}
			if remove.Bounds.H != reverse.Bounds.H {
				t.Errorf("remove row wraps: height=%v, normal row=%v", remove.Bounds.H, reverse.Bounds.H)
			}

			checkColors := func() {
				t.Helper()
				frame := window.Image()
				dangerousPixels := func(r ui.Rect) int {
					// Sample the interior glyphs, excluding the selection outline.
					count := 0
					for y := int(r.Y) + 5; y < int(r.Y+r.H)-5; y++ {
						for x := int(r.X) + 6; x < int(r.X+r.W)-6; x++ {
							pixel := frame.RGBAAt(x, y)
							if int(pixel.R)-int(pixel.G) > 80 && int(pixel.R)-int(pixel.B) > 80 {
								count++
							}
						}
					}
					return count
				}
				if n := dangerousPixels(remove.Bounds); n < 12 {
					t.Errorf("remove label has %d destructive-color pixels", n)
				}
				if n := dangerousPixels(reverse.Bounds); n != 0 {
					t.Errorf("reverse label inherited destructive styling: %d pixels", n)
				}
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
