package nativeui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestCanvasEditAlignSelectionUndoRedoAndReopen(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Canvas alignment", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 110, Height: 85}, {ID: "c", Width: 120, Height: 95}},
		Edges: []chronolayout.Edge{{ID: "ac", Source: "a", Target: "c"}},
	}, nativeArrangeFixtureOptions{nullSizeIDs: map[string]bool{"b": true}})
	api := &service.ImageService{}
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
	for i, box := range [][2]float64{{-150, 40}, {45, 85}, {405, 180}} {
		if err := api.SetPosition(fixture.path, ids[i], box[0], box[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	camera := service.Viewport{X: 200, Y: 96, Zoom: 1.25}
	if err := api.SetViewport(fixture.path, camera); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	original := mustAlignmentGeometry(t, api, fixture.path, ids)
	edges := slices.Clone(d.workspace.Canvas.Relationships)
	history := countNativeArrangeHistory(t, fixture.path)
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	b := canvasPointerCard(t, tester, fixture, "b.png", false)
	tester.ClickAt(a.X+a.W/2, a.Y+a.H/2)
	if _, ok := tester.AccessByRole(ui.RoleButton, "Align horizontally"); ok {
		t.Fatal("align control should not appear for one selected card")
	}
	tester.ClickAtWith(ui.Shift, b.X+b.W/2, b.Y+b.H/2)
	canvasPointerCard(t, tester, fixture, "a.png", true)
	canvasPointerCard(t, tester, fixture, "b.png", true)

	// An unrelated file arriving after open must not get discovered by Align.
	unselected := filepath.Join(fixture.path, "outside alignment.png")
	if err := os.WriteFile(unselected, []byte("unrelated media"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Align horizontally"); err != nil {
		t.Fatal(err)
	}
	awaitCanvasEdit(t, d, dispatcher, tester, "Align horizontally complete.")
	row := slices.Clone(original)
	y := float64(63) // Mean 62.5; no change to either top-left X or stored size.
	row[0].Y, row[1].Y = &y, &y
	assertAlignmentGeometry(t, api, fixture.path, ids, row)
	assets, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "all"})
	if err != nil || slices.ContainsFunc(assets, func(asset service.LibraryRow) bool { return asset.FilePath == unselected }) {
		t.Fatalf("alignment discovered an unrelated file: %v", err)
	}
	if err := os.Remove(unselected); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Align horizontally"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if d.arrangeCommandID != 0 || countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("repeating a no-op alignment queued a write or created history")
	}

	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("align vertically")
	tester.Key(0, ui.KeyEnter)
	awaitCanvasEdit(t, d, dispatcher, tester, "Align vertically complete.")
	column := slices.Clone(row)
	x := float64(-52) // Mean -52.5; JavaScript rounds half ties toward +infinity.
	column[0].X, column[1].X = &x, &x
	assertAlignmentGeometry(t, api, fixture.path, ids, column)
	if countNativeArrangeHistory(t, fixture.path) != history+2 {
		t.Fatal("each multi-card alignment must create exactly one history entry")
	}

	for _, step := range []struct {
		action string
		want   []service.GeometryUpdate
	}{{"Undo", row}, {"Undo", original}, {"Redo", row}, {"Redo", column}} {
		if err := tester.Click(step.action); err != nil {
			t.Fatal(err)
		}
		awaitCanvasEdit(t, d, dispatcher, tester, step.action+" complete.")
		assertAlignmentGeometry(t, api, fixture.path, ids, step.want)
	}
	reopened, _, _ := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	if d.workspace.Viewport != camera || reopened.workspace.Viewport != camera ||
		!slices.Equal(edges, d.workspace.Canvas.Relationships) || !slices.Equal(edges, reopened.workspace.Canvas.Relationships) {
		t.Fatal("alignment or its history changed the camera or relationships")
	}
	assertAlignmentGeometry(t, api, fixture.path, ids, column)
}

func TestCanvasEditAlignmentRejectsStaleLayout(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	b := canvasPointerCard(t, tester, fixture, "b.png", false)
	tester.ClickAt(a.X+a.W/2, a.Y+a.H/2)
	tester.ClickAtWith(ui.Shift, b.X+b.W/2, b.Y+b.H/2)

	api := &service.ImageService{}
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
	if err := api.SetPosition(fixture.path, ids[2], 430, 120); err != nil {
		t.Fatal(err)
	}
	external := mustAlignmentGeometry(t, api, fixture.path, ids)
	revision, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	if err := tester.Click("Align vertically"); err != nil {
		t.Fatal(err)
	}
	awaitCanvasEdit(t, d, dispatcher, tester, "Align vertically failed: stale layout revision")
	assertAlignmentGeometry(t, api, fixture.path, ids, external)
	if d.workspace.Canvas.Layout.Revision != revision.Revision || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("stale alignment failed to reconcile or wrote history")
	}
}

func mustAlignmentGeometry(t *testing.T, api *service.ImageService, path string, ids []int64) []service.GeometryUpdate {
	t.Helper()
	got, err := api.GetGeometry(path, ids)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func assertAlignmentGeometry(t *testing.T, api *service.ImageService, path string, ids []int64, want []service.GeometryUpdate) {
	t.Helper()
	if got := mustAlignmentGeometry(t, api, path, ids); !reflect.DeepEqual(got, want) {
		t.Fatalf("alignment geometry %#v does not match %#v", got, want)
	}
}
