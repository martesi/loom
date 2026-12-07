package nativeui

import (
	"fmt"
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
	centerX, centerY := float64(initialBounds.W)/2, float64(initialBounds.H)/2
	want := service.Viewport{
		X:    centerX - (centerX-initial.X)/initial.Zoom,
		Y:    centerY - (centerY-initial.Y)/initial.Zoom,
		Zoom: 1,
	}
	initialReset := clickAndAwaitResetCamera(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, want)
	if initialReset != want {
		t.Fatalf("initial reset viewport = %#v, want %#v", initialReset, want)
	}
	assertWorldCenterPreserved(t, initial, initialReset, initialBounds)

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
	centerX, centerY = float64(resizedBounds.W)/2, float64(resizedBounds.H)/2
	want = service.Viewport{
		X:    centerX - (centerX-resizedViewport.X)/resizedViewport.Zoom,
		Y:    centerY - (centerY-resizedViewport.Y)/resizedViewport.Zoom,
		Zoom: 1,
	}
	resizedReset := clickAndAwaitResetCamera(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, want)
	if resizedReset != want {
		t.Fatalf("post-resize reset viewport = %#v, want %#v", resizedReset, want)
	}
	assertWorldCenterPreserved(t, resizedViewport, resizedReset, resizedBounds)
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)

	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("return to Recent after camera reset: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace != nil || !tester.HasText("RECENT") || len(desktop.recent) != 1 {
		t.Fatalf("Recent did not show the reset repository: workspace=%#v recent=%#v texts=%q",
			desktop.workspace, desktop.recent, tester.Texts())
	}
	recentRepository := desktop.recent[0]
	recentLabel := fmt.Sprintf("%s, %s, %d images, %s", recentRepository.Name, recentRepository.Path,
		recentRepository.ImageCount, recentRepository.OpenedAt)
	if err := tester.Click(recentLabel); err != nil {
		t.Fatalf("reopen reset repository from Recent: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != repositoryPath {
		t.Fatalf("reopened repository = %#v, want path %q", desktop.workspace, repositoryPath)
	}
	if err := tester.Click("Canvas"); err != nil {
		t.Fatalf("reopen Canvas after camera reset: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Viewport != want || !desktop.workspace.ViewportSaved {
		t.Fatalf("reopened live camera = %#v saved=%t; want persisted viewport %#v",
			desktop.workspace, desktop.workspace != nil && desktop.workspace.ViewportSaved, want)
	}
	canvas.assert(t, desktop, tester, placedID, 40, 35, want)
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
	want service.Viewport,
) service.Viewport {
	t.Helper()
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
	return desktop.workspace.Viewport
}

func committedCanvasBounds(t *testing.T, tester *ui.Tester) ui.Rect {
	t.Helper()
	canvas, found := tester.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !found {
		t.Fatalf("committed Canvas viewport region is missing: texts=%q", tester.Texts())
	}
	return canvas.Bounds
}

func assertWorldCenterPreserved(t *testing.T, before, after service.Viewport, bounds ui.Rect) {
	t.Helper()
	centerX, centerY := float64(bounds.W)/2, float64(bounds.H)/2
	beforeX, beforeY := (centerX-before.X)/before.Zoom, (centerY-before.Y)/before.Zoom
	afterX, afterY := (centerX-after.X)/after.Zoom, (centerY-after.Y)/after.Zoom
	if math.Abs(beforeX-afterX) > 1e-9 || math.Abs(beforeY-afterY) > 1e-9 {
		t.Fatalf("reset moved host-center world point: before=(%.12f, %.12f) after=(%.12f, %.12f) beforeViewport=%#v afterViewport=%#v bounds=%#v",
			beforeX, beforeY, afterX, afterY, before, after, bounds)
	}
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
