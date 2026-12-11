package nativeui

import (
	"fmt"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func seedSavedViewRestore(t *testing.T) (nativeArrangeFixture, []service.GeometryUpdate, service.Viewport) {
	t.Helper()
	fixture := seedNativeArrangeFixture(t, "Saved View restore", chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "source", Width: 170, Height: 125},
			{ID: "branch", Width: 140, Height: 110},
			{ID: "derived", Width: 150, Height: 120},
			{ID: "loose", Width: 120, Height: 100},
		},
		Edges: []chronolayout.Edge{
			{ID: "source-branch", Source: "source", Target: "branch", PairingOrder: 1},
			{ID: "source-derived", Source: "source", Target: "derived", PairingOrder: 2},
		},
	}, nativeArrangeFixtureOptions{})
	api := &service.ImageService{}
	value := func(v float64) *float64 { return &v }
	geometry := []service.GeometryUpdate{
		{ImageID: fixture.ids["source.png"], X: value(140), Y: value(180), W: value(170), H: value(125)},
		{ImageID: fixture.ids["branch.png"], X: value(435), Y: value(120), W: value(140), H: value(110)},
		{ImageID: fixture.ids["derived.png"], X: value(360), Y: value(345), W: value(150), H: value(120)},
		{ImageID: fixture.ids["loose.png"], X: value(810), Y: value(435), W: value(120), H: value(100)},
	}
	if err := api.SetGeometry(fixture.path, geometry); err != nil {
		t.Fatal(err)
	}
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "view"); err != nil {
		t.Fatal(err)
	}
	saved := service.Viewport{X: 70, Y: 120, Zoom: .9}
	if err := api.SetViewport(fixture.path, saved); err != nil {
		t.Fatal(err)
	}
	return fixture, geometry, saved
}

func TestNativeSavedViewRestoresLinkedPositionsAndFitsDisplayedCanvas(t *testing.T) {
	for _, name := range []string{"complete", "nullable height"} {
		t.Run(name, func(t *testing.T) {
			fixture, geometry, saved := seedSavedViewRestore(t)
			if name == "nullable height" {
				// Legacy catalogs can keep a width without a height.
				repo, err := store.Bootstrap(fixture.path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = repo.DB.Exec("UPDATE images SET canvas_h = NULL WHERE id = ?", geometry[1].ImageID); err != nil {
					t.Fatal(err)
				}
				if err := repo.Close(); err != nil {
					t.Fatal(err)
				}
				height := float64(canvasDefaultNodeHeight)
				geometry[1].H = &height
			}
			before := nativeGeometrySnapshot(t, fixture.path)
			history := countNativeArrangeHistory(t, fixture.path)
			d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
			host := committedCanvasBounds(t, tester)
			if d.workspace.Viewport != saved || !d.workspace.ViewportSaved {
				t.Fatalf("saved View camera changed: %v", d.workspace.Viewport)
			}
			linked := make([]chronolayout.Box, 0, 3)
			for i, row := range geometry {
				item := findCanvasImage(t, d.workspace.Canvas, row.ImageID)
				want := ui.Rect{
					X: host.X + float32(*row.X*saved.Zoom+saved.X), Y: host.Y + float32(*row.Y*saved.Zoom+saved.Y),
					W: float32(*row.W * saved.Zoom), H: float32(*row.H * saved.Zoom),
				}
				if i == 3 {
					if _, found := tester.Find(fmt.Sprintf("%s · %d", item.FileName, item.ID)); found {
						t.Fatal("View displayed an unrelated saved card")
					}
					continue
				}
				if actual := nativeCanvasCardBounds(t, tester, item); !nativeRectsMatch(actual, want) {
					t.Errorf("saved View card %s: got %v, want %v", item.FileName, actual, want)
				}
				linked = append(linked, chronolayout.Box{X: *row.X, Y: *row.Y, Width: *row.W, Height: *row.H})
			}
			tester.Key(ui.Shift, ui.Key1)
			tester.Frame()
			id := d.cameraCommandID
			if id == 0 {
				t.Fatal("Fit All did not enqueue for the visible restored graph")
			}
			awaitCommand(t, d.owner, id)
			finishNativeCameraUI(t, d, dispatcher, tester, id)
			want, err := fitViewportForBoxes(linked, float64(host.W), float64(host.H))
			if err != nil {
				t.Fatal(err)
			}
			actual := d.workspace.Viewport
			if math.Abs(actual.X-want.X) > 1e-8 || math.Abs(actual.Y-want.Y) > 1e-8 || math.Abs(actual.Zoom-want.Zoom) > 1e-8 {
				t.Errorf("Fit All framed a different layout: got %v, want %v", actual, want)
			}
			assertNativeGeometryEqual(t, before, nativeGeometrySnapshot(t, fixture.path))
			if countNativeArrangeHistory(t, fixture.path) != history {
				t.Fatal("restoring or fitting View changed history")
			}
		})
	}
}

func TestNativeSavedViewArrangeUndoRestoresDisplayedPositions(t *testing.T) {
	fixture, geometry, _ := seedSavedViewRestore(t)
	before := nativeGeometrySnapshot(t, fixture.path)
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
	host := committedCanvasBounds(t, tester)
	id := clickNativeArrange(t, d, dispatcher, tester)
	if outcome, ok := d.owner.Outcome(id); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("View Arrange = %+v", outcome)
	}
	after := nativeGeometrySnapshot(t, fixture.path)
	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Undo complete.")
	if d.workspace.Mode != string(workspaceToolbarView) {
		t.Fatalf("same-mode Undo changed View to %q", d.workspace.Mode)
	}
	assertNativeGeometryEqual(t, before, nativeGeometrySnapshot(t, fixture.path))
	for _, row := range geometry[:3] {
		item := findCanvasImage(t, d.workspace.Canvas, row.ImageID)
		assertNativeCardMatchesCanvasGeometry(t, nativeCanvasCardBounds(t, tester, item), host, d.workspace.Viewport, item)
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Redo complete.")
	assertNativeGeometryEqual(t, after, nativeGeometrySnapshot(t, fixture.path))
	for _, row := range geometry[:3] {
		item := findCanvasImage(t, d.workspace.Canvas, row.ImageID)
		assertNativeCardMatchesCanvasGeometry(t, nativeCanvasCardBounds(t, tester, item), host, d.workspace.Viewport, item)
	}
}
