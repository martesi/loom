package nativeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasMenusFollowLiveTheme(t *testing.T) {
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			isolateConfigDir(t)
			fixture := seedArchivedAssetsFixture(t, "Synthetic Theme")
			d := NewDesktop(nil)
			queue := attachPaletteTestDispatcher(t, d)
			d.openRepository(fixture.path)
			awaitDesktopLoad(t, d, queue)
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
			click := func(label string) {
				t.Helper()
				if err := v.Click(label); err != nil {
					t.Fatal(err)
				}
				v.Frame()
			}
			row := func(label string) ui.AccessInfo {
				t.Helper()
				n, ok := v.AccessNamed(label)
				if !ok {
					t.Fatalf("missing %q: %v", label, v.Texts())
				}
				return n
			}
			verify := func(label string) {
				t.Helper()
				initial := row(label)
				for _, isDark := range []bool{true, false, true} {
					dark.Set(isDark)
					v.Frame()
					n := row(label)
					if n.Bounds != initial.Bounds || n.Focused != initial.Focused || n.Checked != initial.Checked || n.Disabled != initial.Disabled {
						t.Fatalf("%q changed bounds or state: %+v -> %+v", label, initial, n)
					}
					b := n.Bounds
					pixels := v.Image()
					background := pixels.RGBAAt(int(b.X+b.W/2), int(b.Y+b.H-4))
					ink := 0
					for x := int(b.X + 28); x < int(b.X+100); x++ {
						for y := int(b.Y + 6); y < int(b.Y+b.H-6); y++ {
							c := pixels.RGBAAt(x, y)
							delta := int(c.G) - int(background.G)
							if isDark && delta >= 75 || !isDark && delta <= -75 {
								ink++
							}
						}
					}
					if ink < 8 || isDark && max(background.R, background.G, background.B) >= 70 || !isDark && min(background.R, background.G, background.B) <= 200 {
						t.Errorf("%q dark=%t: background=%v, %d contrasting label pixels", label, isDark, background, ink)
					}
				}
			}
			click("Camera options")
			verify("Reset Zoom")
			v.Key(0, ui.KeyEscape)
			v.Frame()
			if !v.Focused("Camera options") {
				t.Fatal("Camera menu close lost the opener")
			}
			dark.Set(false)
			v.Frame()
			click("Repository actions")
			click("Open Recent")
			current := d.workspace.Repository.Name
			if n := row(current); !n.Checked || !n.Disabled {
				t.Fatalf("current repository row lost its checked or inactive state: %+v", n)
			}
			verify(current)
			v.Key(0, ui.KeyEscape)
			v.Frame()
			v.Key(0, ui.KeyEscape)
			v.Frame()
			if !v.Focused("Repository actions") {
				t.Fatal("File menu close lost the opener")
			}
		})
	}
}
