package nativeui

import (
	"fmt"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFloatingAssetsColorsFollowSettings(t *testing.T) {
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	for _, size := range [][2]int{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			isolateConfigDir(t)
			fixture, _ := seedCanvasEdgeSelectionFixture(t)
			d, q, v := openNativeArrangeJourney(t, fixture.path, size[0], size[1])
			click := func(label string) {
				t.Helper()
				if err := v.Click(label); err != nil {
					t.Fatal(err)
				}
				v.Frame()
			}
			setTheme := func(name string) {
				v.Key(ui.Cmd, ui.KeyComma)
				awaitSettingsLoad(t, d, v, q)
				click("Appearance")
				clickSettingsSelector(t, v, "Theme")
				click(name)
				awaitSettingsSave(t, d, v, q, SettingTheme)
				v.Key(0, ui.KeyEscape)
				v.Frame()
			}
			bounds := func(name string) ui.Rect {
				t.Helper()
				node, ok := v.AccessNamed(name)
				if !ok {
					t.Fatalf("missing %s", name)
				}
				return node.Bounds
			}
			pixel := func(r ui.Rect) color.RGBA {
				return v.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+1))
			}
			setTheme("Light")
			click("Assets")
			click("Pin Assets drawer")
			controls := bounds("Asset view")
			gallery := bounds("Asset gallery")
			for _, tc := range []struct {
				name         string
				border, card color.RGBA
			}{
				{"Dark", color.RGBA{63, 63, 70, 255}, color.RGBA{24, 24, 27, 255}},
				{"Light", color.RGBA{217, 217, 222, 255}, color.RGBA{255, 255, 255, 255}},
			} {
				setTheme(tc.name)
				if bounds("Asset view") != controls || bounds("Asset gallery") != gallery {
					t.Fatal("theme changed toolbar or Gallery geometry")
				}
				// First Gallery cell: sample the card below its image and away from the caption.
				gotCard := v.Image().RGBAAt(int(gallery.X)+77, int(gallery.Y)+112)
				if got := pixel(controls); got != tc.border || gotCard != tc.card {
					t.Fatalf("%s: toolbar %v, Gallery card %v; want %v, %v", tc.name, got, gotCard, tc.border, tc.card)
				}
			}
			click("Asset list view")
			click(assetListItemLabel(fixture.ids["a.png"], "a.png"))
			for _, tc := range []struct {
				name  string
				hover color.RGBA
			}{
				{"Dark", color.RGBA{50, 50, 54, 255}},
				{"Light", color.RGBA{233, 233, 236, 255}},
			} {
				setTheme(tc.name)
				r := bounds("Asset actions")
				v.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
				v.Frame()
				if got := v.Image().RGBAAt(int(r.X+r.W/2), int(r.Y)+2); got != tc.hover {
					t.Fatalf("%s selected List action hover: got %v, want %v", tc.name, got, tc.hover)
				}
			}
		})
	}
}
