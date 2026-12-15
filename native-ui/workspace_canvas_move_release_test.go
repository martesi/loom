package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasMoveStaysAtReleaseUntilCommit(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	api := &service.ImageService{}
	vp := service.Viewport{X: 180, Y: 30, Zoom: 1}
	d.changeCamera(vp)
	awaitCurrentCamera(t, d, dispatch, tester, api, vp)
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	p := ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2}
	end := ui.Point{X: p.X - 106, Y: p.Y}
	tester.Press(p, 0)
	tester.MoveTo(ui.Point{X: p.X - 6, Y: p.Y})
	tester.MoveTo(end)
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, -100, 0)
	tester.Release(end)
	tester.Frame()
	// The real repository command is running; stop the queued UI result
	// from publishing until the first released frame has been inspected.
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, -100, 0)
	if d.arrangeCommandID == 0 || d.arrangeStatus != "Move images pending…" {
		t.Fatalf("release pose must not report durable success: %q", d.arrangeStatus)
	}
	awaitCanvasEdit(t, d, dispatch, tester, "Move images complete.")
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, -100, 0)
}
