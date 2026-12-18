package nativeui

import (
	"math"
	"testing"

	"loom/internal/service"
)

func TestNativePaletteCameraActionsResetAroundHostCenterAndClampZoom(t *testing.T) {
	repositoryPath, _ := createZoomJourneyRepository(t)
	desktop, dispatcher, tester := openCameraCloseReopenCanvas(t, repositoryPath)
	serviceAPI := &service.ImageService{}

	setNativeWorkspaceZoom(t, desktop, dispatcher, tester, 1.7)
	before := desktop.workspace.Viewport
	host := committedCanvasBounds(t, tester)
	centerX, centerY := float64(host.W)/2, float64(host.H)/2
	wantReset := service.Viewport{
		X:    centerX - (centerX-before.X)/before.Zoom,
		Y:    centerY - (centerY-before.Y)/before.Zoom,
		Zoom: 1,
	}
	runWorkspaceCommand(t, desktop, tester, "reset-zoom")
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, wantReset)
	if !closeModeWidth(desktop.workspace.Viewport.X, wantReset.X) ||
		!closeModeWidth(desktop.workspace.Viewport.Y, wantReset.Y) {
		t.Fatalf("Reset zoom did not preserve the host-center world point: got=%#v want=%#v", desktop.workspace.Viewport, wantReset)
	}

	setNativeWorkspaceZoom(t, desktop, dispatcher, tester, 3.9)
	wantZoomIn := zoomViewport(desktop.workspace.Viewport, 1.2)
	runWorkspaceCommand(t, desktop, tester, "zoom-in")
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, wantZoomIn)
	if wantZoomIn.Zoom != 4 {
		t.Fatalf("palette zoom-in did not clamp to 4: %#v", wantZoomIn)
	}

	setNativeWorkspaceZoom(t, desktop, dispatcher, tester, 0.06)
	wantZoomOut := zoomViewport(desktop.workspace.Viewport, 1/1.2)
	runWorkspaceCommand(t, desktop, tester, "zoom-out")
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, wantZoomOut)
	if wantZoomOut.Zoom != 0.05 || math.IsNaN(desktop.workspace.Viewport.Zoom) {
		t.Fatalf("palette zoom-out did not clamp to 0.05: %#v", desktop.workspace.Viewport)
	}
}
