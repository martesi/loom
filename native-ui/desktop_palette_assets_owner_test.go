package nativeui

import (
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativePaletteFindUsesActiveCanvasSelection(t *testing.T) {
	for _, scope := range []struct {
		name   string
		closed bool
	}{
		{"visible Assets", false},
		{"closed Assets", true},
	} {
		t.Run(scope.name, func(t *testing.T) {
			for _, dispatch := range []string{"stale action"} {
				t.Run(dispatch, func(t *testing.T) {
					d, _, tester, fixture := openCanvasPointerFixture(t)
					tester.Resize(float32(1200), float32(800))
					tester.Frame()
					a, b := fixture.ids["a.png"], fixture.ids["b.png"]
					clickCanvasAsset(t, tester, d, a, "a.png")
					expectWorkspaceActionAvailability(t, d, tester, "Find in Assets", true)
					expectWorkspaceActionAvailability(t, d, tester, "Locate in Assets", true)
					openCatalogDrawer(t, tester)
					clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
					if scope.closed {
						tester.Key(ui.Cmd, ui.KeyB)
						tester.Frame()
					}
					if !d.canvasSelectionUsesAssetsOnUI() || d.selectedID != a ||
						!slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) ||
						d.drawerAssetsVisibleOnUI() == scope.closed {
						t.Fatal("fixture did not give Assets ownership of a different item")
					}

					recent := slices.Clone(d.paletteRecentIDs)
					runInTestWorkspace(t, d, tester, func() {
						d.runPaletteActionOnUI("find-in-assets")
						d.runPaletteActionOnUI("locate-selection")
					})
					if !d.canvasSelectionUsesAssetsOnUI() || d.selectedID != a ||
						!slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) ||
						d.drawerAssetsVisibleOnUI() == scope.closed || !slices.Equal(d.paletteRecentIDs, recent) {
						t.Fatal("reveal changed Assets selection, drawer state, or Recent")
					}
				})
			}
		})
	}
}

func TestNativePaletteFindRevealsExplicitCanvasSelection(t *testing.T) {
	fixture, _ := seedCanvasMultiEdgeFixture(t)
	recorder := &canvasCurveRecorder{}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800, recorder)
	a := fixture.ids["a.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	runWorkspaceCommand(t, d, tester, "locate-selection")
	assertPaletteRevealedDrawerAsset(t, d, tester, a, "a.png")

	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	edge := canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships[1]
	selectPaintedRelationship(t, d, tester, recorder, edge.ID)
	runWorkspaceCommand(t, d, tester, "go-to-derived")
	if d.selectedID != edge.DerivedImageID || d.canvasSelectionUsesAssetsOnUI() ||
		d.drawerAssetsVisibleOnUI() {
		t.Fatal("Go to derived did not select the exact endpoint in Canvas")
	}
	runWorkspaceCommand(t, d, tester, "find-in-assets")
	assertPaletteRevealedDrawerAsset(t, d, tester, edge.DerivedImageID, "c.png")
}

func TestNativePaletteLocateCentersDisplayedCardWithoutChangingLayout(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	api := &service.ImageService{}
	start := service.Viewport{X: 70, Y: 90, Zoom: 2}
	d.changeCamera(start)
	awaitCurrentCamera(t, d, dispatcher, tester, api, start)
	id := fixture.ids["a.png"]
	ids := []int64{id, fixture.ids["b.png"], fixture.ids["c.png"]}
	before, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	history := countNativeArrangeHistory(t, fixture.path)

	clickCanvasAsset(t, tester, d, id, "a.png")
	runWorkspaceCommand(t, d, tester, "find-in-assets")
	assertPaletteRevealedDrawerAsset(t, d, tester, id, "a.png")
	if d.workspace.Viewport != start {
		t.Fatal("Find in Assets moved the Canvas")
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()

	clickCanvasAsset(t, tester, d, id, "a.png")
	tester.Key(ui.Shift, ui.KeyRight)
	card := canvasPointerCard(t, tester, fixture, "a.png", true)
	host := committedCanvasBounds(t, tester)
	want := service.Viewport{
		X:    start.X + float64(host.X+host.W/2-card.X-card.W/2),
		Y:    start.Y + float64(host.Y+host.H/2-card.Y-card.H/2),
		Zoom: start.Zoom,
	}
	runWorkspaceCommand(t, d, tester, "locate-selection")
	assertPaletteRevealedDrawerAsset(t, d, tester, id, "a.png")
	if d.workspace.Viewport != want {
		t.Fatalf("Locate did not center the displayed card: got %+v; want %+v", d.workspace.Viewport, want)
	}
	awaitCurrentCamera(t, d, dispatcher, tester, api, want)
	after, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after, before) || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("Locate changed stored image geometry or undo history")
	}
}
