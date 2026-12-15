package nativeui

import (
	"fmt"
	"image/color"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSelectedCanvasEdgeFollowsLiveTheme(t *testing.T) {
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	for _, size := range [][2]int{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			isolateConfigDir(t)
			fixture, viewport := seedCanvasEdgeSelectionFixture(t)
			recorder := &canvasCurveRecorder{}
			d := NewDesktop(nil)
			d.canvasCurveObserver = recorder.record
			q := attachPaletteTestDispatcher(t, d)
			d.openRepository(fixture.path)
			awaitDesktopLoad(t, d, q)
			dark := ui.NewSignal(false)
			v := ui.NewTester(func() {
				c := ui.Current()
				d.View()
				ui.Effect(func() {
					theme := ui.LightTheme()
					if dark.Get() {
						theme = ui.DarkTheme()
					}
					c.SetTheme(theme)
				})
			}, float32(size[0]), float32(size[1]))
			v.Frame()
			curves := recorder.snapshot()
			if len(curves) != 1 {
				t.Fatalf("expected one painted relationship: %v", curves)
			}
			curve := curves[0]
			edgeID, err := strconv.ParseInt(curve.EdgeID, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			point := nativeBezierPoint(curve.Points, 0.5)
			assertInk := func(want color.RGBA, context string) {
				t.Helper()
				if got := v.Image().RGBAAt(int(point.X), int(point.Y)); got != want {
					t.Errorf("%s: paint=%v, want=%v", context, got, want)
				}
			}
			blue := color.RGBA{0, 103, 198, 255}
			assertInk(blue, "Light unselected")
			selectPaintedRelationship(t, d, v, recorder, edgeID)
			v.Frame()
			assertInk(color.RGBA{24, 24, 27, 255}, "Light selected")
			const label = "Relationship: a.png to b.png"
			before, ok := v.AccessByRole(ui.RoleButton, label)
			if !ok || !before.Focused {
				t.Fatal("pointer selection did not focus the relationship")
			}
			host := d.canvasHost
			dark.Set(true)
			v.Frame()
			after, ok := v.AccessByRole(ui.RoleButton, label)
			afterCurves := recorder.snapshot()
			if !ok || before.Bounds != after.Bounds || !after.Focused || len(afterCurves) != 1 || afterCurves[0] != curve ||
				d.singleCanvasEdgeIDOnUI() != edgeID || d.workspace.Viewport != viewport || d.canvasHost != host {
				t.Fatalf("theme change altered selection, geometry, camera or focus: %+v, %+v", after, afterCurves)
			}
			assertInk(color.RGBA{244, 244, 245, 255}, "Dark selected")
			v.ClickAt(ui.Point{X: 20, Y: float32(size[1] - 75)})
			v.Frame()
			if d.singleCanvasEdgeIDOnUI() != 0 || d.workspace.Viewport != viewport {
				t.Fatal("blank click did not deselect without moving the camera")
			}
			assertInk(blue, "Dark unselected")
		})
	}
}
