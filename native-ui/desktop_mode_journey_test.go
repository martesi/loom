package nativeui

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeModeTransitionPersistsWailsLayoutsAndSingleCamera(t *testing.T) {
	input := chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "a", Width: 100, Height: 60}, {ID: "b", Width: 130, Height: 80},
			{ID: "c", Width: 90, Height: 50}, {ID: "d", Width: 140, Height: 70},
		},
		Edges: []chronolayout.Edge{
			{ID: "ab", Source: "a", Target: "b", PairingOrder: 1},
			{ID: "cd", Source: "c", Target: "d", PairingOrder: 2},
		},
	}
	fixture := seedNativeArrangeFixture(t, "Native Edit View Transition", input, nativeArrangeFixtureOptions{
		orphanIDs:   []string{"loose-placed", "loose-unplaced"},
		unplacedIDs: map[string]bool{"loose-unplaced": true},
	})
	viewport := service.Viewport{X: 12, Y: -8, Zoom: 0.65}
	if err := (&service.ImageService{}).SetViewport(fixture.path, viewport); err != nil {
		t.Fatal(err)
	}
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, "invalid"); err != nil {
		t.Fatal(err)
	}
	initial := nativeGeometrySnapshot(t, fixture.path)
	initialHistory := countNativeArrangeHistory(t, fixture.path)
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	writeScreenshot(t, "native-mode-view-startup", tester.Image())
	assertModeToggleState(t, tester, "view")
	if desktop.workspace.Mode != "view" {
		t.Fatalf("invalid saved canvas_mode restored %q, want default View", desktop.workspace.Mode)
	}
	assertCanvasCards(t, tester, fixture, []string{"a", "b", "c", "d"}, []string{"loose-placed", "loose-unplaced"})
	assertNativeGeometryEqual(t, initial, nativeGeometrySnapshot(t, fixture.path))
	if countNativeArrangeHistory(t, fixture.path) != initialHistory {
		t.Fatal("opening Canvas ran an unsolicited mode arrangement")
	}

	editCommand := clickNativeCanvasMode(t, desktop, dispatcher, tester, "edit")
	if result, ok := desktop.owner.Outcome(editCommand); !ok || result.Status != commandSucceeded || result.Mode == nil {
		t.Fatalf("View-to-Edit command outcome = %#v found=%t", result, ok)
	}
	assertModeToggleState(t, tester, "edit")
	if desktop.workspace.Mode != "edit" {
		t.Fatalf("Edit mode state = %q", desktop.workspace.Mode)
	}
	if countNativeArrangeHistory(t, fixture.path) != initialHistory+1 {
		t.Fatal("Edit did not save its displayed geometry as one history operation")
	}
	editSnapshot := nativeGeometrySnapshot(t, fixture.path)
	editHost := committedCanvasBounds(t, tester)
	expectedEdit, err := layoutCanvasMode(initial, "edit", float64(editHost.W)/viewport.Zoom, arrangeDefaultGroupSpacing)
	if err != nil {
		t.Fatal(err)
	}
	assertModeGeometry(t, editSnapshot, expectedEdit)
	looseBoxes := modeBoxesForIDs(t, expectedEdit, fixture.ids["loose-placed.png"], fixture.ids["loose-unplaced.png"])
	looseBounds := modeBounds(looseBoxes)
	if math.Abs((looseBounds.left+looseBounds.right)/2) > 1e-8 || math.Abs((looseBounds.top+looseBounds.bottom)/2) > 1e-8 {
		t.Fatalf("Edit loose-node bounds are not centered at origin: %#v", looseBounds)
	}
	for _, componentIDs := range [][]int64{
		{fixture.ids["a.png"], fixture.ids["b.png"]},
		{fixture.ids["c.png"], fixture.ids["d.png"]},
	} {
		component := modeBoxesForIDs(t, expectedEdit, componentIDs...)
		if clearance := rectangleClearance(looseBounds, modeBounds(component)); clearance < modeLooseStageClearance-1e-7 {
			t.Errorf("Edit linked component clearance = %.9g, want at least 120", clearance)
		}
	}
	assertCanvasCards(t, tester, fixture, []string{"a", "b", "c", "d", "loose-placed", "loose-unplaced"}, nil)
	assertHeldZoomCenter(t, desktop.workspace.Viewport, viewport.Zoom, looseBounds, editHost)
	if stored, err := (&service.ImageService{}).GetViewport(fixture.path); err != nil || stored == nil || *stored != desktop.workspace.Viewport {
		t.Fatalf("Edit center did not persist through the shared canvas_viewport: stored=%#v err=%v live=%#v", stored, err, desktop.workspace.Viewport)
	}

	if err := tester.Click(fmt.Sprintf("loose-placed.png · %d", fixture.ids["loose-placed.png"])); err != nil {
		t.Fatalf("select loose card in Edit: %v; texts=%q", err, tester.Texts())
	}
	if desktop.selectedID != fixture.ids["loose-placed.png"] {
		t.Fatalf("Edit card selection = %d, want placed loose image %d", desktop.selectedID, fixture.ids["loose-placed.png"])
	}
	beforeViewHistory := countNativeArrangeHistory(t, fixture.path)
	viewHost := committedCanvasBounds(t, tester)
	viewSnapshot := nativeGeometrySnapshot(t, fixture.path)
	viewWidth := float64(viewHost.W) / desktop.workspace.Viewport.Zoom
	expectedView, err := layoutCanvasMode(viewSnapshot, "view", viewWidth, arrangeDefaultGroupSpacing)
	if err != nil {
		t.Fatal(err)
	}
	viewCommand := clickNativeCanvasMode(t, desktop, dispatcher, tester, "view")
	if result, ok := desktop.owner.Outcome(viewCommand); !ok || result.Status != commandSucceeded || result.Mode == nil {
		t.Fatalf("Edit-to-View command outcome = %#v found=%t", result, ok)
	}
	assertModeToggleState(t, tester, "view")
	if desktop.workspace.Mode != "view" || desktop.selectedID != 0 {
		t.Fatalf("View transition mode/selection = %q/%d; want view/cleared", desktop.workspace.Mode, desktop.selectedID)
	}
	if value, err := settings.Get(fixture.path, canvasModeSetting); err != nil || value != "view" {
		t.Fatalf("persisted canvas_mode = %q err=%v, want view", value, err)
	}
	if countNativeArrangeHistory(t, fixture.path) != beforeViewHistory+1 {
		t.Fatal("View transition did not save one fresh linked geometry operation")
	}
	assertModeGeometry(t, nativeGeometrySnapshot(t, fixture.path), expectedView)
	assertCanvasCards(t, tester, fixture, []string{"a", "b", "c", "d"}, []string{"loose-placed", "loose-unplaced"})
	viewBounds := modeBounds(expectedView)
	assertHeldZoomCenter(t, desktop.workspace.Viewport, viewport.Zoom, viewBounds, committedCanvasBounds(t, tester))
	if stored, err := (&service.ImageService{}).GetViewport(fixture.path); err != nil || stored == nil || *stored != desktop.workspace.Viewport {
		t.Fatalf("View center did not persist through the shared camera setting: stored=%#v err=%v live=%#v", stored, err, desktop.workspace.Viewport)
	}
	finalViewSnapshot := nativeGeometrySnapshot(t, fixture.path)
	writeScreenshot(t, "native-mode-view-transition", tester.Image())

	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("return to Recent: %v", err)
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if len(desktop.recent) != 1 {
		t.Fatalf("Recent has %d rows, want the transitioned repository", len(desktop.recent))
	}
	label := nativeArrangeRecentLabel(desktop.recent[0])
	if err := tester.Click(label); err != nil {
		t.Fatalf("reopen transitioned repository: %v", err)
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Mode != "view" || desktop.workspace.Viewport != *mustGetNativeViewport(t, fixture.path) {
		t.Fatalf("Recent reopen restored mode/camera = %#v, want persisted View and shared viewport", desktop.workspace)
	}
	if err := tester.Click("Canvas"); err != nil {
		t.Fatalf("reopen Canvas: %v", err)
	}
	tester.Frame()
	assertModeToggleState(t, tester, "view")
	assertCanvasCards(t, tester, fixture, []string{"a", "b", "c", "d"}, []string{"loose-placed", "loose-unplaced"})
	assertNativeGeometryEqual(t, finalViewSnapshot, nativeGeometrySnapshot(t, fixture.path))
}

