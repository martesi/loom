package nativeui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeResetZoomCentersInitialAndSettledResize(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath, placedID := createZoomJourneyRepository(t)
	serviceAPI := &service.ImageService{}
	initial := service.Viewport{X: 400, Y: 200, Zoom: 0.8}
	if err := serviceAPI.SetViewport(repositoryPath, initial); err != nil {
		t.Fatal(err)
	}
	baseline := snapshotZoomJourney(t, repositoryPath)

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(repositoryPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()
	if err := tester.Click("Canvas"); err != nil {
		t.Fatalf("open Canvas page: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	tester.Frame()
	canvas := &zoomJourneyCanvas{}
	canvas.assert(t, desktop, tester, placedID, 40, 35, initial)
	initialBounds := committedCanvasBounds(t, tester)
	if initialBounds.W <= 0 || initialBounds.H <= 0 {
		relationships, _ := tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
		t.Fatalf("initial committed canvas host bounds are empty: host=%#v relationships=%#v",
			initialBounds, relationships.Bounds)
	}
	want := requireResetCameraViewport(t, initial, initialBounds)
	if got := clickAndAwaitResetCamera(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID); got != want {
		t.Fatalf("initial reset viewport = %#v, want %#v", got, want)
	}

	resizedViewport := service.Viewport{
		X:    float64(initialBounds.W)/2 - 40*0.37,
		Y:    float64(initialBounds.H)/2 - 35*0.37,
		Zoom: 0.37,
	}
	desktop.changeCamera(resizedViewport)
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, resizedViewport)
	canvas.assert(t, desktop, tester, placedID, 40, 35, resizedViewport)

	tester.SetSize(1440, 960)
	tester.Frame()
	tester.Frame()
	resizedBounds := committedCanvasBounds(t, tester)
	if resizedBounds.W <= initialBounds.W || resizedBounds.H <= initialBounds.H {
		t.Fatalf("settled resize did not grow the committed canvas host: initial=%#v resized=%#v", initialBounds, resizedBounds)
	}
	canvas.assert(t, desktop, tester, placedID, 40, 35, resizedViewport)
	want = requireResetCameraViewport(t, resizedViewport, resizedBounds)
	if got := clickAndAwaitResetCamera(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID); got != want {
		t.Fatalf("post-resize reset viewport = %#v, want %#v", got, want)
	}
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)
}

func clickAndAwaitResetCamera(
	t *testing.T,
	desktop *Desktop,
	dispatcher *queuedDispatcher,
	tester *ui.Tester,
	serviceAPI *service.ImageService,
	canvas *zoomJourneyCanvas,
	placedID int64,
) service.Viewport {
	t.Helper()
	want := requireResetCameraViewport(t, desktop.workspace.Viewport, committedCanvasBounds(t, tester))
	if err := tester.Click("Reset camera"); err != nil {
		t.Fatalf("reset native camera: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	canvas.assert(t, desktop, tester, placedID, 40, 35, want)
	if desktop.cameraCommandID == 0 {
		t.Fatal("reset camera did not enqueue a viewport save")
	}
	awaitCommand(t, desktop.owner, desktop.cameraCommandID)
	awaitCameraStatus(t, desktop, dispatcher, tester, "Camera saved.")
	if persisted := getStoredZoomViewport(t, serviceAPI, desktop.workspace.Repository.Path); persisted != want {
		t.Fatalf("reset full viewport in SQLite = %#v, want %#v", persisted, want)
	}
	return want
}

func committedCanvasBounds(t *testing.T, tester *ui.Tester) ui.Rect {
	t.Helper()
	canvas, found := tester.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !found {
		t.Fatalf("committed Canvas viewport region is missing: texts=%q", tester.Texts())
	}
	return canvas.Bounds
}

func requireResetCameraViewport(t *testing.T, viewport service.Viewport, bounds ui.Rect) service.Viewport {
	t.Helper()
	reset, ok := resetCameraViewport(viewport, bounds)
	if !ok {
		t.Fatalf("cannot reset camera from viewport=%#v and committed bounds=%#v", viewport, bounds)
	}
	return reset
}

func TestResetCameraViewportFormulaAndBoundaries(t *testing.T) {
	bounds := ui.Rect{X: 110, Y: 70, W: 900, H: 700}
	tests := []struct {
		name     string
		viewport service.Viewport
		bounds   ui.Rect
		want     service.Viewport
		ok       bool
	}{
		{
			name:     "zoom in",
			viewport: service.Viewport{X: 20, Y: 50, Zoom: 0.5},
			bounds:   bounds,
			want:     service.Viewport{X: -410, Y: -250, Zoom: 1},
			ok:       true,
		},
		{
			name:     "zoom out",
			viewport: service.Viewport{X: 30, Y: 70, Zoom: 2},
			bounds:   bounds,
			want:     service.Viewport{X: 240, Y: 210, Zoom: 1},
			ok:       true,
		},
		{name: "missing bounds", viewport: service.Viewport{Zoom: 1}},
		{name: "empty width", viewport: service.Viewport{Zoom: 1}, bounds: ui.Rect{H: 700}},
		{name: "empty height", viewport: service.Viewport{Zoom: 1}, bounds: ui.Rect{W: 900}},
		{name: "negative width", viewport: service.Viewport{Zoom: 1}, bounds: ui.Rect{W: -1, H: 700}},
		{name: "invalid width", viewport: service.Viewport{Zoom: 1}, bounds: ui.Rect{W: float32(math.NaN()), H: 700}},
		{name: "invalid height", viewport: service.Viewport{Zoom: 1}, bounds: ui.Rect{W: 900, H: float32(math.Inf(1))}},
		{name: "zero zoom", viewport: service.Viewport{Zoom: 0}, bounds: bounds},
		{name: "negative zoom", viewport: service.Viewport{Zoom: -1}, bounds: bounds},
		{name: "invalid zoom", viewport: service.Viewport{Zoom: math.NaN()}, bounds: bounds},
		{name: "infinite zoom", viewport: service.Viewport{Zoom: math.Inf(1)}, bounds: bounds},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := resetCameraViewport(test.viewport, test.bounds)
			if ok != test.ok || got != test.want {
				t.Fatalf("resetCameraViewport(%#v, %#v) = (%#v, %t), want (%#v, %t)",
					test.viewport, test.bounds, got, ok, test.want, test.ok)
			}
		})
	}
}
