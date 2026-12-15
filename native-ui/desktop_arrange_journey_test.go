package nativeui

import (
	"fmt"
	"math"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeArrangeMatchesWailsFixturesAndRepeatsWithoutHistory(t *testing.T) {
	testCases := []struct {
		name         string
		golden       string
		layoutWidth  string
		groupSpacing string
		wantWidth    float64
		wantSpacing  float64
	}{
		{name: "P1 refinement a-h", golden: "refinement-a.json", wantSpacing: 120},
		{name: "P1 refinement a-b-c-d-x", golden: "refinement-b.json", wantSpacing: 120},
		{name: "Montana varied boxes", golden: "refinement-montana.json", layoutWidth: "2400", groupSpacing: "240", wantWidth: 2400, wantSpacing: 240},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			input := readNativeArrangeGolden(t, testCase.golden)
			fixture := seedNativeArrangeFixture(t, "Native Arrange "+testCase.name, input,
				nativeArrangeFixtureOptions{
					layoutWidth: testCase.layoutWidth, groupSpacing: testCase.groupSpacing,
				})
			if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: 0.65}); err != nil {
				t.Fatal(err)
			}
			curves := &canvasCurveRecorder{}
			desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, curves)
			initialCardBounds := captureNativeCanvasCardBounds(t, desktop, tester, fixture)
			initialCamera := desktop.workspace.Viewport
			calculate := arrangeInput
			calculationCalls := 0
			desktop.arrangeCalculate = func(snapshot *service.LayoutSnapshot, width, spacing float64, center *chronolayout.Point) (
				chronolayout.Input,
				[]service.GeometryUpdate,
				[]service.GeometryUpdate,
				[]service.GeometryUpdate,
				error,
			) {
				calculationCalls++
				return calculate(snapshot, width, spacing, center)
			}
			if fixture.input.Previous != nil {
				t.Fatal("whole-canvas Arrange did not use a fresh layout")
			}
			initialHistory := countNativeArrangeHistory(t, fixture.path)
			firstID := clickNativeArrange(t, desktop, dispatcher, tester)
			firstOutcome, ok := desktop.owner.Outcome(firstID)
			if !ok || firstOutcome.Status != commandSucceeded || firstOutcome.Err != nil {
				t.Fatalf("Arrange outcome = %#v, found=%v", firstOutcome, ok)
			}
			if calculationCalls != 1 {
				t.Fatalf("first Arrange calculations = %d, want one fresh calculation", calculationCalls)
			}
			if result := firstOutcome.Arrange; result == nil || result.Canvas == nil {
				t.Fatalf("Arrange did not refresh the real canvas: %#v", firstOutcome.Arrange)
			}
			if testCase.wantWidth > 0 {
				requireNativeArrangeSettings(t, firstOutcome.Arrange, testCase.wantWidth, testCase.wantSpacing)
			} else {
				host, found := tester.AccessByRole(ui.RoleRegion, "Canvas viewport")
				if !found || math.Abs(firstOutcome.Arrange.LayoutWidth-float64(host.Bounds.W)/desktop.workspace.Viewport.Zoom) > 0.05 {
					t.Fatalf("Arrange did not sample the current canvas width: result=%#v host=%#v found=%v",
						firstOutcome.Arrange, host.Bounds, found)
				}
				requireNativeArrangeSettings(t, firstOutcome.Arrange, firstOutcome.Arrange.LayoutWidth, testCase.wantSpacing)
			}
			if desktop.arrangeStatus != "Arrange complete." {
				t.Fatalf("user-visible arrange status = %q", desktop.arrangeStatus)
			}
			if countNativeArrangeHistory(t, fixture.path) != initialHistory+1 {
				t.Fatal("a changed arrangement did not commit as exactly one history entry")
			}
			assertNativeArrangePositions(t, fixture, fixture.input, firstOutcome.Arrange.LayoutWidth, firstOutcome.Arrange.GroupSpacing, firstOutcome.Arrange.Canvas)
			assertNativeRenderedCurves(t, desktop, tester, fixture, curves)
			firstCardBounds := captureNativeCanvasCardBounds(t, desktop, tester, fixture)
			firstCamera := desktop.workspace.Viewport
			if firstCamera.Zoom != initialCamera.Zoom {
				t.Fatalf("View Arrange changed zoom: %v → %v", initialCamera.Zoom, firstCamera.Zoom)
			}
			for id, bounds := range initialCardBounds {
				bounds.X += float32(firstCamera.X - initialCamera.X)
				bounds.Y += float32(firstCamera.Y - initialCamera.Y)
				initialCardBounds[id] = bounds
			}
			assertNativeCardBoundsEqual(t, initialCardBounds, firstCardBounds)
			firstCurves := curves.snapshot()
			if runtime.GOOS == "linux" {
				writeScreenshot(t, "native-arrange-"+fixtureScreenshotName(testCase.golden), tester.Image())
			}

			firstSnapshot := nativeGeometrySnapshot(t, fixture.path)
			historyAfterFirst := countNativeArrangeHistory(t, fixture.path)
			secondID := clickNativeArrange(t, desktop, dispatcher, tester)
			if secondID == firstID || calculationCalls != 2 {
				t.Fatalf("second Arrange did not run a new command and calculation: firstID=%d secondID=%d calculations=%d",
					firstID, secondID, calculationCalls)
			}
			secondOutcome, ok := desktop.owner.Outcome(secondID)
			if !ok || secondOutcome.Status != commandSucceeded || secondOutcome.Err != nil {
				t.Fatalf("repeat Arrange outcome = %#v, found=%v", secondOutcome, ok)
			}
			if secondOutcome.Arrange == nil || secondOutcome.Arrange.Canvas == nil {
				t.Fatalf("fresh repeat calculation did not produce a canvas result: %#v", secondOutcome.Arrange)
			}
			secondSnapshot := nativeGeometrySnapshot(t, fixture.path)
			if secondSnapshot.Revision != firstSnapshot.Revision {
				t.Fatalf("repeat Arrange changed layout revision: first=%s second=%s", firstSnapshot.Revision, secondSnapshot.Revision)
			}
			if countNativeArrangeHistory(t, fixture.path) != historyAfterFirst {
				t.Fatal("repeat Arrange added a no-op history entry")
			}
			assertNativeGeometryEqual(t, firstSnapshot, secondSnapshot)
			assertNativeArrangePositions(t, fixture, fixture.input, secondOutcome.Arrange.LayoutWidth, secondOutcome.Arrange.GroupSpacing, secondOutcome.Arrange.Canvas)
			assertNativeRenderedCurves(t, desktop, tester, fixture, curves)
			secondCardBounds := captureNativeCanvasCardBounds(t, desktop, tester, fixture)
			assertNativeCardBoundsEqual(t, firstCardBounds, secondCardBounds)
			if secondCurves := curves.snapshot(); !reflect.DeepEqual(firstCurves, secondCurves) {
				t.Fatalf("fresh repeat calculation changed live Bezier curves:\nfirst=%#v\nsecond=%#v", firstCurves, secondCurves)
			}
			desktop, tester = reopenNativeArrangeThroughRecent(t, desktop, fixture, curves)
			assertNativeArrangePositions(t, fixture, fixture.input, secondOutcome.Arrange.LayoutWidth, secondOutcome.Arrange.GroupSpacing, desktop.workspace.Canvas)
			assertNativeRenderedCurves(t, desktop, tester, fixture, curves)
		})
	}
}