func TestNativeModeStartupRestoresSavedEditWithoutArranging(t *testing.T) {
	input := chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 120, Height: 80}, {ID: "b", Width: 90, Height: 60}},
		Edges: []chronolayout.Edge{{ID: "ab", Source: "a", Target: "b", PairingOrder: 1}},
	}
	fixture := seedNativeArrangeFixture(t, "Native Saved Edit Startup", input, nativeArrangeFixtureOptions{
		orphanIDs: []string{"loose"}, unplacedIDs: map[string]bool{"loose": true},
	})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	before := nativeGeometrySnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)
	viewport := service.Viewport{X: 77, Y: -31, Zoom: 0.42}
	if err := (&service.ImageService{}).SetViewport(fixture.path, viewport); err != nil {
		t.Fatal(err)
	}
	desktop, _, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	assertModeToggleState(t, tester, "edit")
	if desktop.workspace.Mode != "edit" || desktop.workspace.Viewport != viewport {
		t.Fatalf("startup restored mode/camera = %q/%#v, want edit/%#v", desktop.workspace.Mode, desktop.workspace.Viewport, viewport)
	}
	assertNativeGeometryEqual(t, before, nativeGeometrySnapshot(t, fixture.path))
	if countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("restoring saved Edit mode wrote geometry or history")
	}
}

