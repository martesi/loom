package nativeui

import (
	"errors"
	"reflect"
	"strconv"
	"testing"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeViewToEditCommitsStoredGeometryForLooseOnlyGraph(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Loose Only Mode Transition", chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "loose-a", Width: 170, Height: 100},
			{ID: "loose-b", Width: 130, Height: 90},
		},
	}, nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	initial := nativeGeometrySnapshot(t, fixture.path)
	if len(initial.Images) != 2 || len(initial.Relationships) != 0 {
		t.Fatalf("fixture is not a loose-only graph: %#v", initial)
	}
	for _, image := range initial.Images {
		if image.Geometry.X == nil || image.Geometry.Y == nil {
			t.Fatalf("loose fixture image %d did not start placed: %#v", image.ID, image.Geometry)
		}
	}

	var committedBefore, committedAfter []service.GeometryUpdate
	commit := (&service.ImageService{}).SetGeometryFromDisplayAtRevision
	desktop.modeCommit = func(path, revision string, expected, before, after []service.GeometryUpdate) error {
		committedBefore = append([]service.GeometryUpdate(nil), before...)
		committedAfter = append([]service.GeometryUpdate(nil), after...)
		return commit(path, revision, expected, before, after)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	id := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if outcome, ok := desktop.owner.Outcome(id); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("loose-only View to Edit transition = %#v found=%t", outcome, ok)
	}
	if len(committedBefore) != len(initial.Images) || len(committedAfter) != len(initial.Images) {
		t.Fatalf("mode commit geometry counts before=%d after=%d, want %d", len(committedBefore), len(committedAfter), len(initial.Images))
	}
	for _, image := range initial.Images {
		before := geometryForID(t, committedBefore, image.ID)
		after := geometryForID(t, committedAfter, image.ID)
		if !sameModeGeometry(before, image.Geometry) {
			t.Errorf("hidden loose image %d history before = %#v, want stored View geometry %#v", image.ID, before, image.Geometry)
		}
		if sameModeGeometry(before, after) {
			t.Errorf("loose image %d did not move from its prior placement into the Edit stage: %#v", image.ID, after)
		}
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("loose-only Edit history count = %d, want %d", got, history+1)
	}
	loaded, err := (&service.ImageService{}).LoadCanvas(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, image := range loaded.Images {
		if !image.Placed {
			t.Errorf("reloaded Edit image %d is still unplaced: %#v", image.ID, image)
		}
		persisted := geometryForID(t, committedAfter, image.ID)
		if image.CanvasX != *persisted.X || image.CanvasY != *persisted.Y || image.CanvasW != *persisted.W || image.CanvasH != *persisted.H {
			t.Errorf("reloaded loose image %d geometry = (%v,%v,%v,%v), want %#v", image.ID, image.CanvasX, image.CanvasY, image.CanvasW, image.CanvasH, persisted)
		}
	}
}

