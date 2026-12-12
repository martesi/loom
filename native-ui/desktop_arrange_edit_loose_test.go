package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeWholeEditArrangeRestagesLooseCardsAndReplays(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Stage loose cards", chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "a", Width: 175, Height: 130}, {ID: "b", Width: 145, Height: 110},
			{ID: "c", Width: 165, Height: 120}, {ID: "d", Width: 175, Height: 125},
			{ID: "e", Width: 160, Height: 130}, {ID: "f", Width: 150, Height: 110},
			{ID: "g", Width: 150, Height: 115}, {ID: "h", Width: 145, Height: 100},
		},
		Edges: []chronolayout.Edge{
			{ID: "ab", Source: "a", Target: "b"}, {ID: "ac", Source: "a", Target: "c"},
			{ID: "bd", Source: "b", Target: "d"}, {ID: "ef", Source: "e", Target: "f"},
		},
	}, nativeArrangeFixtureOptions{layoutWidth: "1100"})
	api := &service.ImageService{}
	camera := service.Viewport{X: 600, Y: 400, Zoom: .9}
	if err := api.SetViewport(fixture.path, camera); err != nil {
		t.Fatal(err)
	}
	seedNativeRepositorySettings(t, fixture.path, map[string]string{
		canvasModeSetting:            string(workspaceToolbarEdit),
		canvasViewLayoutWidthSetting: "765",
	})
	names := []string{"a.png", "b.png", "c.png", "d.png", "e.png", "f.png", "g.png", "h.png"}
	var ids []int64
	for _, name := range names {
		ids = append(ids, fixture.ids[name])
	}
	for i, point := range [][2]float64{{0, 75}, {245, 7.5}, {235, 157.5}, {460, 0}, {0, 397.5}, {220, 407.5}, {-177.5, -57.5}, {32.5, -57.5}} {
		if err := api.SetPosition(fixture.path, ids[i], point[0], point[1]); err != nil {
			t.Fatal(err)
		}
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
	loose := canvasPointerCard(t, tester, fixture, "g.png", false)
	x, y := loose.X+loose.W/2, loose.Y+loose.H/2
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x - 8, Y: y - 5})
	tester.MoveTo(ui.Point{X: x - 68, Y: y - 77})
	tester.Release(ui.Point{X: x - 68, Y: y - 77})
	awaitCanvasEdit(t, d, dispatcher, tester, "Move images complete.")

	before := mustAlignmentGeometry(t, api, fixture.path, ids)
	if *before[6].X >= -177.5 || *before[6].Y >= -57.5 {
		t.Fatalf("manual drag did not move the loose card: (%v, %v)", *before[6].X, *before[6].Y)
	}
	want := slices.Clone(before)
	left, right := 6, 7
	if ids[left] > ids[right] {
		left, right = right, left
	}
	xLeft, xRight := -177.5, 32.5
	if left == 7 {
		xRight = 27.5
	}
	top := -100.0
	want[left].X, want[left].Y = &xLeft, &top
	want[right].X, want[right].Y = &xRight, &top
	history := countNativeArrangeHistory(t, fixture.path)
	tester.Key(ui.Shift, ui.KeyA)
	awaitCanvasEdit(t, d, dispatcher, tester, "Arrange complete.")
	after := mustAlignmentGeometry(t, api, fixture.path, ids)
	for i, name := range names {
		if !serviceGeometryEqual(after[i], want[i]) {
			t.Errorf("%s position = (%.6g, %.6g), want (%.6g, %.6g)", name, *after[i].X, *after[i].Y, *want[i].X, *want[i].Y)
		}
	}
	if d.workspace.Viewport != camera || countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatalf("whole Edit Arrange changed camera %v or did not write exactly one history entry", d.workspace.Viewport)
	}
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, arrangeLayoutWidthSetting, "2400"); err != nil {
		t.Fatal(err)
	}
	clickNativeArrange(t, d, dispatcher, tester)
	assertAlignmentGeometry(t, api, fixture.path, ids, want)
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("changing the View width affected Edit Arrange history")
	}
	if width, err := settings.Get(fixture.path, canvasViewLayoutWidthSetting); err != nil || width != "765" {
		t.Fatalf("Edit Arrange changed the saved View width: %q (%v)", width, err)
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Undo complete.")
	assertAlignmentGeometry(t, api, fixture.path, ids, before)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Redo complete.")
	assertAlignmentGeometry(t, api, fixture.path, ids, want)

	camera.X, camera.Y = 870, 490
	d.changeCamera(camera)
	awaitCurrentCamera(t, d, dispatcher, tester, api, camera)
	clickNativeArrange(t, d, dispatcher, tester)
	pannedLeft, pannedRight, pannedTop := xLeft-300, xRight-300, -157.5
	want[left].X, want[left].Y = &pannedLeft, &pannedTop
	want[right].X, want[right].Y = &pannedRight, &pannedTop
	assertAlignmentGeometry(t, api, fixture.path, ids, want)
}
