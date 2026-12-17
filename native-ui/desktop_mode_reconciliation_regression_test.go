package nativeui

import (
	"errors"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeModeReloadReconcilesPersistedProjectionMetadata(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native mode projection metadata reload")
	settings := &service.SettingsService{}
	for key, value := range map[string]string{
		canvasViewLayoutWidthSetting:        "1800",
		canvasProjectionGroupSpacingSetting: "60",
	} {
		if err := settings.Set(fixture.path, key, value); err != nil {
			t.Fatal(err)
		}
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	desktop.runOnUI(func() {
		desktop.workspace.CanvasLayoutWidth = 900
		desktop.workspace.GroupSpacing = 240
		desktop.modeReconciliationRequired = true
		desktop.modeStatus = "Canvas state is out of sync."
		dispatcher.Invalidate()
	})
	tester.Frame()

	result := clickNativeCanvasReload(t, desktop, dispatcher, tester)
	if result.Status != commandSucceeded || desktop.modeReconciliationRequired || desktop.workspace.Mode != string(workspaceToolbarView) {
		t.Fatalf("authoritative mode reload = %#v gate=%t mode=%q", result, desktop.modeReconciliationRequired, desktop.workspace.Mode)
	}
	if desktop.workspace.CanvasLayoutWidth != 1800 || desktop.workspace.GroupSpacing != 60 {
		t.Fatalf("reloaded projection metadata = %g/%g, want 1800/60",
			desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing)
	}
}

func TestNativeModeFailureReconcilesSourceAndAllowsRetry(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Mode Retry Reconciliation")
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, arrangeGroupSpacingSetting, "240"); err != nil {
		t.Fatal(err)
	}
	desktop.modeSettingsSet = func(path, key, value string) error {
		if key == canvasModeSetting && value == string(workspaceToolbarEdit) {
			return errors.New("injected mode setting failure")
		}
		return nil
	}
	desktop.modeReload = func(string) (*service.CanvasData, string, service.Viewport, bool, error) {
		return nil, "", service.Viewport{}, false, errors.New("injected failure reload error")
	}
	history := countNativeArrangeHistory(t, fixture.path)

	first := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	firstOutcome, found := desktop.owner.Outcome(first)
	if !found || firstOutcome.Status != commandFailed || firstOutcome.Mode == nil || firstOutcome.Mode.GeometryCommitted ||
		!firstOutcome.Mode.ReconciliationRequired {
		t.Fatalf("atomic transition with failed failure-reload = %#v found=%t", firstOutcome, found)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history {
		t.Fatalf("failed atomic transition history = %d, want unchanged %d", got, history)
	}
	if desktop.modeRetry != (modeGeometryRetryState{}) {
		t.Fatalf("failed atomic transition armed a geometry retry: %#v", desktop.modeRetry)
	}
	if desktop.workspace.GroupSpacing != arrangeDefaultGroupSpacing {
		t.Fatalf("failed transition changed active spacing: %g", desktop.workspace.GroupSpacing)
	}

	desktop.changeCamera(service.Viewport{Zoom: 1})
	tester.Frame()
	assertUnifiedActionFailure(t, desktop, tester, cameraFailureTitle, "Reload the canvas before changing the camera.")
	desktop.modeReload = nil
	reload := clickNativeCanvasReload(t, desktop, dispatcher, tester)
	if reload.Status != commandSucceeded || desktop.modeReconciliationRequired || desktop.workspace.Mode != string(workspaceToolbarView) ||
		desktop.revealNotice.Peek().visible() {
		t.Fatalf("source-mode reconciliation = %#v gate=%t mode=%q", reload, desktop.modeReconciliationRequired, desktop.workspace.Mode)
	}
	if desktop.modeRetry != (modeGeometryRetryState{}) {
		t.Fatalf("source reconciliation left stale retry state: %#v", desktop.modeRetry)
	}
	if desktop.workspace.GroupSpacing != arrangeDefaultGroupSpacing {
		t.Fatalf("source reconciliation applied pending target spacing: active=%g", desktop.workspace.GroupSpacing)
	}

	desktop.modeSettingsSet = nil
	retry := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if result, ok := desktop.owner.Outcome(retry); !ok || result.Status != commandSucceeded || result.Mode == nil ||
		result.Mode.GroupSpacing != 240 || desktop.workspace.Mode != string(workspaceToolbarEdit) || desktop.workspace.GroupSpacing != 240 {
		t.Fatalf("mode retry after source reconciliation = %#v found=%t mode=%q", result, ok, desktop.workspace.Mode)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("successful retry geometry history: got=%d want=%d", got, history+1)
	}
	if desktop.modeRetry != (modeGeometryRetryState{}) {
		t.Fatalf("successful mode retry left stale retry state: %#v", desktop.modeRetry)
	}
}

func TestNativeModeTransitionUsesCommittedSourceSpacingForUndo(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Source Spacing History", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{
		layoutWidth: "1800", groupSpacing: "120",
	})
	settings := &service.SettingsService{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	arrangeID := clickNativeArrange(t, desktop, dispatcher, tester)
	if outcome, ok := desktop.owner.Outcome(arrangeID); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("initial View Arrange = %#v found=%t", outcome, ok)
	}
	sourceWidth, sourceSpacing := desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing
	if sourceWidth != 1800 || sourceSpacing != 120 {
		t.Fatalf("initial committed projection = width %g spacing %g, want 1800/120", sourceWidth, sourceSpacing)
	}
	if err := settings.Set(fixture.path, arrangeGroupSpacingSetting, "240"); err != nil {
		t.Fatal(err)
	}
	snapshot := nativeGeometrySnapshot(t, fixture.path)
	sourceBoxes, err := displayedModeBoxes(snapshot, string(workspaceToolbarView), sourceWidth, sourceSpacing)
	if err != nil {
		t.Fatal(err)
	}
	var targetBoxes []chronolayout.Box
	var targetWidth float64
	desktop.modeLayoutCalculate = func(snapshot *service.LayoutSnapshot, mode string, width, spacing float64) ([]chronolayout.Box, error) {
		targetWidth = width
		boxes, err := layoutCanvasMode(snapshot, mode, width, spacing)
		if err == nil {
			targetBoxes = append([]chronolayout.Box(nil), boxes...)
		}
		return boxes, err
	}
	var committedBefore, committedAfter []service.GeometryUpdate
	desktop.modeCommit = func(path, revision string, expected, before, after []service.GeometryUpdate) error {
		committedBefore = append([]service.GeometryUpdate(nil), before...)
		committedAfter = append([]service.GeometryUpdate(nil), after...)
		return nil
	}
	editID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	outcome, found := desktop.owner.Outcome(editID)
	if !found || outcome.Status != commandSucceeded || outcome.Mode == nil || outcome.Mode.GroupSpacing != 240 {
		t.Fatalf("View-to-Edit transition = %#v found=%t, want target spacing 240", outcome, found)
	}
	if len(targetBoxes) == 0 || len(committedBefore) != len(targetBoxes) || len(committedAfter) != len(targetBoxes) {
		t.Fatalf("transition geometry counts target/before/after = %d/%d/%d", len(targetBoxes), len(committedBefore), len(committedAfter))
	}
	targetAtOldSpacing, err := layoutCanvasMode(snapshot, string(workspaceToolbarEdit), targetWidth, sourceSpacing)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(targetBoxes, targetAtOldSpacing) {
		t.Fatal("fixture did not distinguish target geometry with spacing 120 from spacing 240")
	}
	for _, box := range sourceBoxes {
		id := modeBoxImageID(t, box)
		if got := geometryForID(t, committedBefore, id); !geometryMatchesBox(got, box) {
			t.Errorf("undo before geometry for %q = %#v, want committed 120-spacing box %#v", box.ID, got, box)
		}
	}
	for _, box := range targetBoxes {
		id := modeBoxImageID(t, box)
		if got := geometryForID(t, committedAfter, id); !geometryMatchesBox(got, box) {
			t.Errorf("committed after geometry for %q = %#v, want target 240-spacing box %#v", box.ID, got, box)
		}
	}
	undo := &service.UndoService{}
	result, err := undo.Undo(fixture.path)
	if err != nil || result == nil || !result.Applied {
		t.Fatalf("undo spacing transition = %#v, %v", result, err)
	}
	restored := nativeGeometrySnapshot(t, fixture.path)
	for _, box := range sourceBoxes {
		id := modeBoxImageID(t, box)
		if got := nativeImageByID(t, restored, id).Geometry; !geometryMatchesBox(got, box) {
			t.Errorf("undo restored 240-spacing geometry for %q: got %#v, want 120-spacing box %#v", box.ID, got, box)
		}
	}
}