func TestNativeArrangeSettingsWrappingNullGeometryAndOrphans(t *testing.T) {
	input := readNativeArrangeGolden(t, "refinement-b.json")
	fixture := seedNativeArrangeFixture(t, "Native Arrange Composite", input, nativeArrangeFixtureOptions{
		additionalNodes: []chronolayout.Node{{ID: "u", Width: 150, Height: 110}, {ID: "v", Width: 150, Height: 110}},
		additionalEdges: []chronolayout.Edge{{ID: "uv", Source: "u", Target: "v", PairingOrder: 5}},
		orphanIDs:       []string{"orphan"},
		unplacedIDs:     map[string]bool{"x": true},
		nullSizeIDs:     map[string]bool{"u": true},
		layoutWidth:     "500",
		groupSpacing:    "180",
	})
	curves := &canvasCurveRecorder{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, curves)
	orphanBefore := fixture.orphans["orphan"]
	beforeSnapshot := nativeGeometrySnapshot(t, fixture.path)
	beforeHistory := countNativeArrangeHistory(t, fixture.path)
	id := clickNativeArrange(t, desktop, dispatcher, tester)
	outcome, ok := desktop.owner.Outcome(id)
	if !ok || outcome.Status != commandSucceeded || outcome.Arrange == nil {
		t.Fatalf("composite Arrange outcome = %#v, found=%v", outcome, ok)
	}
	requireNativeArrangeSettings(t, outcome.Arrange, 500, 180)
	if countNativeArrangeHistory(t, fixture.path) != beforeHistory+1 {
		t.Fatal("composite Arrange did not persist its connected geometry as one operation")
	}
	assertNativeArrangePositions(t, fixture, fixture.input, 500, 180, outcome.Arrange.Canvas)
	projection := expectedNativeArrange(t, fixture.input, 500, 180)
	if len(projection.Components) != 2 {
		t.Fatalf("composite layout components = %d, want two", len(projection.Components))
	}
	firstMaxY := componentMaxY(projection.Components[0])
	secondMinY := componentMinY(projection.Components[1])
	if math.Abs(secondMinY-firstMaxY-180) > 1e-7 {
		t.Fatalf("wrapped component spacing = %.2f, want configured 180: firstMaxY=%.2f secondMinY=%.2f",
			secondMinY-firstMaxY, firstMaxY, secondMinY)
	}
	afterSnapshot := nativeGeometrySnapshot(t, fixture.path)
	orphanAfter := nativeImageByID(t, afterSnapshot, fixture.ids["orphan.png"])
	if !serviceGeometryEqual(orphanBefore, orphanAfter.Geometry) {
		t.Fatalf("orphan geometry changed: before=%#v after=%#v", orphanBefore, orphanAfter.Geometry)
	}
	linkedUnplaced := nativeImageByID(t, beforeSnapshot, fixture.ids["x.png"])
	linkedAfter := nativeImageByID(t, afterSnapshot, fixture.ids["x.png"])
	if linkedUnplaced.Geometry.X != nil || linkedUnplaced.Geometry.Y != nil ||
		linkedAfter.Geometry.X == nil || linkedAfter.Geometry.Y == nil {
		t.Fatalf("linked-but-unplaced image was not arranged: before=%#v after=%#v", linkedUnplaced.Geometry, linkedAfter.Geometry)
	}
	nullSize := nativeImageByID(t, afterSnapshot, fixture.ids["u.png"])
	if nullSize.Geometry.W != nil || nullSize.Geometry.H != nil {
		t.Fatalf("Arrange materialized null display sizes in the database: %#v", nullSize.Geometry)
	}
	assertNativeRenderedCurves(t, desktop, tester, fixture, curves)
}