func clickNativeCanvasMode(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, target string) uint64 {
	t.Helper()
	return waitForNativeCanvasMode(t, desktop, dispatcher, tester, startNativeCanvasMode(t, desktop, tester, target))
}

func clickNativeCanvasModeByKeyboard(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, target string) uint64 {
	t.Helper()
	return waitForNativeCanvasMode(t, desktop, dispatcher, tester, startNativeCanvasModeWithKeyboard(t, desktop, tester, target))
}

func waitForNativeCanvasMode(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, id uint64) uint64 {
	t.Helper()
	awaitCommand(t, desktop.owner, id)
	for attempts := 0; attempts < 5 && desktop.modeCommandID == id; attempts++ {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	if desktop.modeCommandID != 0 {
		t.Fatalf("mode transition %d did not reconcile: %q", id, desktop.modeStatus)
	}
	if cameraID := desktop.cameraCommandID; cameraID != 0 {
		awaitCommand(t, desktop.owner, cameraID)
		for attempts := 0; attempts < 5 && desktop.cameraStatus != "Camera saved."; attempts++ {
			awaitUpdate(t, dispatcher)()
			tester.Frame()
		}
	}
	tester.Frame()
	return id
}

func clickNativeCanvasReload(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) commandOutcome {
	t.Helper()
	desktop.owner.mu.Lock()
	beforeID := desktop.owner.nextID
	desktop.owner.mu.Unlock()
	if err := tester.Click("Reload canvas"); err != nil {
		t.Fatalf("activate authoritative canvas reload: %v", err)
	}
	tester.Frame()
	id := desktop.modeCommandID
	if id == 0 {
		id, _ = latestAcceptedModeCommand(desktop.owner, beforeID)
	}
	if id == 0 {
		t.Fatal("authoritative canvas reload did not enqueue an owned command")
	}
	awaitCommand(t, desktop.owner, id)
	for attempts := 0; attempts < 8 && desktop.modeCommandID == id; attempts++ {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	if desktop.modeCommandID == id {
		t.Fatalf("authoritative canvas reload %d did not reconcile: %q", id, desktop.modeStatus)
	}
	tester.Frame()
	result, found := desktop.owner.Outcome(id)
	if !found {
		t.Fatalf("authoritative canvas reload %d has no retained outcome", id)
	}
	return result
}

func startNativeCanvasMode(t *testing.T, desktop *Desktop, tester *ui.Tester, target string) uint64 {
	return startNativeCanvasModeWithInput(t, desktop, tester, target, false)
}

func startNativeCanvasModeWithKeyboard(t *testing.T, desktop *Desktop, tester *ui.Tester, target string) uint64 {
	return startNativeCanvasModeWithInput(t, desktop, tester, target, true)
}

func startNativeCanvasModeWithInput(t *testing.T, desktop *Desktop, tester *ui.Tester, target string, keyboard bool) uint64 {
	t.Helper()
	tester.Move(4, 4)
	var buttonBounds ui.Rect
	var ok bool
	buttonDisabled := true
	visible := false
	for attempt := 0; attempt < 8; attempt++ {
		tester.Frame()
		button, found := tester.AccessByRole(ui.RoleToggleButton, strings.Title(target))
		ok = found
		if !found {
			continue
		}
		buttonBounds, buttonDisabled = button.Bounds, button.Disabled
		if buttonDisabled {
			continue
		}
		bounds := tester.Image().Bounds()
		centerX := buttonBounds.X + buttonBounds.W/2
		centerY := buttonBounds.Y + buttonBounds.H/2
		visible = centerX >= float32(bounds.Min.X) && centerX < float32(bounds.Max.X) &&
			centerY >= float32(bounds.Min.Y) && centerY < float32(bounds.Max.Y)
		if visible {
			break
		}
	}
	if !ok || buttonDisabled || !visible {
		t.Fatalf("%s mode control did not settle to an enabled visible state: bounds=%#v found=%t disabled=%t visible=%t loading=%t page=%d texts=%q",
			target, buttonBounds, ok, buttonDisabled, visible, desktop.loading, desktop.page, tester.Texts())
	}
	desktop.owner.mu.Lock()
	beforeID := desktop.owner.nextID
	desktop.owner.mu.Unlock()
	previousExecutor := desktop.owner.executor()
	started := make(chan uint64, 1)
	release := make(chan struct{})
	var restored bool
	restore := func() {
		if restored {
			return
		}
		restored = true
		desktop.owner.setExecutor(previousExecutor)
		close(release)
	}
	defer restore()
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == canvasModeCommand {
			started <- command.id
			<-release
		}
		return previousExecutor(command)
	})
	if keyboard {
		name := strings.Title(target)
		for attempts := 0; attempts < 128 && !tester.Focused(name); attempts++ {
			tester.Key(0, ui.KeyTab)
		}
		if !tester.Focused(name) {
			t.Fatalf("could not focus %s mode control: texts=%q", name, tester.Texts())
		}
		tester.Key(0, ui.KeyEnter)
	} else {
		tester.ClickAt(buttonBounds.X+buttonBounds.W/2, buttonBounds.Y+buttonBounds.H/2)
	}
	tester.Frame()
	id := desktop.modeCommandID
	afterID := uint64(0)
	if id == 0 {
		if slot := desktop.owner.CurrentModeOutcome(); slot.ID > beforeID {
			id = slot.ID
		}
	}
	if id == 0 {
		id, afterID = latestAcceptedModeCommand(desktop.owner, beforeID)
	}
	if id == 0 {
		select {
		case id = <-started:
		default:
		}
	}
	if id == 0 {
		t.Fatalf("%s transition did not enqueue an owned command: mode=%q status=%q ownerID=%d after=%d view=%#v edit=%#v texts=%q",
			target, desktop.workspace.Mode, desktop.modeStatus, afterID, beforeID, accessToggle(tester, "View"), accessToggle(tester, "Edit"), tester.Texts())
	}
	restore()
	return id
}

