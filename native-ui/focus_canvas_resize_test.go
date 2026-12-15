package nativeui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFocusCanvasExitTracksWindowHeight(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedNativeModeFixture(t, "Focus Canvas")
	d, _, v := openPreviewWindowMedia(t, fixture.path)
	host, viewport, selected := d.canvasHost, d.workspace.Viewport, d.selectedID
	before := len(v.Untracked())
	v.Key(ui.Cmd, ui.KeyBackslash)
	v.Frame()
	if !d.focusCanvas {
		t.Fatal("shortcut did not enter Focus Canvas")
	}
	if err := v.Focus("Exit Focus Canvas"); err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]float32{{1200, 800}, {680, 480}, {1200, 800}} {
		v.Resize(size[0], size[1])
		v.Frame()
		exit, ok := v.AccessNamed("Exit Focus Canvas")
		if !ok || !exit.Focused || exit.Bounds.Y != size[1]/2-24 || exit.Bounds.H != 48 {
			t.Errorf("focus exit after %v: %v, found=%t", size, exit, ok)
		}
		if host != d.canvasHost || viewport != d.workspace.Viewport || selected != d.selectedID {
			t.Fatal("resize replaced Canvas or changed viewport/selection")
		}
	}
	for _, at := range v.Untracked()[before:] {
		if strings.Contains(at, "workspace_canvas_shell.go:") {
			t.Errorf("Focus Canvas read window height outside its position binding at %s", at)
		}
	}
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if d.focusCanvas || !d.canvasHost.Focused() || d.canvasHost != host {
		t.Fatal("Enter did not exit Focus Canvas and restore focus on the same Canvas")
	}
}
