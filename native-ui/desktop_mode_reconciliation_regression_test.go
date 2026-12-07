package nativeui

import (
	"errors"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeModeRetrySurvivesSourceModeReconciliation(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Mode Retry Reconciliation")
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	settings := &service.SettingsService{}
	desktop.modeSettingsSet = func(path, key, value string) error {
		if key == canvasModeSetting && value == string(workspaceToolbarEdit) {
			return errors.New("injected mode setting failure")
		}
		return settings.Set(path, key, value)
	}
	desktop.modeReload = func(string) (*service.CanvasData, string, service.Viewport, bool, error) {
		return nil, "", service.Viewport{}, false, errors.New("injected failure reload error")
	}
	history := countNativeArrangeHistory(t, fixture.path)

	first := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	firstOutcome, found := desktop.owner.Outcome(first)
	if !found || firstOutcome.Status != commandFailed || firstOutcome.Mode == nil || !firstOutcome.Mode.GeometryCommitted ||
		!firstOutcome.Mode.ReconciliationRequired {
		t.Fatalf("partial transition with failed failure-reload = %#v found=%t", firstOutcome, found)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("initial confirmed geometry commit history = %d, want %d", got, history+1)
	}
	if !desktop.modeRetry.matches(fixture.path, desktop.generation, string(workspaceToolbarEdit)) {
		t.Fatalf("confirmed partial commit did not arm retry: %#v", desktop.modeRetry)
	}

	desktop.modeReload = nil
	reload := clickNativeCanvasReload(t, desktop, dispatcher, tester)
	if reload.Status != commandSucceeded || desktop.modeReconciliationRequired || desktop.workspace.Mode != string(workspaceToolbarView) {
		t.Fatalf("source-mode reconciliation = %#v gate=%t mode=%q", reload, desktop.modeReconciliationRequired, desktop.workspace.Mode)
	}
	if !desktop.modeRetry.matches(fixture.path, desktop.generation, string(workspaceToolbarEdit)) {
		t.Fatalf("successful source-mode reconciliation erased confirmed retry: %#v", desktop.modeRetry)
	}

	desktop.modeSettingsSet = nil
	retry := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if result, ok := desktop.owner.Outcome(retry); !ok || result.Status != commandSucceeded || desktop.workspace.Mode != string(workspaceToolbarEdit) {
		t.Fatalf("mode retry after source reconciliation = %#v found=%t mode=%q", result, ok, desktop.workspace.Mode)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("retry after reconciliation duplicated displayed geometry history: got=%d want=%d", got, history+1)
	}
	if desktop.modeRetry != (modeGeometryRetryState{}) {
		t.Fatalf("successful mode retry left stale retry state: %#v", desktop.modeRetry)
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
	initialWidth := desktop.workspace.CanvasLayoutWidth
	if initialWidth <= 0 {
		t.Fatalf("initial render did not sample a fallback width: %g", initialWidth)
	}

	tester.SetSize(720, 800)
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
	if !closeModeWidth(desktop.workspace.CanvasLayoutWidth, initialWidth) {
		t.Fatalf("renderer cache unexpectedly refreshed before transition: cached=%g initial=%g", desktop.workspace.CanvasLayoutWidth, initialWidth)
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
