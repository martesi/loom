package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasChromeFollowsLiveTheme(t *testing.T) {
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	isolateConfigDir(t)
	fixture := seedNativeModeFixture(t, "Chrome Theme")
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
	}, 1200, 800)
	v.Frame()
	click := func(name string) {
		t.Helper()
		if err := v.Click(name); err != nil {
			t.Fatal(err)
		}
		v.Frame()
	}
	target := func(name string) ui.AccessInfo {
		t.Helper()
		n, ok := v.AccessNamed(name)
		if !ok {
			t.Fatalf("missing %q: %v", name, v.Texts())
		}
		return n
	}
	host := d.canvasHost
	for i, stage := range []struct {
		w, h float32
		mode string
	}{
		{1200, 800, "View"}, {680, 480, "View"}, {680, 480, "Edit"}, {1200, 800, "Edit"},
	} {
		t.Logf("chrome stage %d: %s %v×%v", i, stage.mode, stage.w, stage.h)
		if !target(stage.mode).Checked {
			click(stage.mode)
			finishNativeCanvasMode(t, d, queue, v, d.modeCommandID)
			if !target(stage.mode).Checked {
				t.Fatal("mode change did not finish")
			}
			host = d.canvasHost
		}
		viewport := d.workspace.Viewport
		v.Resize(stage.w, stage.h)
		v.Frame()
		initialTop, initialDock := target("Canvas workspace controls"), target("Canvas Actions")
		inactive := "Edit"
		if stage.mode == "Edit" {
			inactive = "View"
		}
		initialInactive := target(inactive)
		focus := "Camera options"
		if i%2 == 0 {
			focus = "Repository actions"
		}
		click(focus)
		panel := "Camera actions"
		if focus == "Repository actions" {
			panel = "Settings…"
		}
		menu := target(panel)
		cardName := canvasAssetLabel(fixture.ids["a.png"], "a.png")
		card := target(cardName)
		for _, isDark := range []bool{true, false, true} {
			dark.Set(isDark)
			v.Frame()
			top, dock := target("Canvas workspace controls"), target("Canvas Actions")
			mode := target(inactive)
			popup := target(panel)
			currentCard := target(cardName)
			if currentCard.Bounds != card.Bounds || currentCard.Checked != card.Checked {
				t.Fatalf("theme moved or changed Canvas card %q: %+v -> %+v", cardName, card, currentCard)
			}
			if initialTop.Bounds != top.Bounds || initialDock.Bounds != dock.Bounds || initialInactive.Bounds != mode.Bounds || popup.Bounds != menu.Bounds || popup.Focused != menu.Focused || d.canvasHost != host || d.workspace.Viewport != viewport || !target(stage.mode).Checked {
				t.Fatalf("theme moved controls, camera, menu focus or mode: top=%+v dock=%+v mode=%+v popup=%+v", top.Bounds, dock.Bounds, mode, popup)
			}
			img := v.Image()
			for _, probe := range []struct {
				name string
				x, y float32
			}{
				{"top pill", top.Bounds.X + 5, top.Bounds.Y + top.Bounds.H/2},
				{"mode surface", mode.Bounds.X + 9, mode.Bounds.Y + 3},
				{"camera group", dock.Bounds.X + 16, dock.Bounds.Y + 10},
			} {
				c := img.RGBAAt(int(probe.x), int(probe.y))
				if isDark && max(c.R, c.G, c.B) >= 85 || !isDark && min(c.R, c.G, c.B) <= 190 {
					t.Errorf("%s %s %dx%d dark=%t: surface %v", probe.name, stage.mode, int(stage.w), int(stage.h), isDark, c)
				}
			}
			b := mode.Bounds
			bg := img.RGBAAt(int(b.X+9), int(b.Y+3))
			ink := 0
			for x := int(b.X + 9); x < int(b.X+b.W-9); x++ {
				for y := int(b.Y + 7); y < int(b.Y+b.H-7); y++ {
					c := img.RGBAAt(x, y)
					delta := int(c.G) - int(bg.G)
					if isDark && delta >= 75 || !isDark && delta <= -75 {
						ink++
					}
				}
			}
			if ink < 10 {
				t.Errorf("%s on %v×%v dark=%t: %d mode label pixels", inactive, stage.w, stage.h, isDark, ink)
			}
		}
		v.Key(0, ui.KeyEscape)
		v.Frame()
		if !v.Focused(focus) {
			t.Fatalf("%s close did not restore focus", panel)
		}
		if d.canvasHost != host || d.workspace.Viewport != viewport {
			t.Fatal("menu/theme changed Canvas host or viewport")
		}
	}
}