func TestNativeEmptyGraphDoesNotOfferArrange(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Arrange Empty", chronolayout.Input{}, nativeArrangeFixtureOptions{})
	curves := &canvasCurveRecorder{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800, curves)
	id := clickNativeCanvasMode(t, desktop, dispatcher, tester, "Edit")
	if outcome := finishNativeCanvasMode(t, desktop, dispatcher, tester, id); outcome.Status != commandSucceeded {
		t.Fatalf("could not enter Edit for empty fixture: %+v", outcome)
	}
	button, found := tester.AccessByRole(ui.RoleButton, "Auto Layout")
	if !found || !button.Disabled {
		t.Fatalf("reference empty Canvas kept Auto-arrange enabled: %+v found=%t", button, found)
	}
	before := nativeGeometrySnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)
	tester.Key(ui.Shift, ui.KeyA)
	tester.Frame()
	after := nativeGeometrySnapshot(t, fixture.path)
	if desktop.arrangeCommandID != 0 || before.Revision != after.Revision ||
		countNativeArrangeHistory(t, fixture.path) != history || len(curves.snapshot()) != 0 {
		t.Fatal("an empty Canvas accepted an arrangement")
	}
}

func openCanvasInJourney(tester *ui.Tester) error {
	if _, open := tester.AccessByRole(ui.RoleRegion, "Canvas viewport"); open {
		return nil
	}
	return tester.Click("Canvas")
}