func TestNativeModeWidthsAndConfirmedRetryPreserveDisplayedHistory(t *testing.T) {
	input := chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "a-source", Width: 100, Height: 70}, {ID: "a-derived", Width: 100, Height: 70},
			{ID: "b-source", Width: 100, Height: 70}, {ID: "b-derived", Width: 100, Height: 70},
			{ID: "c-source", Width: 100, Height: 70}, {ID: "c-derived", Width: 100, Height: 70},
		},
		Edges: []chronolayout.Edge{
			{ID: "a", Source: "a-source", Target: "a-derived", PairingOrder: 1},
			{ID: "b", Source: "b-source", Target: "b-derived", PairingOrder: 2},
			{ID: "c", Source: "c-source", Target: "c-derived", PairingOrder: 3},
		},
	}
	const configuredViewWidth = 360.0
	fixture := seedNativeArrangeFixture(t, "Native Mode Width Retry", input, nativeArrangeFixtureOptions{layoutWidth: "360"})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	arrangeID := clickNativeArrange(t, desktop, dispatcher, tester)
	if outcome, ok := desktop.owner.Outcome(arrangeID); !ok || outcome.Status != commandSucceeded ||
		outcome.Arrange == nil || outcome.Arrange.LayoutWidth != configuredViewWidth {
		t.Fatalf("initial Arrange did not commit the configured View width: %#v found=%t", outcome, ok)
	}
	host := committedCanvasBounds(t, tester)
	fallbackWidth := float64(host.W) / desktop.workspace.Viewport.Zoom
	initialViewWidth := workspaceCanvasLayoutWidth(desktop.workspace, fallbackWidth)
	if initialViewWidth != configuredViewWidth {
		t.Fatalf("initial committed View width = %g, want %g", initialViewWidth, configuredViewWidth)
	}
	initial := nativeGeometrySnapshot(t, fixture.path)
	editBoxes, err := layoutCanvasMode(initial, string(workspaceToolbarEdit), fallbackWidth, workspaceCanvasGroupSpacing(desktop.workspace))
	if err != nil {
		t.Fatal(err)
	}
	viewBoxes, err := layoutCanvasMode(initial, string(workspaceToolbarView), configuredViewWidth, workspaceCanvasGroupSpacing(desktop.workspace))
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(editBoxes, viewBoxes) {
		t.Fatalf("fixture does not distinguish Edit and View packing widths: edit=%#v view=%#v", editBoxes, viewBoxes)
	}
	updates := make([]service.GeometryUpdate, 0, len(editBoxes))
	for _, box := range editBoxes {
		imageID := modeBoxImageID(t, box)
		updates = append(updates, displayedGeometryUpdate(imageID, box))
	}
	if err := (&service.ImageService{}).SetGeometry(fixture.path, updates); err != nil {
		t.Fatal(err)
	}
	initial = nativeGeometrySnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)

	type calculation struct {
		mode  string
		width float64
		boxes []chronolayout.Box
	}
	var calculations []calculation
	desktop.modeLayoutCalculate = func(snapshot *service.LayoutSnapshot, mode string, width, spacing float64) ([]chronolayout.Box, error) {
		boxes, err := layoutCanvasMode(snapshot, mode, width, spacing)
		if err == nil {
			calculations = append(calculations, calculation{mode: mode, width: width, boxes: append([]chronolayout.Box(nil), boxes...)})
		}
		return boxes, err
	}
	var commits []struct {
		expected []service.GeometryUpdate
		before   []service.GeometryUpdate
		after    []service.GeometryUpdate
	}
	commit := (&service.ImageService{}).SetGeometryFromDisplayAtRevision
	desktop.modeCommit = func(path, revision string, expected, before, after []service.GeometryUpdate) error {
		commits = append(commits, struct {
			expected []service.GeometryUpdate
			before   []service.GeometryUpdate
			after    []service.GeometryUpdate
		}{
			expected: append([]service.GeometryUpdate(nil), expected...),
			before:   append([]service.GeometryUpdate(nil), before...),
			after:    append([]service.GeometryUpdate(nil), after...),
		})
		return commit(path, revision, expected, before, after)
	}
	settings := &service.SettingsService{}
	var editSettingWrites int
	desktop.modeSettingsSet = func(path, key, value string) error {
		if key == canvasModeSetting && value == string(workspaceToolbarEdit) && editSettingWrites == 0 {
			editSettingWrites++
			return errors.New("injected first mode setting failure")
		}
		return settings.Set(path, key, value)
	}

	firstID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if outcome, ok := desktop.owner.Outcome(firstID); !ok || outcome.Status != commandFailed {
		t.Fatalf("first Edit attempt = %#v found=%t", outcome, ok)
	}
	if !desktop.modeRetry.matches(fixture.path, desktop.generation, string(workspaceToolbarEdit)) {
		t.Fatalf("committed partial transition did not arm an Edit retry: %#v", desktop.modeRetry)
	}
	if len(commits) != 1 || len(calculations) != 1 {
		t.Fatalf("first attempt snapshots/calculations = %d/%d", len(commits), len(calculations))
	}
	if calculations[0].mode != string(workspaceToolbarEdit) || !closeModeWidth(calculations[0].width, fallbackWidth) {
		t.Fatalf("Edit layout width = %g, want live host width / zoom %g", calculations[0].width, fallbackWidth)
	}
	if !reflect.DeepEqual(calculations[0].boxes, editBoxes) {
		t.Fatalf("Edit mode layout did not use the live host width: got=%#v want=%#v", calculations[0].boxes, editBoxes)
	}
	viewSource, err := layoutCanvasMode(initial, string(workspaceToolbarView), initialViewWidth, workspaceCanvasGroupSpacing(desktop.workspace))
	if err != nil {
		t.Fatal(err)
	}
	viewSourceByID := modeBoxesByID(viewSource)
	displayedHistory := false
	for _, box := range editBoxes {
		id := modeBoxImageID(t, box)
		wantBefore := viewSourceByID[box.ID]
		gotBefore := geometryForID(t, commits[0].before, id)
		gotExpected := geometryForID(t, commits[0].expected, id)
		gotAfter := geometryForID(t, commits[0].after, id)
		if !geometryMatchesBox(gotBefore, wantBefore) {
			t.Errorf("first View-to-Edit history before for %q = %#v, want displayed View box %#v", box.ID, gotBefore, wantBefore)
		}
		if !sameModeGeometry(gotExpected, gotAfter) {
			t.Errorf("first attempt fixture did not have stored target geometry for %q: expected=%#v after=%#v", box.ID, gotExpected, gotAfter)
		}
		displayedHistory = displayedHistory || !sameModeGeometry(gotBefore, gotAfter)
	}
	if !displayedHistory {
		t.Fatal("first attempt had no genuine displayed geometry change despite stored geometry matching its target")
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("first committed displayed transition history = %d, want %d", got, history+1)
	}
	retryID := clickNativeCanvasModeByKeyboard(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if outcome, ok := desktop.owner.Outcome(retryID); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("confirmed Edit retry = %#v found=%t", outcome, ok)
	}
	if len(commits) != 2 || len(calculations) != 2 {
		t.Fatalf("retry snapshots/calculations = %d/%d", len(commits), len(calculations))
	}
	if !closeModeWidth(calculations[1].width, fallbackWidth) {
		t.Fatalf("retry Edit layout width = %g, want %g", calculations[1].width, fallbackWidth)
	}
	for _, box := range editBoxes {
		id := modeBoxImageID(t, box)
		before := geometryForID(t, commits[1].before, id)
		after := geometryForID(t, commits[1].after, id)
		if !sameModeGeometry(before, after) {
			t.Errorf("confirmed retry did not suppress duplicate history for %q: before=%#v after=%#v", box.ID, before, after)
		}
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("confirmed retry duplicated geometry history: got=%d want=%d", got, history+1)
	}

	viewID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	if outcome, ok := desktop.owner.Outcome(viewID); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("Edit-to-View transition = %#v found=%t", outcome, ok)
	}
	if len(calculations) != 3 || calculations[2].mode != string(workspaceToolbarView) ||
		!closeModeWidth(calculations[2].width, configuredViewWidth) {
		t.Fatalf("View layout width = %#v, want configured width %g", calculations, configuredViewWidth)
	}
	if !reflect.DeepEqual(calculations[2].boxes, viewBoxes) {
		t.Fatalf("View mode layout did not use configured width: got=%#v want=%#v", calculations[2].boxes, viewBoxes)
	}
	if desktop.workspace.LayoutWidthSetting != "360" || !closeModeWidth(desktop.workspace.CanvasLayoutWidth, configuredViewWidth) {
		t.Fatalf("View width cache/config = %g/%q, want %g/360", desktop.workspace.CanvasLayoutWidth, desktop.workspace.LayoutWidthSetting, configuredViewWidth)
	}
	if configured, err := settings.Get(fixture.path, arrangeLayoutWidthSetting); err != nil || configured != "360" {
		t.Fatalf("View transition changed the configured width setting: value=%q err=%v", configured, err)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+2 {
		t.Fatalf("View transition geometry history = %d, want %d", got, history+2)
	}
	undo := &service.UndoService{}
	for range 2 {
		result, err := undo.Undo(fixture.path)
		if err != nil || result == nil || !result.Applied {
			t.Fatalf("undo mode geometry history = %#v, err=%v", result, err)
		}
	}
	restored := nativeGeometrySnapshot(t, fixture.path)
	for _, box := range viewSource {
		got := nativeImageByID(t, restored, modeBoxImageID(t, box)).Geometry
		if !geometryMatchesBox(got, box) {
			t.Errorf("undo did not restore the original displayed View geometry for %q: got=%#v want=%#v", box.ID, got, box)
		}
	}
}

