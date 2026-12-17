package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasAssetsOverlayAndResizeWithoutReflow(t *testing.T) {
	d, _, tester, _ := openCanvasPointerFixture(t)
	view := d.workspace.Viewport
	for _, size := range []ui.Size{{Width: 1200, Height: 800}, {Width: 680, Height: 480}, {Width: 1200, Height: 800}} {
		tester.Resize(size.Width, size.Height)
		tester.Frame()
		if !d.drawerAssetsVisibleOnUI() {
			openCatalogDrawer(t, tester)
		}
		panel, ok := tester.AccessByRole(ui.RoleRegion, "Assets drawer")
		box := panel.Bounds
		if !ok || box.X < 12 || box.X > 20 || box.Y <= 32 || box.W != floatingAssetsWidth-2 ||
			box.Y+box.H > size.Height {
			t.Fatalf("Assets drawer moved or clipped at %v: %+v", size, box)
		}
		if bounds := committedCanvasBounds(t, tester); bounds != (ui.Rect{W: size.Width, H: size.Height}) || d.workspace.Viewport != view {
			t.Fatalf("viewport changed while Assets was open: %+v / %+v", bounds, d.workspace.Viewport)
		}
		for _, label := range []string{"Inspector drawer", "Pin Assets drawer", "Resize Assets shelf"} {
			if _, available := tester.AccessNamed(label); available {
				t.Fatalf("retired control %q returned at %v", label, size)
			}
		}
	}
	closeCatalogDrawer(t, tester)
	if d.drawerAssetsVisibleOnUI() || !tester.Focused("Assets") || d.workspace.Viewport != view {
		t.Fatal("closing Assets should restore its trigger without moving Canvas")
	}
}