func openNativeArrangeJourney(t *testing.T, path string, width, height int, recorders ...*canvasCurveRecorder) (*Desktop, *queuedDispatcher, *ui.Tester) {
	t.Helper()
	desktop := NewDesktop(nil)
	for _, recorder := range recorders {
		desktop.canvasCurveObserver = recorder.record
	}
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(path)
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.loading }, nil, "native Arrange repository load")
	if desktop.workspace == nil {
		t.Fatal("native Arrange did not load its repository")
	}
	assertRepositoryPathSameFile(t, path, desktop.workspace.Repository.Path)
	tester := ui.NewTester(desktop.View, float32(width), float32(height))
	tester.Frame()
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatalf("open Canvas for native Arrange: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	tester.Frame()
	if desktop.page != canvasPage {
		t.Fatalf("native Arrange page = %d, want Canvas", desktop.page)
	}
	return desktop, dispatcher, tester
}

func clickNativeArrange(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) uint64 {
	t.Helper()
	startNativeAutoArrange(t, desktop, tester)
	tester.Frame()
	id := desktop.arrangeCommandID
	if id == 0 {
		t.Fatalf("Arrange did not submit a serialized repository command: status=%q", desktop.arrangeStatus)
	}
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.arrangeCommandID == id },
		func() { tester.Frame() }, "Arrange result")
	if desktop.arrangeCommandID != 0 {
		t.Fatalf("Arrange command %d was replaced by command %d", id, desktop.arrangeCommandID)
	}
	if _, terminal := desktop.owner.Outcome(id); !terminal {
		t.Fatalf("Arrange command %d did not retain a terminal outcome", id)
	}
	tester.Frame()
	return id
}

func expectedNativeArrange(t *testing.T, input chronolayout.Input, width, spacing float64) chronolayout.Projection {
	t.Helper()
	input.Previous = nil
	input.LayoutWidth = &width
	input.GroupSpacing = &spacing
	projection, err := chronolayout.LayoutChronologicalGraph(input)
	if err != nil {
		t.Fatal(err)
	}
	return projection
}

func assertNativeArrangePositions(
	t *testing.T,
	fixture nativeArrangeFixture,
	input chronolayout.Input,
	width, spacing float64,
	canvas *service.CanvasData,
) {
	t.Helper()
	if canvas == nil {
		t.Fatal("Arrange result did not include a reloaded canvas")
	}
	projection := expectedNativeArrange(t, input, width, spacing)
	want := make(map[string]chronolayout.Box)
	for _, component := range projection.Components {
		for _, box := range component.Boxes {
			want[box.ID] = box
		}
	}
	for id, box := range want {
		image := findCanvasImage(t, canvas, fixture.ids[id+".png"])
		if !image.Placed || image.CanvasX != box.X || image.CanvasY != box.Y {
			t.Errorf("persisted native layout for %s = placed:%t x:%g y:%g; want x:%g y:%g",
				id, image.Placed, image.CanvasX, image.CanvasY, box.X, box.Y)
		}
		w, h := displayedCanvasSize(image)
		if w != box.Width || h != box.Height {
			t.Errorf("displayed native box for %s = %gx%g, want %gx%g", id, w, h, box.Width, box.Height)
		}
	}
}

