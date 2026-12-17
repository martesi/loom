package nativeui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
	"loom/internal/service"
)

func requireCenteredRelationshipEndpoint(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, id int64, name string, zoom float64) {
	t.Helper()
	if d.page != canvasPage || d.selectedID != id || len(d.selectedCanvasEdges) != 0 || d.cameraCommandID == 0 {
		t.Fatalf("Go selected %d on page %v; expected Canvas asset %d and camera save, edges=%v camera=%d",
			d.selectedID, d.page, id, d.selectedCanvasEdges, d.cameraCommandID)
	}
	cameraID := d.cameraCommandID
	awaitCommand(t, d.owner, cameraID)
	finishNativeCameraUI(t, d, dispatcher, tester, cameraID)
	viewport := d.workspace.Viewport
	saved, err := (&service.ImageService{}).GetViewport(d.workspace.Repository.Path)
	if err != nil || saved == nil || *saved != viewport || viewport.Zoom != zoom {
		t.Fatalf("Go failed to persist centered camera at unchanged zoom: saved=%+v current=%+v zoom=%f err=%v", saved, viewport, zoom, err)
	}
	box := requirePageButton(t, tester, d, canvasPage, canvasAssetLabel(id, name)).Bounds
	canvas := committedCanvasBounds(t, tester)
	if math.Abs(float64(box.X+box.W/2-(canvas.X+canvas.W/2))) > 1 ||
		math.Abs(float64(box.Y+box.H/2-(canvas.Y+canvas.H/2))) > 1 {
		t.Fatalf("Go did not center its Canvas target: card=%+v canvas=%+v", box, canvas)
	}
}