func TestNativeModeProjectionFailureRollsBackTransactionAndRetries(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Target Spacing Reconciliation")
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, arrangeGroupSpacingSetting, "240"); err != nil {
		t.Fatal(err)
	}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarView)); err != nil {
		t.Fatal(err)
	}
	if err := settings.Set(fixture.path, canvasProjectionGroupSpacingSetting, "120"); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	initialGeometry := nativeGeometrySnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.DB.Exec(`CREATE TRIGGER fail_mode_projection_spacing BEFORE UPDATE ON settings
		WHEN NEW.key = 'canvas_projection_group_spacing' AND NEW.value = '240'
		BEGIN SELECT RAISE(ABORT, 'injected projection metadata failure'); END`); err != nil {
		t.Fatal(err)
	}
	editID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if outcome, ok := desktop.owner.Outcome(editID); !ok || outcome.Status != commandFailed || outcome.Mode == nil ||
		outcome.Mode.GeometryCommitted || desktop.modeReconciliationRequired {
		t.Fatalf("failed atomic Edit transition = %#v found=%t reconciliation=%t", outcome, ok, desktop.modeReconciliationRequired)
	}
	if desktop.workspace.Mode != string(workspaceToolbarView) || desktop.workspace.GroupSpacing != 120 {
		t.Fatalf("failed transaction changed the active projection: mode=%q spacing=%g", desktop.workspace.Mode, desktop.workspace.GroupSpacing)
	}
	if got := nativeGeometrySnapshot(t, fixture.path); !reflect.DeepEqual(got, initialGeometry) {
		t.Fatalf("failed transaction changed geometry: got=%+v want=%+v", got, initialGeometry)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history {
		t.Fatalf("failed transaction history = %d, want unchanged %d", got, history)
	}
	for key, want := range map[string]string{
		canvasModeSetting:                   string(workspaceToolbarView),
		canvasProjectionGroupSpacingSetting: "120",
	} {
		if got, err := settings.Get(fixture.path, key); err != nil || got != want {
			t.Fatalf("failed transaction persisted %s = %q, %v; want %q", key, got, err, want)
		}
	}
	if _, err := repo.DB.Exec(`DROP TRIGGER fail_mode_projection_spacing`); err != nil {
		t.Fatal(err)
	}
	retry := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if outcome, ok := desktop.owner.Outcome(retry); !ok || outcome.Status != commandSucceeded ||
		desktop.workspace.Mode != string(workspaceToolbarEdit) || desktop.workspace.GroupSpacing != 240 {
		t.Fatalf("retry after transactional rollback = %#v found=%t mode=%q spacing=%g", outcome, ok, desktop.workspace.Mode, desktop.workspace.GroupSpacing)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("successful retry history = %d, want %d", got, history+1)
	}
}

