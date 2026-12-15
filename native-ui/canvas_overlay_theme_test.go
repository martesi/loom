package nativeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasFocusAndLinkOverlaysFollowLiveTheme(t *testing.T) {
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			isolateConfigDir(t)
			fixture := seedNativeModeFixture(t, "Overlay Themes")
			d := NewDesktop(nil)
			q := attachPaletteTestDispatcher(t, d)
			d.openRepository(fixture.path)
			awaitDesktopLoad(t, d, q)
			dark := ui.NewSignal(false)
			v := ui.NewTester(func() {
				c := ui.Current()
				d.View()
				ui.Effect(func() {
					theme := ui.LightTheme()
					if dark.Get() {
						theme = ui.DarkTheme()
					}
					c.SetTheme(theme)
				})
			}, size[0], size[1])
			v.Frame()
			state := func(label string) ui.AccessInfo {
				t.Helper()
				n, ok := v.AccessNamed(label)
				if !ok {
					t.Fatalf("missing %q: %v", label, v.Texts())
				}
				return n
			}
			click := func(label string) {
				t.Helper()
				if err := v.Click(label); err != nil {
					t.Fatal(err)
				}
				v.Frame()
			}
			focus := func(label string) {
				t.Helper()
				if err := v.Focus(label); err != nil {
					t.Fatal(err)
				}
				v.Frame()
			}
			contrast := func(label string, start, end float32) {
				t.Helper()
				b := state(label).Bounds
				img := v.Image()
				bg := img.RGBAAt(int(b.X+18), int(b.Y+6))
				ink := 0
				for x := int(b.X + start); x < int(b.X+end); x++ {
					for y := int(b.Y + b.H/2 - 6); y < int(b.Y+b.H/2+7); y++ {
						c := img.RGBAAt(x, y)
						delta := int(c.G) - int(bg.G)
						if dark.Get() && delta >= 75 || !dark.Get() && delta <= -75 {
							ink++
						}
					}
				}
				if ink < 8 || dark.Get() && max(bg.R, bg.G, bg.B) >= 75 || !dark.Get() && min(bg.R, bg.G, bg.B) <= 190 {
					t.Errorf("%q dark=%t: background=%v, %d contrasting ink pixels", label, dark.Get(), bg, ink)
				}
			}
			beforeHost, beforeViewport := d.canvasHost, d.workspace.Viewport
			v.Key(ui.Cmd, ui.KeyBackslash)
			v.Frame()
			focus("Exit Focus Canvas")
			oldExit := state("Exit Focus Canvas")
			for _, theme := range []bool{true, false, true} {
				dark.Set(theme)
				v.Frame()
				if exit := state("Exit Focus Canvas"); !exit.Focused || exit.Bounds != oldExit.Bounds || d.canvasHost != beforeHost || d.workspace.Viewport != beforeViewport {
					t.Fatalf("theme changed Focus Canvas geometry or focus: %+v", exit)
				}
				contrast("Exit Focus Canvas", 45, 168)
			}
			v.Key(0, ui.KeyEnter)
			v.Frame()
			if d.focusCanvas || !d.canvasHost.Focused() {
				t.Fatal("Enter did not restore Canvas focus")
			}
			dark.Set(false)
			v.Frame()
			click("Edit")
			finishNativeCanvasMode(t, d, q, v, d.modeCommandID)
			click("Fit View")
			if d.cameraCommandID != 0 {
				awaitCommand(t, d.owner, d.cameraCommandID)
				finishNativeCameraUI(t, d, q, v, d.cameraCommandID)
			}
			anchor := fixture.ids["a.png"]
			click(canvasAssetLabel(anchor, "a.png"))
			focus("Start link")
			v.Key(0, ui.KeyEnter)
			v.Frame()
			v.Key(0, ui.KeyTab)
			v.Key(0, ui.KeyTab)
			v.Frame()
			oldSource, oldPanel := state("Source"), state("Pending link")
			host, viewport := d.canvasHost, d.workspace.Viewport
			if !oldSource.Focused || !state("Destination").Checked {
				t.Fatal("pending link did not keep the default direction and keyboard path")
			}
			for _, theme := range []bool{true, false, true} {
				dark.Set(theme)
				v.Frame()
				source, panel := state("Source"), state("Pending link")
				if source.Bounds != oldSource.Bounds || panel.Bounds != oldPanel.Bounds || source.Checked || !source.Focused ||
					!state("Destination").Checked || d.selectedID != anchor || d.canvasHost != host || d.workspace.Viewport != viewport {
					t.Fatalf("theme moved or changed pending link: source=%+v, panel=%+v", source, panel)
				}
				contrast("Source", 14, 58)
				contrast("Destination", 3, 69)
			}
			v.Key(0, ui.KeySpace)
			v.Frame()
			if n := state("Source"); !n.Checked || !n.Focused || d.currentCanvasConnectOnUI().tool != connectCanvasSource {
				t.Fatalf("Space did not flip the role or keep focus: %+v", n)
			}
			v.Key(0, ui.KeyEscape)
			v.Frame()
			if _, ok := v.AccessNamed("Pending link"); ok || !v.Focused("Start link") || d.selectedID != anchor || d.workspace.Viewport != viewport {
				t.Fatal("Escape did not restore Start link, selection and camera")
			}
		})
	}
}
