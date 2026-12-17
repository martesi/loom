package nativeui

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeFitAfterViewTransitionUsesCommittedModeLayout(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Fit View Dependency", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	initialHost := committedCanvasBounds(t, tester)
	initialWidth := workspaceCanvasLayoutWidth(desktop.workspace, float64(initialHost.W)/desktop.workspace.Viewport.Zoom)
	setNativeWorkspaceZoom(t, desktop, dispatcher, tester, 3)
	host := committedCanvasBounds(t, tester)
	transitionWidth := float64(host.W) / desktop.workspace.Viewport.Zoom
	if closeModeWidth(initialWidth, transitionWidth) {
		t.Fatalf("fixture did not create a stale cached width: %g == %g", initialWidth, transitionWidth)
	}
	snapshot := nativeGeometrySnapshot(t, fixture.path)
	spacing := workspaceCanvasGroupSpacing(desktop.workspace)
	oldBoxes, err := layoutCanvasMode(snapshot, string(workspaceToolbarView), initialWidth, spacing)
	if err != nil {
		t.Fatal(err)
	}
	wantBoxes, err := layoutCanvasMode(snapshot, string(workspaceToolbarView), transitionWidth, spacing)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(oldBoxes, wantBoxes) {
		t.Fatalf("fixture does not distinguish stale and committed View layouts: width=%g/%g", initialWidth, transitionWidth)
	}

	started, release := holdNativeModeCommit(t, desktop)
	modeID := startNativeCanvasMode(t, desktop, tester, string(workspaceToolbarView))
	awaitSignal(t, started, "held Edit-to-View geometry commit")
	if err := tester.Click("Fit View"); err != nil {
		t.Fatalf("queue Fit behind pending View transition: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	fitID := desktop.cameraCommandID
	if fitID == 0 || !nativeCommandDependsOn(desktop.owner, fitID, modeID) {
		t.Fatalf("Fit command %d does not depend on pending mode %d", fitID, modeID)
	}
	fitWidth, fitHeight := float64(host.W), float64(host.H)
	release()
	modeOutcome := finishNativeCanvasMode(t, desktop, dispatcher, tester, modeID)
	awaitCommand(t, desktop.owner, fitID)
	finishNativeCameraUI(t, desktop, dispatcher, tester, fitID)
	if modeOutcome.Status != commandSucceeded || modeOutcome.Mode == nil || desktop.workspace.Mode != string(workspaceToolbarView) {
		t.Fatalf("View transition before Fit = %#v mode=%q", modeOutcome, desktop.workspace.Mode)
	}
	if !closeModeWidth(desktop.workspace.CanvasLayoutWidth, modeOutcome.Mode.LayoutWidth) {
		t.Fatalf("rendered View width = %g, committed width = %g", desktop.workspace.CanvasLayoutWidth, modeOutcome.Mode.LayoutWidth)
	}
	committed := nativeGeometrySnapshot(t, fixture.path)
	boxes, err := displayedModeBoxes(committed, string(workspaceToolbarView), modeOutcome.Mode.LayoutWidth, modeOutcome.Mode.GroupSpacing)
	if err != nil {
		t.Fatal(err)
	}
	wantViewport, err := fitViewportForBoxes(boxes, fitWidth, fitHeight)
	if err != nil {
		t.Fatal(err)
	}
	oldFitBoxes, err := displayedModeBoxes(committed, string(workspaceToolbarView), initialWidth, modeOutcome.Mode.GroupSpacing)
	if err != nil {
		t.Fatal(err)
	}
	oldViewport, err := fitViewportForBoxes(oldFitBoxes, fitWidth, fitHeight)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(wantViewport, oldViewport) {
		t.Fatalf("fixture does not distinguish Fit results for old/new widths: width=%g/%g viewport=%#v", initialWidth, modeOutcome.Mode.LayoutWidth, wantViewport)
	}
	if desktop.workspace.Viewport != wantViewport || mustGetNativeViewport(t, fixture.path) == nil || *mustGetNativeViewport(t, fixture.path) != wantViewport {
		t.Fatalf("Fit did not use committed View boxes: live=%#v persisted=%#v want=%#v", desktop.workspace.Viewport, mustGetNativeViewport(t, fixture.path), wantViewport)
	}
	assertNativeCardsMatchPersistedCanvas(t, desktop, tester)
}

func TestNativeFitIsBlockedWhenPendingViewTransitionFails(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Fit Failed View Dependency", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	setNativeWorkspaceZoom(t, desktop, dispatcher, tester, 3)
	beforeViewport := desktop.workspace.Viewport
	beforePersisted, err := (&service.ImageService{}).GetViewport(fixture.path)
	if err != nil {
		t.Fatal(err)
	}

	started, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	desktop.modeCommit = func(string, string, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate) error {
		close(started)
		<-release
		return errors.New("injected View geometry failure")
	}
	modeID := startNativeCanvasMode(t, desktop, tester, string(workspaceToolbarView))
	awaitSignal(t, started, "held failing Edit-to-View commit")
	if err := tester.Click("Fit View"); err != nil {
		t.Fatalf("queue Fit behind failing View transition: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	fitID := desktop.cameraCommandID
	if fitID == 0 || !nativeCommandDependsOn(desktop.owner, fitID, modeID) {
		t.Fatalf("Fit command %d does not depend on pending mode %d", fitID, modeID)
	}
	close(release)
	modeOutcome := finishNativeCanvasMode(t, desktop, dispatcher, tester, modeID)
	awaitCommand(t, desktop.owner, fitID)
	for attempts := 0; attempts < 8 && desktop.cameraStatus == "Fitting canvas…"; attempts++ {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	fitOutcome, found := desktop.owner.Outcome(fitID)
	if modeOutcome.Status != commandFailed || desktop.workspace.Mode != string(workspaceToolbarEdit) {
		t.Fatalf("failed transition unexpectedly applied View: outcome=%#v mode=%q", modeOutcome, desktop.workspace.Mode)
	}
	if !found || fitOutcome.Status != commandBlocked {
		t.Fatalf("Fit ran after its mode dependency failed: %#v found=%t", fitOutcome, found)
	}
	if desktop.workspace.Viewport != beforeViewport {
		t.Fatalf("blocked Fit changed live viewport: got=%#v want=%#v", desktop.workspace.Viewport, beforeViewport)
	}
	afterPersisted, err := (&service.ImageService{}).GetViewport(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	if beforePersisted == nil && afterPersisted != nil || beforePersisted != nil && (afterPersisted == nil || *afterPersisted != *beforePersisted) {
		t.Fatalf("blocked Fit changed persisted viewport: before=%#v after=%#v", beforePersisted, afterPersisted)
	}
}

func TestNativeFitAfterArrangeUsesCommittedLayout(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Fit Arrange Dependency", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	initialHost := committedCanvasBounds(t, tester)
	initialWidth := workspaceCanvasLayoutWidth(desktop.workspace, float64(initialHost.W)/desktop.workspace.Viewport.Zoom)
	setNativeWorkspaceZoom(t, desktop, dispatcher, tester, 3)
	host := committedCanvasBounds(t, tester)
	arrangedWidth := float64(host.W) / desktop.workspace.Viewport.Zoom
	if closeModeWidth(initialWidth, arrangedWidth) {
		t.Fatalf("fixture did not create a stale pre-Arrange width: %g == %g", initialWidth, arrangedWidth)
	}

	started, release := holdNativeArrangeCommit(t, desktop)
	arrangeID := clickNativeArrangeUntilRunning(t, desktop, tester)
	awaitSignal(t, started, "held Arrange before queued Fit")
	if err := tester.Click("Fit View"); err != nil {
		t.Fatalf("queue Fit behind Arrange: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	fitID := desktop.cameraCommandID
	if fitID == 0 || !nativeCommandDependsOn(desktop.owner, fitID, arrangeID) {
		t.Fatalf("Fit command %d does not depend on pending Arrange %d", fitID, arrangeID)
	}
	fitWidth, fitHeight := float64(host.W), float64(host.H)
	release()
	awaitCommand(t, desktop.owner, arrangeID)
	awaitCommand(t, desktop.owner, fitID)
	finishNativeCameraUI(t, desktop, dispatcher, tester, fitID)
	for attempts := 0; attempts < 8 && desktop.arrangeCommandID == arrangeID; attempts++ {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	if desktop.arrangeCommandID != 0 {
		t.Fatalf("Arrange %d did not reconcile after dependent Fit", arrangeID)
	}

	arrangeOutcome, found := desktop.owner.Outcome(arrangeID)
	if !found || arrangeOutcome.Status != commandSucceeded || arrangeOutcome.Arrange == nil ||
		!arrangeOutcome.Arrange.GeometryCommitted || !closeModeWidth(arrangeOutcome.Arrange.LayoutWidth, arrangedWidth) {
		t.Fatalf("Arrange prerequisite = %#v found=%t, want committed width %g", arrangeOutcome, found, arrangedWidth)
	}
	if !closeModeWidth(desktop.workspace.CanvasLayoutWidth, arrangeOutcome.Arrange.LayoutWidth) {
		t.Fatalf("workspace retained stale pre-Arrange width %g, committed width %g", desktop.workspace.CanvasLayoutWidth, arrangeOutcome.Arrange.LayoutWidth)
	}
	committed := nativeGeometrySnapshot(t, fixture.path)
	boxes, err := displayedModeBoxes(committed, string(workspaceToolbarView), arrangeOutcome.Arrange.LayoutWidth, arrangeOutcome.Arrange.GroupSpacing)
	if err != nil {
		t.Fatal(err)
	}
	wantViewport, err := fitViewportForBoxes(boxes, fitWidth, fitHeight)
	if err != nil {
		t.Fatal(err)
	}
	staleBoxes, err := displayedModeBoxes(committed, string(workspaceToolbarView), initialWidth, arrangeOutcome.Arrange.GroupSpacing)
	if err != nil {
		t.Fatal(err)
	}
	staleViewport, err := fitViewportForBoxes(staleBoxes, fitWidth, fitHeight)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(wantViewport, staleViewport) {
		t.Fatalf("fixture does not distinguish Fit widths %g and %g: viewport=%#v", initialWidth, arrangedWidth, wantViewport)
	}
	if desktop.workspace.Viewport != wantViewport {
		t.Fatalf("Fit used stale pre-Arrange layout: live=%#v want=%#v", desktop.workspace.Viewport, wantViewport)
	}
	if persisted := mustGetNativeViewport(t, fixture.path); persisted == nil || *persisted != wantViewport {
		t.Fatalf("persisted Fit viewport = %#v, want %#v", persisted, wantViewport)
	}
}

func TestNativeFitQueuedBehindWholeEditArrange(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Edit Arrange then Fit", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{layoutWidth: "1800"})
	seedNativeRepositorySettings(t, fixture.path, map[string]string{canvasModeSetting: string(workspaceToolbarEdit)})
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	setNativeWorkspaceZoom(t, d, dispatcher, tester, 3)
	host := committedCanvasBounds(t, tester)
	if err := (&service.SettingsService{}).Set(fixture.path, arrangeGroupSpacingSetting, "240"); err != nil {
		t.Fatal(err)
	}

	started, release := holdNativeArrangeCommit(t, d)
	arrangeID := clickNativeArrangeUntilRunning(t, d, tester)
	awaitSignal(t, started, "held Edit Arrange before Fit")
	if err := tester.Click("Fit View"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	fitID := d.cameraCommandID
	if fitID == 0 || !nativeCommandDependsOn(d.owner, fitID, arrangeID) {
		t.Fatalf("Edit Fit command %d did not queue behind Arrange %d", fitID, arrangeID)
	}
	release()
	awaitCommand(t, d.owner, arrangeID)
	awaitCommand(t, d.owner, fitID)
	finishNativeCameraUI(t, d, dispatcher, tester, fitID)
	arrange, found := d.owner.Outcome(arrangeID)
	if !found || arrange.Status != commandSucceeded || arrange.Arrange == nil ||
		arrange.Arrange.LayoutWidth != 0 || arrange.Arrange.GroupSpacing != 240 {
		t.Fatalf("Edit Arrange did not publish only its committed spacing: %#v", arrange)
	}
	fit, found := d.owner.Outcome(fitID)
	if !found || fit.Status != commandSucceeded {
		t.Fatalf("queued Edit Fit failed: %#v", fit)
	}
	committed := nativeGeometrySnapshot(t, fixture.path)
	boxes, err := displayedModeBoxes(committed, string(workspaceToolbarEdit), float64(host.W)/3, 240)
	if err != nil {
		t.Fatal(err)
	}
	want, err := fitViewportForBoxes(boxes, float64(host.W), float64(host.H))
	if err != nil {
		t.Fatal(err)
	}
	if persisted := mustGetNativeViewport(t, fixture.path); persisted == nil || *persisted != want || d.workspace.Viewport != want {
		t.Fatalf("queued Edit Fit did not use committed geometry: persisted=%#v live=%#v want=%#v", persisted, d.workspace.Viewport, want)
	}
}

func TestNativeArrangeWidthFailureRollsBackGeometryAndFitUsesCommittedProjection(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Fit Partial Arrange Width", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	settings := &service.SettingsService{}
	const oldPersistedWidth = "900"
	if err := settings.Set(fixture.path, canvasViewLayoutWidthSetting, oldPersistedWidth); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if desktop.workspace.LayoutWidthSetting != "" || parseCanvasLayoutWidth(oldPersistedWidth) != desktop.workspace.CanvasLayoutWidth {
		t.Fatalf("fixture did not load its old unconfigured View width: %#v", desktop.workspace)
	}
	initialGeometry := nativeGeometrySnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)
	setNativeWorkspaceZoom(t, desktop, dispatcher, tester, 3)
	host := committedCanvasBounds(t, tester)
	arrangedWidth := float64(host.W) / desktop.workspace.Viewport.Zoom
	if closeModeWidth(arrangedWidth, parseCanvasLayoutWidth(oldPersistedWidth)) {
		t.Fatalf("fixture does not distinguish arranged width from saved width: %g == %s", arrangedWidth, oldPersistedWidth)
	}
	desktop.viewLayoutWidthSet = func(string, float64) error {
		return errors.New("injected View width pre-commit failure")
	}
	hookID := clickNativeArrange(t, desktop, dispatcher, tester)
	if outcome, ok := desktop.owner.Outcome(hookID); !ok || outcome.Status != commandFailed || outcome.Arrange == nil || outcome.Arrange.GeometryCommitted {
		t.Fatalf("View width hook failure committed Arrange: %#v found=%t", outcome, ok)
	}
	if got := nativeGeometrySnapshot(t, fixture.path); !reflect.DeepEqual(got, initialGeometry) || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("View width hook failure changed geometry or history")
	}
	desktop.viewLayoutWidthSet = nil
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.DB.Exec(`CREATE TRIGGER fail_arrange_view_width BEFORE UPDATE ON settings
		WHEN NEW.key = 'canvas_view_layout_width' AND NEW.value != '900'
		BEGIN SELECT RAISE(ABORT, 'injected View width save failure'); END`); err != nil {
		t.Fatal(err)
	}

	arrangeID := clickNativeArrange(t, desktop, dispatcher, tester)
	arrangeOutcome, found := desktop.owner.Outcome(arrangeID)
	if !found || arrangeOutcome.Status != commandFailed || arrangeOutcome.Arrange == nil ||
		arrangeOutcome.Arrange.GeometryCommitted || !closeModeWidth(arrangeOutcome.Arrange.LayoutWidth, arrangedWidth) {
		t.Fatalf("failed atomic Arrange outcome = %#v found=%t, want uncommitted width %g", arrangeOutcome, found, arrangedWidth)
	}
	if !strings.HasPrefix(desktop.arrangeStatus, "Arrange failed:") ||
		!closeModeWidth(desktop.workspace.CanvasLayoutWidth, parseCanvasLayoutWidth(oldPersistedWidth)) {
		t.Fatalf("failed Arrange changed the active projection: status=%q width=%g", desktop.arrangeStatus, desktop.workspace.CanvasLayoutWidth)
	}
	if persisted, err := settings.Get(fixture.path, canvasViewLayoutWidthSetting); err != nil || persisted != oldPersistedWidth {
		t.Fatalf("injected save failure changed stored View width: value=%q err=%v", persisted, err)
	}
	if persisted, err := settings.Get(fixture.path, canvasProjectionGroupSpacingSetting); err != nil || persisted != "" {
		t.Fatalf("failed Arrange persisted projection spacing = %q, %v; want unset", persisted, err)
	}
	if got := nativeGeometrySnapshot(t, fixture.path); !reflect.DeepEqual(got, initialGeometry) {
		t.Fatalf("failed Arrange changed geometry: got=%+v want=%+v", got, initialGeometry)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history {
		t.Fatalf("failed Arrange history = %d, want unchanged %d", got, history)
	}
	if _, err := repo.DB.Exec(`DROP TRIGGER fail_arrange_view_width`); err != nil {
		t.Fatal(err)
	}

	if err := tester.Click("Fit View"); err != nil {
		t.Fatalf("Fit after rolled-back Arrange: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	fitID := desktop.cameraCommandID
	if fitID == 0 {
		t.Fatal("Fit did not enqueue after the rolled-back Arrange")
	}
	desktop.owner.mu.Lock()
	fitCommand := desktop.owner.byID[fitID]
	dependsOn, commandWidth := fitCommand.command.dependsOn, fitCommand.command.fitLayoutWidth
	desktop.owner.mu.Unlock()
	if dependsOn != 0 || !closeModeWidth(commandWidth, parseCanvasLayoutWidth(oldPersistedWidth)) {
		t.Fatalf("standalone Fit captured dependency/width %d/%g, want committed width %s", dependsOn, commandWidth, oldPersistedWidth)
	}
	fitWidth, fitHeight := float64(host.W), float64(host.H)
	awaitCommand(t, desktop.owner, fitID)
	finishNativeCameraUI(t, desktop, dispatcher, tester, fitID)

	committed := nativeGeometrySnapshot(t, fixture.path)
	boxes, err := displayedModeBoxes(committed, string(workspaceToolbarView), parseCanvasLayoutWidth(oldPersistedWidth), desktop.workspace.GroupSpacing)
	if err != nil {
		t.Fatal(err)
	}
	wantViewport, err := fitViewportForBoxes(boxes, fitWidth, fitHeight)
	if err != nil {
		t.Fatal(err)
	}
	if desktop.workspace.Viewport != wantViewport {
		t.Fatalf("Fit did not use the committed projection width after Arrange rollback: got=%#v want=%#v",
			desktop.workspace.Viewport, wantViewport)
	}
	if persisted := mustGetNativeViewport(t, fixture.path); persisted == nil || *persisted != wantViewport {
		t.Fatalf("persisted Fit viewport = %#v, want %#v", persisted, wantViewport)
	}
}

func TestNativeFitIsBlockedWhenPendingArrangeFails(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Fit Failed Arrange Dependency", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	setNativeWorkspaceZoom(t, desktop, dispatcher, tester, 3)
	beforeViewport := desktop.workspace.Viewport
	beforePersisted := mustGetNativeViewport(t, fixture.path)

	started, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	desktop.arrangeCommit = func(string, string, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate) error {
		close(started)
		<-release
		return errors.New("injected Arrange failure before Fit")
	}
	arrangeID := clickNativeArrangeUntilRunning(t, desktop, tester)
	awaitSignal(t, started, "held failing Arrange before queued Fit")
	if err := tester.Click("Fit View"); err != nil {
		t.Fatalf("queue Fit behind failing Arrange: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	fitID := desktop.cameraCommandID
	if fitID == 0 || !nativeCommandDependsOn(desktop.owner, fitID, arrangeID) {
		t.Fatalf("Fit command %d does not depend on pending Arrange %d", fitID, arrangeID)
	}
	close(release)
	awaitCommand(t, desktop.owner, arrangeID)
	awaitCommand(t, desktop.owner, fitID)
	for attempts := 0; attempts < 12 &&
		(desktop.arrangeCommandID == arrangeID || desktop.cameraStatus == "Fitting canvas…"); attempts++ {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	arrangeOutcome, arrangeFound := desktop.owner.Outcome(arrangeID)
	fitOutcome, fitFound := desktop.owner.Outcome(fitID)
	if !arrangeFound || arrangeOutcome.Status != commandFailed || !strings.HasPrefix(desktop.arrangeStatus, "Arrange failed:") {
		t.Fatalf("failed Arrange result/status = %#v found=%t status=%q", arrangeOutcome, arrangeFound, desktop.arrangeStatus)
	}
	if !fitFound || fitOutcome.Status != commandBlocked {
		t.Fatalf("Fit ran after its Arrange dependency failed: %#v found=%t", fitOutcome, fitFound)
	}
	if desktop.workspace.Viewport != beforeViewport {
		t.Fatalf("blocked Fit changed the live camera: got=%#v want=%#v", desktop.workspace.Viewport, beforeViewport)
	}
	afterPersisted := mustGetNativeViewport(t, fixture.path)
	if beforePersisted == nil && afterPersisted != nil || beforePersisted != nil && (afterPersisted == nil || *afterPersisted != *beforePersisted) {
		t.Fatalf("blocked Fit changed persisted viewport: before=%#v after=%#v", beforePersisted, afterPersisted)
	}
}

func TestNavigationWaitsForFailedFitBehindModeTransition(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Navigation Fit Dependency", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	started, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	desktop.modeCommit = func(string, string, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate) error {
		close(started)
		<-release
		return errors.New("injected mode failure before navigation")
	}
	modeID := startNativeCanvasMode(t, desktop, tester, string(workspaceToolbarView))
	awaitSignal(t, started, "held mode before Fit and navigation")
	if err := tester.Click("Fit View"); err != nil {
		t.Fatalf("queue Fit behind pending mode: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	fitID := desktop.cameraCommandID
	if fitID == 0 || !nativeCommandDependsOn(desktop.owner, fitID, modeID) {
		t.Fatalf("Fit command %d does not depend on pending mode %d", fitID, modeID)
	}
	invalid := filepath.Join(t.TempDir(), "invalid-repository")
	if err := os.WriteFile(invalid, []byte("not a repository"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop.openRepositoryForSwitch(invalid)
	navigationID := desktop.activeID
	if navigationID == 0 || !desktop.loading || !nativeCommandDependsOn(desktop.owner, navigationID, fitID) {
		t.Fatalf("navigation did not wait for pending Fit: id=%d loading=%t", navigationID, desktop.loading)
	}
	close(release)
	awaitCommand(t, desktop.owner, modeID)
	awaitCommand(t, desktop.owner, fitID)
	awaitCommand(t, desktop.owner, navigationID)
	for attempts := 0; attempts < 12 && desktop.loading; attempts++ {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	modeOutcome, modeFound := desktop.owner.Outcome(modeID)
	fitOutcome, fitFound := desktop.owner.Outcome(fitID)
	navigationOutcome, navigationFound := desktop.owner.Outcome(navigationID)
	if !modeFound || modeOutcome.Status != commandFailed || !fitFound || fitOutcome.Status != commandBlocked ||
		!navigationFound || navigationOutcome.Status != commandBlocked {
		t.Fatalf("failed dependency chain outcomes = mode %#v, Fit %#v, navigation %#v",
			modeOutcome, fitOutcome, navigationOutcome)
	}
	if desktop.loading || desktop.workspace == nil || desktop.workspace.Repository.Path != fixture.path {
		t.Fatalf("blocked navigation replaced the active workspace: loading=%t workspace=%#v", desktop.loading, desktop.workspace)
	}
	if !strings.HasPrefix(desktop.cameraStatus, "Camera not saved:") || !tester.HasText(cameraUnsavedSuffix[1:]) ||
		desktop.revealNotice.Peek().title != "Repository switch failed" {
		t.Fatalf("Fit/navigation failure notice was lost: camera=%q navigation=%q texts=%q",
			desktop.cameraStatus, desktop.errorText, tester.Texts())
	}
}
