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

func TestCanvasEditArrangeSubgraphMatchesWailsAndReplays(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Arrange subgraph", chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "a", Width: 100, Height: 80}, {ID: "b", Width: 120, Height: 70},
			{ID: "c", Width: 110, Height: 60}, {ID: "d", Width: 130, Height: 110}, {ID: "e", Width: 90, Height: 60},
		},
		Edges: []chronolayout.Edge{
			{ID: "ab", Source: "a", Target: "b"}, {ID: "bd", Source: "b", Target: "d"}, {ID: "dc", Source: "d", Target: "c"},
		},
	}, nativeArrangeFixtureOptions{})
	api := &service.ImageService{}
	names := []string{"a.png", "b.png", "c.png", "d.png", "e.png"}
	ids := make([]int64, len(names))
	for i, point := range [][2]float64{{20, 30}, {280, 30}, {530, 30}, {70, 200}, {40, 160}} {
		ids[i] = fixture.ids[names[i]]
		if err := api.SetPosition(fixture.path, ids[i], point[0], point[1]); err != nil {
			t.Fatal(err)
		}
	}
	settings := map[string]string{
		canvasModeSetting:                   string(workspaceToolbarEdit),
		canvasProjectionGroupSpacingSetting: "180",
		arrangeGroupSpacingSetting:          "240",
		canvasViewLayoutWidthSetting:        "1600",
	}
	seedNativeRepositorySettings(t, fixture.path, settings)
	camera := service.Viewport{X: 40, Y: 30, Zoom: 1.1}
	if err := api.SetViewport(fixture.path, camera); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1400, 960)
	original := mustAlignmentGeometry(t, api, fixture.path, ids)
	edges := slices.Clone(d.workspace.Canvas.Relationships)
	history := countNativeArrangeHistory(t, fixture.path)
	for i, name := range names[:3] {
		box := canvasPointerCard(t, tester, fixture, name, false)
		mods := ui.Shift
		if i == 0 {
			mods = 0
		}
		testerClickAtWith(tester, mods, ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
	}
	unselected := filepath.Join(fixture.path, "Do not discover.png")
	if err := os.WriteFile(unselected, []byte("unrelated fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertNoDiscovery := func() {
		t.Helper()
		rows, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "all"})
		if err != nil || slices.ContainsFunc(rows, func(row service.LibraryRow) bool { return row.FilePath == unselected }) {
			t.Fatalf("selection arrange or history discovered outside the selection: %v", err)
		}
	}
	if err := tester.Click("Arrange Subgraph"); err != nil {
		t.Fatal(err)
	}
	awaitCanvasEdit(t, d, dispatcher, tester, "Arrange selection complete.")
	want := slices.Clone(original)
	// Pinned Wails raw Sugiyama + placeCluster: a→b is the only internal
	// edge, c is loose, and the two obstacle extrema come from different cards.
	for i, point := range [][2]float64{{40, 370}, {200, 375}, {40, 510}} {
		want[i].X, want[i].Y = &point[0], &point[1]
	}
	assertAlignmentGeometry(t, api, fixture.path, ids, want)
	assertNoDiscovery()
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("subgraph must add one history step for the selected batch")
	}
	for _, step := range []struct {
		action string
		want   []service.GeometryUpdate
	}{{"Undo", original}, {"Redo", want}} {
		mods := ui.Cmd
		if step.action == "Redo" {
			mods |= ui.Shift
		}
		tester.Key(mods, ui.KeyZ)
		awaitCanvasEdit(t, d, dispatcher, tester, step.action+" complete.")
		assertAlignmentGeometry(t, api, fixture.path, ids, step.want)
		assertNoDiscovery()
	}
	if err := os.Remove(unselected); err != nil {
		t.Fatal(err)
	}
	reopened, _, _ := openNativeArrangeJourney(t, fixture.path, 1400, 960)
	for _, w := range []*WorkspaceData{d.workspace, reopened.workspace} {
		if w.Viewport != camera || w.Mode != string(workspaceToolbarEdit) || w.GroupSpacing != 180 || w.ConfiguredGroupSpacing != 240 ||
			!reflect.DeepEqual(w.Canvas.Relationships, edges) {
			t.Fatalf("subgraph or replay changed camera=%+v, mode=%q, spacing=%v/%v or edges=%+v",
				w.Viewport, w.Mode, w.GroupSpacing, w.ConfiguredGroupSpacing, w.Canvas.Relationships)
		}
	}
	assertNativeProjectionSettings(t, &service.SettingsService{}, fixture.path, settings)
	assertAlignmentGeometry(t, api, fixture.path, ids, want)
}

func TestCanvasEditArrangeSubgraphRejectsStaleRevision(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	b := canvasPointerCard(t, tester, fixture, "b.png", false)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	if _, ok := tester.AccessByRole(ui.RoleButton, "Arrange Subgraph"); ok {
		t.Fatal("subgraph control appeared for one card")
	}
	api := &service.ImageService{}
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
	initial := mustAlignmentGeometry(t, api, fixture.path, ids)
	initialHistory := countNativeArrangeHistory(t, fixture.path)
	initialRevision := d.workspace.Canvas.Layout.Revision
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("auto-arrange selection")
	if option, ok := tester.AccessByRole(ui.RoleListItem, "Auto-arrange selection"); !ok || option.Disabled {
		t.Fatalf("single-card palette action must be enabled: %+v, found=%t", option, ok)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.palette.Open || d.arrangeCommandID != 0 {
		t.Fatal("single-card palette action must close without queuing geometry")
	}
	assertAlignmentGeometry(t, api, fixture.path, ids, initial)
	current, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil || current.Revision != initialRevision || countNativeArrangeHistory(t, fixture.path) != initialHistory {
		t.Fatalf("single-card action changed layout or history: %v", err)
	}
	testerClickAtWith(tester, ui.Shift, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	if err := api.SetPosition(fixture.path, ids[2], 440, 120); err != nil {
		t.Fatal(err)
	}
	external := mustAlignmentGeometry(t, api, fixture.path, ids)
	revision, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	history := countNativeArrangeHistory(t, fixture.path)

	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("auto-arrange selection")
	tester.Key(0, ui.KeyEnter)
	awaitCanvasEdit(t, d, dispatcher, tester, "Arrange selection failed: stale layout revision")
	assertAlignmentGeometry(t, api, fixture.path, ids, external)
	if d.workspace.Canvas.Layout.Revision != revision.Revision || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("rejected subgraph failed to reconcile or wrote history")
	}
}