func TestNativeFailedModeWriteKeepsCommittedProjectionOnReopen(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Failed Mode Projection", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{
		layoutWidth: "1800", groupSpacing: "120",
	})
	settings := &service.SettingsService{}
	seedNativeRepositorySettings(t, fixture.path, map[string]string{
		canvasModeSetting:            string(workspaceToolbarEdit),
		canvasViewLayoutWidthSetting: "1800",
	})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	arrangeID := clickNativeArrange(t, desktop, dispatcher, tester)
	if outcome, ok := desktop.owner.Outcome(arrangeID); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("initial Edit Arrange = %#v found=%t", outcome, ok)
	}
	if desktop.workspace.CanvasLayoutWidth != 0 || desktop.workspace.GroupSpacing != 120 {
		t.Fatalf("initial committed projection = %g/%g, want 0/120 in Edit", desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing)
	}
	initialGeometry := nativeGeometrySnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)
	if err := settings.Set(fixture.path, arrangeLayoutWidthSetting, "1400"); err != nil {
		t.Fatal(err)
	}
	if err := settings.Set(fixture.path, arrangeGroupSpacingSetting, "240"); err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("injected canvas mode save failure")
	desktop.modeSettingsSet = func(path, key, value string) error {
		if key == canvasModeSetting && value == string(workspaceToolbarView) {
			return wantErr
		}
		return nil
	}
	viewID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	outcome, found := desktop.owner.Outcome(viewID)
	if !found || outcome.Status != commandFailed || outcome.Mode == nil || outcome.Mode.GeometryCommitted || !errors.Is(outcome.Err, wantErr) {
		t.Fatalf("failed View transition = %#v found=%t, want injected settings error", outcome, found)
	}
	if desktop.workspace.Mode != string(workspaceToolbarEdit) || desktop.workspace.CanvasLayoutWidth != 0 || desktop.workspace.GroupSpacing != 120 {
		t.Fatalf("failed transition changed live source projection: mode=%q width=%g spacing=%g",
			desktop.workspace.Mode, desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing)
	}
	for key, want := range map[string]string{
		canvasModeSetting:            string(workspaceToolbarEdit),
		canvasViewLayoutWidthSetting: "1800", canvasProjectionGroupSpacingSetting: "120",
	} {
		if got, err := settings.Get(fixture.path, key); err != nil || got != want {
			t.Fatalf("failed mode write persisted %s = %q, %v; want %q", key, got, err, want)
		}
	}
	if got := nativeGeometrySnapshot(t, fixture.path); !reflect.DeepEqual(got, initialGeometry) {
		t.Fatalf("failed mode write changed geometry: got=%+v want=%+v", got, initialGeometry)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history {
		t.Fatalf("failed mode write history = %d, want unchanged %d", got, history)
	}
	closeDesktopAndWait(t, desktop)

	reopened, _, _ := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if reopened.workspace.Mode != string(workspaceToolbarEdit) || reopened.workspace.CanvasLayoutWidth != 0 ||
		reopened.workspace.GroupSpacing != 120 || reopened.workspace.LayoutWidthSetting != "1400" ||
		reopened.workspace.ConfiguredGroupSpacing != 240 {
		t.Fatalf("reopened source projection = mode %q configured %q/%g active %g/%g",
			reopened.workspace.Mode, reopened.workspace.LayoutWidthSetting, reopened.workspace.ConfiguredGroupSpacing,
			reopened.workspace.CanvasLayoutWidth, reopened.workspace.GroupSpacing)
	}
	configured, viewWidth, err := loadWorkspaceCanvasLayoutWidth(fixture.path, string(workspaceToolbarView), settings.Get)
	if err != nil || configured != "1400" || viewWidth != 1800 {
		t.Fatalf("reopened View projection width = configured %q active %g err=%v; want 1400/1800", configured, viewWidth, err)
	}
}