func findCanvasImage(t *testing.T, canvas *service.CanvasData, id int64) service.ImageInfo {
	t.Helper()
	for _, image := range canvas.Images {
		if image.ID == id {
			return image
		}
	}
	t.Fatalf("reloaded canvas has no image %d", id)
	return service.ImageInfo{}
}

func fixtureScreenshotName(name string) string {
	name = strings.TrimSuffix(name, ".json")
	return strings.ReplaceAll(name, "_", "-")
}

func componentMinY(component chronolayout.Component) float64 {
	minimum := math.Inf(1)
	for _, box := range component.Boxes {
		minimum = math.Min(minimum, box.Y)
	}
	return minimum
}

func componentMaxY(component chronolayout.Component) float64 {
	maximum := math.Inf(-1)
	for _, box := range component.Boxes {
		maximum = math.Max(maximum, box.Y+box.Height)
	}
	return maximum
}

func serviceGeometryEqual(a, b service.GeometryUpdate) bool {
	return a.ImageID == b.ImageID && optionalFloatEqual(a.X, b.X) && optionalFloatEqual(a.Y, b.Y) &&
		optionalFloatEqual(a.W, b.W) && optionalFloatEqual(a.H, b.H)
}

func optionalFloatEqual(a, b *float64) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func assertNativeGeometryEqual(t *testing.T, a, b *service.LayoutSnapshot) {
	t.Helper()
	if len(a.Images) != len(b.Images) {
		t.Fatalf("repeat Arrange changed image count: %d→%d", len(a.Images), len(b.Images))
	}
	for index := range a.Images {
		if a.Images[index].ID != b.Images[index].ID || !serviceGeometryEqual(a.Images[index].Geometry, b.Images[index].Geometry) {
			t.Errorf("repeat Arrange changed image geometry: before=%#v after=%#v", a.Images[index], b.Images[index])
		}
	}
}

func nativeArrangeRecentLabel(repository repoapp.Repository) string {
	return fmt.Sprintf("%s, %s, %d images, %s", repository.Name, repository.Path, repository.ImageCount, repository.OpenedAt)
}

func reopenNativeArrangeThroughRecent(t *testing.T, previous *Desktop, fixture nativeArrangeFixture, recorder *canvasCurveRecorder) (*Desktop, *ui.Tester) {
	t.Helper()
	closeDesktopAndWait(t, previous)
	desktop := NewDesktop(nil)
	if recorder != nil {
		desktop.canvasCurveObserver = recorder.record
	}
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1440), float32(960))
	if len(desktop.recent) != 1 {
		t.Fatalf("fresh window has %d recent repositories, want one", len(desktop.recent))
	}
	label := nativeArrangeRecentLabel(desktop.recent[0])
	if err := tester.Click(label); err != nil {
		t.Fatalf("reopen arranged repository from Recent: %v; label=%q texts=%q", err, label, tester.Texts())
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != fixture.path || desktop.page != canvasPage {
		t.Fatalf("Recent did not reopen a Canvas for %q", fixture.path)
	}
	return desktop, tester
}

func startNativeAutoArrange(t *testing.T, desktop *Desktop, tester *ui.Tester) {
	t.Helper()
	button, found := tester.AccessByRole(ui.RoleButton, "Auto Layout")
	view := desktop.currentCanvasMode() == string(workspaceToolbarView)
	if found == view || found && button.Disabled {
		t.Fatalf("Auto Layout dock state does not match Canvas mode: %+v found=%t View=%t", button, found, view)
	}
	if view {
		// The camera-only View dock hides the control, not its existing keyboard route.
		tester.Key(ui.Shift, ui.KeyA)
	} else if err := tester.Click("Auto Layout"); err != nil {
		t.Fatalf("activate whole-canvas Auto-arrange: %v; texts=%q", err, tester.Texts())
	}
}
