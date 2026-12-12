package nativeui

import (
	"os"
	"reflect"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestCanvasLinkDragThresholdUndoAndReopen(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	camera := d.workspace.Viewport
	fixtureA, fixtureB := fixture.ids["a.png"], fixture.ids["b.png"]
	a, b := canvasLinkFixturePoint(t, tester, fixture, "a.png", false), canvasLinkFixturePoint(t, tester, fixture, "b.png", false)
	host := committedCanvasBounds(t, tester)
	testerClickAtWith(tester, ui.Ctrl, ui.Point{X: a.X + host.X, Y: a.Y + host.Y})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	link := canvasLinkFixtureInput(t, d, tester)

	link(ui.InputPointerDown, a, ui.Ctrl, false)
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	link(inputPointerMove, ui.Point{X: a.X + 4, Y: a.Y}, ui.Ctrl, false)
	if d.canvasPointer.linkStarted() {
		t.Fatal("preview started below the original five-pixel threshold")
	}
	link(inputPointerMove, ui.Point{X: a.X + 3, Y: a.Y + 4}, ui.Ctrl, false)
	if !d.canvasPointer.linkStarted() || d.canvasPointer.start != a {
		t.Fatal("preview did not start at five pixels from the original press")
	}
	link(inputPointerMove, b, ui.Ctrl, false)
	if d.canvasPointer.linkTarget != fixtureB || d.canvasPointer.linkError != "" {
		t.Fatalf("eligible preview target was not recognized: %+v", d.canvasPointer)
	}
	if got := canvasRelationshipFixtureSnapshot(t, fixture.path); !reflect.DeepEqual(got, before) {
		t.Fatal("link preview changed persisted state before release")
	}
	// Wails retains the accepted press's gesture if the modifier is released.
	link(ui.InputPointerUp, b, 0, false)
	awaitCanvasEdit(t, d, dispatcher, tester, "Link relationship complete.")
	linked := canvasRelationshipFixtureSnapshot(t, fixture.path)
	if len(linked.Relationships) != 1 ||
		linked.Relationships[0].SourceImageID != fixtureA || linked.Relationships[0].DerivedImageID != fixtureB {
		t.Fatalf("wrong placed endpoints linked: %+v", linked.Relationships)
	}
	checkCanvasRelationshipState(t, d, fixture.path, before, linked.Relationships, camera)
	clickCanvasRelationshipUndo(t, d, dispatcher, tester)
	checkCanvasRelationshipState(t, d, fixture.path, before, []service.RelationshipInfo{}, camera)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Redo complete.")
	checkCanvasRelationshipState(t, d, fixture.path, before, linked.Relationships, camera)
	recorder := &canvasCurveRecorder{}
	reopened, _, window := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	selectPaintedRelationship(t, reopened, window, recorder, linked.Relationships[0].ID)
	if reopened.workspace.Viewport != camera {
		t.Fatal("link or replay moved the camera")
	}
}

func TestCanvasLinkDragRejectsSelfCycleStaleAndCancel(t *testing.T) {
	fixture, _ := seedCanvasEdgeSelectionFixture(t)
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	a, b := canvasLinkFixturePoint(t, tester, fixture, "a.png", false), canvasLinkFixturePoint(t, tester, fixture, "b.png", false)
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	cursor, err := repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	checkUnchanged := func(layout *service.LayoutSnapshot, history int64) {
		t.Helper()
		if got := canvasRelationshipFixtureSnapshot(t, fixture.path); !reflect.DeepEqual(got, layout) {
			t.Fatalf("rejected gesture changed topology or geometry: %+v", got)
		}
		if got, err := repo.UndoCursor(); err != nil || got != history {
			t.Fatalf("rejected gesture changed history: %d, %v; want %d", got, err, history)
		}
	}
	for _, test := range []struct {
		from, to ui.Point
		status   string
	}{
		{a, ui.Point{X: a.X + 8, Y: a.Y}, "An image cannot be related to itself."},
		{b, a, "This relationship creates a cycle."},
		{a, b, "This relationship already exists."},
	} {
		link := canvasLinkFixtureInput(t, d, tester)
		link(ui.InputPointerDown, test.from, ui.Super, false)
		// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
		link(inputPointerMove, test.to, ui.Super, false)
		if d.canvasPointer.linkError != test.status {
			t.Fatalf("drop preview missing rejection: got %q, want %q", d.canvasPointer.linkError, test.status)
		}
		link(ui.InputPointerUp, test.to, ui.Super, false)
		if !tester.HasText(test.status) || d.arrangeCommandID != 0 {
			t.Fatalf("rejected link did not show status or queued a write: %q", d.arrangeStatus)
		}
		checkUnchanged(before, cursor)
	}

	link := canvasLinkFixtureInput(t, d, tester)
	link(ui.InputPointerDown, b, ui.Ctrl, false)
	link(inputPointerMove, a, ui.Ctrl, false)
	link(ui.InputPointerUp, a, ui.Ctrl, true)
	if d.canvasPointer.linkStarted() || d.arrangeCommandID != 0 {
		t.Fatal("canceled capture retained a preview or queued a mutation")
	}
	checkUnchanged(before, cursor)

	// Reload the empty graph, then change unrelated geometry between
	// the accepted press and release of an otherwise valid link.
	if err := (&service.ImageService{}).UnlinkSources(fixture.path, []int64{before.Relationships[0].ID}); err != nil {
		t.Fatal(err)
	}
	d.openRepository(fixture.path)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	link = canvasLinkFixtureInput(t, d, tester)
	link(ui.InputPointerDown, a, ui.Ctrl, false)
	link(inputPointerMove, b, ui.Ctrl, false)
	if err := (&service.ImageService{}).SetPosition(fixture.path, fixture.ids["b.png"], 365, 203); err != nil {
		t.Fatal(err)
	}
	current := canvasRelationshipFixtureSnapshot(t, fixture.path)
	cursor, err = repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	link(ui.InputPointerUp, b, ui.Ctrl, false)
	awaitCanvasEdit(t, d, dispatcher, tester, "Link relationship failed: stale layout revision")
	checkUnchanged(current, cursor)
}

func TestCanvasLinkDragRejectsFileLostAfterPreview(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	a := canvasLinkFixturePoint(t, tester, fixture, "a.png", false)
	b := canvasLinkFixturePoint(t, tester, fixture, "b.png", false)
	api := &service.ImageService{}
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	target, err := api.GetImage(fixture.path, fixture.ids["b.png"])
	if err != nil {
		t.Fatal(err)
	}
	link := canvasLinkFixtureInput(t, d, tester)
	link(ui.InputPointerDown, a, ui.Ctrl, false)
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	link(inputPointerMove, b, ui.Ctrl, false)
	if d.canvasPointer.linkTarget != target.ID || d.canvasPointer.linkError != "" {
		t.Fatal("fixture target was not eligible while its source file existed")
	}
	if err := os.Remove(target.FilePath); err != nil {
		t.Fatal(err)
	}
	link(ui.InputPointerUp, b, ui.Ctrl, false)
	awaitCanvasEdit(t, d, dispatcher, tester, "Link relationship failed: relationship endpoint is unavailable")
	if got := canvasRelationshipFixtureSnapshot(t, fixture.path); !reflect.DeepEqual(got, before) {
		t.Fatalf("missing target changed topology or geometry: %+v", got)
	}
}

func TestCanvasLinkReleaseCannotWriteBehindStandalonePromptLibrary(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	a := canvasLinkFixturePoint(t, tester, fixture, "a.png", false)
	b := canvasLinkFixturePoint(t, tester, fixture, "b.png", false)
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	cursor, err := repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	action := canvasLinkFixtureAction(t, d, tester)
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	if !action(surfaceInput{Kind: ui.InputPointerDown, X: a.X, Y: a.Y, Mods: ui.Ctrl}) ||
		!action(surfaceInput{Kind: inputPointerMove, X: b.X, Y: b.Y, Mods: ui.Ctrl}) ||
		!d.canvasPointer.linkStarted() || d.canvasPointer.linkTarget != fixture.ids["b.png"] {
		t.Fatal("fixture did not capture an eligible link before opening the modal")
	}
	// Open the real command palette without another pointer press, so the
	// test retains the previously captured Canvas action.
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	openPaletteCommand(t, tester, "open prompt library")
	awaitPromptLibraryLoaded(t, d, dispatcher, tester)
	if _, open := tester.AccessByRole(ui.RoleDialog, "Prompt library"); !open || d.inspector != nil {
		t.Fatal("standalone Prompt Library did not mount")
	}
	if action(surfaceInput{Kind: ui.InputPointerUp, X: b.X, Y: b.Y, Mods: ui.Ctrl}) {
		t.Fatal("old Canvas callback accepted a release behind Prompt Library")
	}
	if d.arrangeCommandID != 0 || d.selectedID != 0 || len(d.selectedCanvasEdges) != 0 || !d.promptLibrary.open {
		t.Fatalf("captured release changed modal or selection: pending=%d asset=%d edges=%v modal=%v",
			d.arrangeCommandID, d.selectedID, d.selectedCanvasEdges, d.promptLibrary.open)
	}
	if got := canvasRelationshipFixtureSnapshot(t, fixture.path); !reflect.DeepEqual(got, before) {
		t.Fatal("captured release changed persisted Canvas behind modal")
	}
	if got, err := repo.UndoCursor(); err != nil || got != cursor {
		t.Fatalf("captured release changed history: %d, %v; want %d", got, err, cursor)
	}
}

func canvasLinkFixturePoint(t *testing.T, window *ui.Tester, fixture nativeArrangeFixture, name string, selected bool) ui.Point {
	t.Helper()
	card := canvasPointerCard(t, window, fixture, name, selected)
	host := committedCanvasBounds(t, window)
	return ui.Point{X: card.X + card.W/2 - host.X, Y: card.Y + card.H/2 - host.Y}
}

func canvasLinkFixtureInput(t *testing.T, d *Desktop, window *ui.Tester) func(ui.InputKind, ui.Point, ui.Modifiers, bool) {
	t.Helper()
	action := canvasLinkFixtureAction(t, d, window)
	return func(kind ui.InputKind, point ui.Point, mods ui.Modifiers, cancel bool) {
		t.Helper()
		if !action(surfaceInput{Kind: kind, X: point.X, Y: point.Y, Mods: mods, Canceled: cancel}) {
			t.Fatalf("production Canvas did not route link event: kind=%v point=%+v mods=%v", kind, point, mods)
		}
	}
}

func canvasLinkFixtureAction(t *testing.T, d *Desktop, window *ui.Tester) func(surfaceInput) bool {
	t.Helper()
	// MyGo Tester's held Press/Move methods send events with zero modifiers.
	// Capture the exact native host callback on a Tester frame and send the
	// held events through it, using the real displayed SQLite Canvas boxes.
	var action func(surfaceInput, []displayedCanvasBox) bool
	adapter := ui.NewTester(func() {
		d.runOnUI(func() { action = d.canvasPointerActionOnUI() })
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	}, float32(300), float32(300))
	adapter.Frame()
	workspace := d.workspace
	host := committedCanvasBounds(t, window)
	width := workspaceCanvasLayoutWidth(workspace, float64(host.W)/workspace.Viewport.Zoom)
	boxes := displayedCanvasBoxesForMode(workspace.Canvas.Images, workspace.Canvas.Relationships, workspace.Mode,
		workspace.Viewport, width, workspaceCanvasGroupSpacing(workspace))
	return func(event surfaceInput) bool {
		accepted := action != nil && action(event, boxes)
		window.Frame()
		return accepted
	}
}
