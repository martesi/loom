package nativeui

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasWorldProjectionInvalidatesLayoutInputs(t *testing.T) {
	viewport := service.Viewport{Zoom: 1}
	w := &WorkspaceData{
		Canvas: &service.CanvasData{
			Images: []service.ImageInfo{
				{ID: 1, CanvasW: 100, CanvasH: 80},
				{ID: 2, CanvasW: 100, CanvasH: 80},
			},
			Relationships: []service.RelationshipInfo{{SourceImageID: 1, DerivedImageID: 2}},
		},
		Viewport: viewport,
	}
	check := func(mode string, width, spacing float64) []canvasWorldBox {
		t.Helper()
		boxes := w.canvasWorldBoxes(mode, width, spacing)
		if len(boxes) != 2 {
			t.Fatalf("projected %d boxes, want 2", len(boxes))
		}
		screen := displayCanvasWorld(boxes, w.Viewport)
		want := displayedCanvasBoxesForMode(w.Canvas.Images, w.Canvas.Relationships, mode, w.Viewport, width, spacing)
		if !reflect.DeepEqual(screen, want) {
			t.Fatalf("cached projection disagrees with direct layout: %v != %v", screen, want)
		}
		return boxes
	}
	view := check("view", 1200, 120)
	edit := check("edit", 1200, 120)
	if &view[0] == &edit[0] || &check("view", 1200, 120)[0] != &view[0] {
		t.Fatal("alternating between View and Edit lost the cached projection for one mode")
	}
	width := check("view", 600, 120)
	spacing := check("view", 600, 180)
	if &view[0] == &width[0] || &width[0] == &spacing[0] {
		t.Fatal("width and spacing must each invalidate the cached projection")
	}
	next := *w.Canvas
	next.Relationships = nil
	w.Canvas = &next
	if boxes := w.canvasWorldBoxes("view", 600, 180); len(boxes) != 0 {
		t.Fatalf("new unlink snapshot reused stale View boxes: %+v", boxes)
	}
}

func TestNativeCanvasPanAndPaletteReuseWorldProjection(t *testing.T) {
	d, _, window, fixture := openCanvasPointerFixture(t)
	entry := &d.workspace.canvasProjection.modes[1] // The fixture opens in Edit.
	initial := entry.boxes
	if len(initial) == 0 {
		t.Fatal("fixture must paint a non-empty Canvas")
	}
	before := canvasPointerCard(t, window, fixture, "a.png", false)
	host := committedCanvasBounds(t, window)
	x, y := host.X+80, host.Y+240
	window.PressButton(ui.Point{X: x, Y: y}, 2, 1)
	for _, dx := range []float32{30, 60} {
		window.MoveTo(ui.Point{X: x + dx, Y: y})
		after := canvasPointerCard(t, window, fixture, "a.png", false)
		if after.X != before.X+dx || after.Y != before.Y {
			t.Fatalf("camera did not move the rendered card: %v -> %v", before, after)
		}
		if len(entry.boxes) == 0 || &entry.boxes[0] != &initial[0] {
			t.Fatal("a pan frame rebuilt world geometry")
		}
	}
	window.ReleaseButton(ui.Point{X: x + 60, Y: y}, 2)
	window.Key(ui.Cmd, ui.KeyK)
	if !d.palette.Open {
		t.Fatal("the mounted command palette did not open")
	}
	if len(entry.boxes) == 0 || &entry.boxes[0] != &initial[0] {
		t.Fatal("panning or the command palette rebuilt world geometry")
	}
}