func TestNativeQueuedCameraWaitsForModeReconciliationOutcome(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Camera Mode Reconciliation")
	initialViewport := service.Viewport{X: 37, Y: -22, Zoom: 1.25}
	if err := (&service.ImageService{}).SetViewport(fixture.path, initialViewport); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	desktop.modeReload = func(string) (*service.CanvasData, string, service.Viewport, bool, error) {
		return nil, "", service.Viewport{}, false, errors.New("injected post-commit reload failure")
	}
	started, release := holdNativeModeCommit(t, desktop)
	modeID := startNativeCanvasMode(t, desktop, tester, string(workspaceToolbarEdit))
	awaitSignal(t, started, "mode geometry commit before reload failure")
	desiredViewport := service.Viewport{X: 91, Y: 48, Zoom: 1.5}
	desktop.changeCamera(desiredViewport)
	cameraID := desktop.cameraCommandID
	if cameraID == 0 || !nativeCommandDependsOn(desktop.owner, cameraID, modeID) {
		t.Fatalf("queued camera command %d does not depend on pending mode %d", cameraID, modeID)
	}
	release()
	awaitCommand(t, desktop.owner, modeID)
	awaitCommand(t, desktop.owner, cameraID)
	finished := finishNativeCanvasMode(t, desktop, dispatcher, tester, modeID)
	if finished.Status != commandFailed {
		t.Fatalf("reconcile failed mode command: %#v", finished)
	}
	modeOutcome, _ := desktop.owner.Outcome(modeID)
	cameraOutcome, _ := desktop.owner.Outcome(cameraID)
	if modeOutcome.Status != commandFailed || modeOutcome.Mode == nil || !modeOutcome.Mode.ReconciliationRequired {
		t.Fatalf("post-commit reload failure outcome = %#v", modeOutcome)
	}
	if cameraOutcome.Status != commandBlocked {
		t.Fatalf("camera command ran despite failed mode dependency: %#v", cameraOutcome)
	}
	if !desktop.modeReconciliationRequired {
		t.Fatal("mode reload failure did not gate stale canvas mutations")
	}
	stored := mustGetNativeViewport(t, fixture.path)
	if stored == nil || *stored != initialViewport {
		t.Fatalf("blocked camera write changed persisted viewport: got=%#v want=%#v", stored, initialViewport)
	}
}

func closeModeWidth(a, b float64) bool {
	return a-b < 1e-8 && b-a < 1e-8
}

func modeBoxImageID(t *testing.T, box chronolayout.Box) int64 {
	t.Helper()
	id, err := strconv.ParseInt(box.ID, 10, 64)
	if err != nil {
		t.Fatalf("layout box has invalid image ID %q: %v", box.ID, err)
	}
	return id
}
