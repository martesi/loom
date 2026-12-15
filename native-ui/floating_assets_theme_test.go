package nativeui

import (
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestFloatingAssetsTriggerFollowsLiveTheme(t *testing.T) {
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			dark, open := ui.NewSignal(false), ui.NewSignal(false)
			d := &Desktop{}
			v := ui.NewTester(func() {
				c := ui.Current()
				ui.Effect(func() {
					theme := ui.LightTheme()
					if dark.Get() {
						theme = ui.DarkTheme()
					}
					c.SetTheme(theme)
				})
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return canvasShellBackground(c.Theme()) })).Children(func() {
					d.renderFloatingTrigger(open.Get)
				})
			}, size[0], size[1])
			trigger, ok := v.AccessByRole(ui.RoleToggleButton, "Assets")
			if !ok {
				t.Fatal("missing Assets trigger")
			}
			original := d.canvasDrawers.floating.trigger
			for _, checked := range []bool{false, true} {
				open.Set(checked)
				for _, isDark := range []bool{true, false, true, false} {
					dark.Set(isDark)
					v.Frame()
					current, ok := v.AccessByRole(ui.RoleToggleButton, "Assets")
					if !ok || d.canvasDrawers.floating.trigger != original || current.Bounds != trigger.Bounds || current.Checked != checked {
						t.Fatalf("Assets trigger was replaced, moved or unchecked: %+v", current)
					}
					r := current.Bounds
					p := v.Image().RGBAAt(int(r.X+r.W-10), int(r.Y+r.H/2))
					if isDark && max(p.R, p.G, p.B) > 80 ||
						!isDark && min(p.R, p.G, p.B) < 200 ||
						checked && int(p.B)-int(p.R) < 8 {
						t.Fatalf("Assets dark=%t checked=%t painted %v", isDark, checked, p)
					}
				}
			}
		})
	}
}
