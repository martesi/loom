package nativeui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasWorkspaceKeepsThemeReadsBound(t *testing.T) {
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			isolateConfigDir(t)
			fixture := seedArchivedAssetsFixture(t, "Canvas theme reads")
			d := NewDesktop(nil)
			q := attachPaletteTestDispatcher(t, d)
			v := ui.NewTester(d.View, size[0], size[1])
			v.Frame()
			d.openRepository(fixture.path)
			awaitDesktopLoad(t, d, q)
			v.Frame()

			click := func(label string) {
				t.Helper()
				if err := v.Click(label); err != nil {
					t.Fatal(err)
				}
				v.Frame()
			}
			click("Assets")
			click("Pin Assets drawer")
			click("Asset list view")
			click("Asset gallery view")
			for _, mode := range []string{"Edit", "View"} {
				click(mode)
				finishNativeCanvasMode(t, d, q, v, d.modeCommandID)
				if state, ok := v.AccessByRole(ui.RoleToggleButton, mode); !ok || !state.Checked {
					t.Fatalf("mode %s not active: %+v", mode, state)
				}
			}
			host, viewport, selected := d.canvasHost, d.workspace.Viewport, d.selectedID
			v.Resize(size[0]+40, size[1]+20)
			v.Frame()
			if d.canvasHost != host || d.workspace.Viewport != viewport || d.selectedID != selected {
				t.Fatal("resize changed Canvas, camera or selection")
			}
			for _, at := range v.Untracked() {
				for _, file := range []string{"workspace.go", "workspace_canvas.go", "workspace_canvas_shell.go", "desktop_drawer_assets.go", "floating_assets.go"} {
					if strings.Contains(filepath.ToSlash(at), "/"+file+":") {
						t.Errorf("Canvas read outside its binding: %s", at)
					}
				}
			}
		})
	}
}
