package nativeui

import (
	"errors"
	"reflect"
	"testing"

	"loom/internal/service"
)

func TestNativeFitAfterViewTransitionUsesCommittedModeLayout(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Fit View Dependency", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	initialWidth := desktop.workspace.CanvasLayoutWidth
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
	if err := tester.Click("Fit"); err != nil {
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
	if err := tester.Click("Fit"); err != nil {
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