func latestAcceptedModeCommand(owner *repositoryCommandOwner, after uint64) (uint64, uint64) {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	var latest uint64
	for id, item := range owner.byID {
		if id > after && id > latest && item.command.kind == canvasModeCommand {
			latest = id
		}
	}
	return latest, owner.nextID
}

func accessToggle(tester *ui.Tester, name string) any {
	state, ok := tester.AccessByRole(ui.RoleToggleButton, name)
	return struct {
		State any
		Found bool
	}{State: state, Found: ok}
}

func assertModeToggleState(t *testing.T, tester *ui.Tester, mode string) {
	t.Helper()
	for _, item := range []struct {
		name    string
		checked bool
	}{{"View", mode == "view"}, {"Edit", mode == "edit"}} {
		state, ok := tester.AccessByRole(ui.RoleToggleButton, item.name)
		if !ok || state.Checked != item.checked || state.Disabled {
			t.Fatalf("%s toggle state = %#v found=%t; want checked=%t enabled", item.name, state, ok, item.checked)
		}
	}
}

func assertCanvasCards(t *testing.T, tester *ui.Tester, fixture nativeArrangeFixture, visible, hidden []string) {
	t.Helper()
	for _, id := range visible {
		name := fmt.Sprintf("%s.png · %d", id, fixture.ids[id+".png"])
		card, ok := tester.AccessByRole(ui.RoleButton, name)
		if !ok || card.Bounds.W <= 0 || card.Bounds.H <= 0 {
			t.Errorf("expected rendered canvas card %q is missing: %#v found=%t", name, card, ok)
		}
	}
	for _, id := range hidden {
		name := fmt.Sprintf("%s.png · %d", id, fixture.ids[id+".png"])
		if tester.HasText(name) {
			t.Errorf("hidden canvas card %q is rendered in the current mode", name)
		}
	}
}