func TestNativeViewTransitionRendersCommittedSampledWidth(t *testing.T) {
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
	fixture := seedNativeArrangeFixture(t, "Native View Sampled Width", input, nativeArrangeFixtureOptions{})
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if desktop.workspace.LayoutWidthSetting != "" {
		t.Fatalf("fixture unexpectedly has a configured layout width: %q", desktop.workspace.LayoutWidthSetting)
	}
	initialHost := committedCanvasBounds(t, tester)
	initialWidth := workspaceCanvasLayoutWidth(desktop.workspace, float64(initialHost.W)/desktop.workspace.Viewport.Zoom)
	if initialWidth <= 0 {
		t.Fatalf("initial render did not sample a fallback width: %g", initialWidth)
	}

	tester.Resize(float32(720), float32(800))
	tester.Frame()
	tester.Frame()
	resizedHost := committedCanvasBounds(t, tester)
	if resizedHost.W >= initialHost.W {
		t.Fatalf("test resize did not narrow the canvas host: initial=%#v resized=%#v", initialHost, resizedHost)
	}
	fallbackWidth := float64(resizedHost.W) / desktop.workspace.Viewport.Zoom
	if closeModeWidth(initialWidth, fallbackWidth) {
		t.Fatalf("test resize did not change sampled layout width: old=%g new=%g", initialWidth, fallbackWidth)
	}
	if desktop.workspace.CanvasLayoutWidth != 0 || !closeModeWidth(desktop.workspace.SampledCanvasLayoutWidth, initialWidth) {
		t.Fatalf("auto width was treated as committed before transition: active=%g sampled=%g initial=%g", desktop.workspace.CanvasLayoutWidth, desktop.workspace.SampledCanvasLayoutWidth, initialWidth)
	}

	snapshot := nativeGeometrySnapshot(t, fixture.path)
	spacing := workspaceCanvasGroupSpacing(desktop.workspace)
	staleBoxes, err := layoutCanvasMode(snapshot, string(workspaceToolbarView), initialWidth, spacing)
	if err != nil {
		t.Fatal(err)
	}
	wantBoxes, err := layoutCanvasMode(snapshot, string(workspaceToolbarView), fallbackWidth, spacing)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(staleBoxes, wantBoxes) {
		t.Fatalf("fixture does not distinguish stale and newly sampled View widths: width=%g/%g boxes=%#v", initialWidth, fallbackWidth, wantBoxes)
	}

	id := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	outcome, found := desktop.owner.Outcome(id)
	if !found || outcome.Status != commandSucceeded || outcome.Mode == nil || !closeModeWidth(outcome.Mode.LayoutWidth, fallbackWidth) {
		t.Fatalf("View transition did not commit sampled width %g: %#v found=%t", fallbackWidth, outcome, found)
	}
	if !closeModeWidth(desktop.workspace.CanvasLayoutWidth, outcome.Mode.LayoutWidth) {
		t.Fatalf("render width cache = %g, want committed transition width %g", desktop.workspace.CanvasLayoutWidth, outcome.Mode.LayoutWidth)
	}
	if desktop.workspace.LayoutWidthSetting != "" {
		t.Fatalf("transition overwrote the unconfigured width setting: %q", desktop.workspace.LayoutWidthSetting)
	}

	committed := nativeGeometrySnapshot(t, fixture.path)
	host, hostFound := tester.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !hostFound {
		t.Fatal("rendered Canvas viewport is missing")
	}
	for _, box := range wantBoxes {
		id := modeBoxImageID(t, box)
		stored := nativeImageByID(t, committed, id).Geometry
		if !geometryMatchesBox(stored, box) {
			t.Errorf("persisted View geometry for %q = %#v, want transition box %#v", box.ID, stored, box)
		}
		image := findCanvasImage(t, desktop.workspace.Canvas, id)
		card := nativeCanvasCardBounds(t, tester, image)
		assertNativeCardMatchesCanvasGeometry(t, card, host.Bounds, desktop.workspace.Viewport, image)
	}
}