func assertModeGeometry(t *testing.T, snapshot *service.LayoutSnapshot, expected []chronolayout.Box) {
	t.Helper()
	for _, box := range expected {
		id := int64(0)
		if _, err := fmt.Sscan(box.ID, &id); err != nil {
			t.Fatal(err)
		}
		image := nativeImageByID(t, snapshot, id)
		if image.Geometry.X == nil || image.Geometry.Y == nil || image.Geometry.W == nil || image.Geometry.H == nil ||
			*image.Geometry.X != box.X || *image.Geometry.Y != box.Y || *image.Geometry.W != box.Width || *image.Geometry.H != box.Height {
			t.Errorf("saved mode geometry for %s = %#v, want complete displayed box %#v", box.ID, image.Geometry, box)
		}
	}
}

func modeBoxesForIDs(t *testing.T, boxes []chronolayout.Box, ids ...int64) []chronolayout.Box {
	t.Helper()
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[fmt.Sprint(id)] = true
	}
	result := make([]chronolayout.Box, 0, len(ids))
	for _, box := range boxes {
		if wanted[box.ID] {
			result = append(result, box)
			delete(wanted, box.ID)
		}
	}
	if len(wanted) != 0 {
		t.Fatalf("mode layout omitted image IDs: %v", wanted)
	}
	return result
}

func assertHeldZoomCenter(t *testing.T, got service.Viewport, zoom float64, boxes modeRect, host ui.Rect) {
	t.Helper()
	want := service.Viewport{
		X:    float64(host.W)/2 - ((boxes.left+boxes.right)/2)*zoom,
		Y:    float64(host.H)/2 - ((boxes.top+boxes.bottom)/2)*zoom,
		Zoom: zoom,
	}
	if got != want {
		t.Fatalf("mode camera center = %#v, want held-zoom center %#v for bounds %#v host %#v", got, want, boxes, host)
	}
}

func mustGetNativeViewport(t *testing.T, path string) *service.Viewport {
	t.Helper()
	viewport, err := (&service.ImageService{}).GetViewport(path)
	if err != nil || viewport == nil {
		t.Fatalf("load persisted canvas viewport: %#v err=%v", viewport, err)
	}
	return viewport
}
