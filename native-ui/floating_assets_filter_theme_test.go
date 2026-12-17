package nativeui

import (
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestFloatingAssetsFilterChipsFollowLiveTheme(t *testing.T) {
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			dark := ui.NewSignal(false)
			d := &Desktop{}
			called := 0
			v := ui.NewTester(func() {
				c := ui.Current()
				ui.Effect(func() {
					theme := ui.LightTheme()
					if dark.Get() {
						theme = ui.DarkTheme()
					}
					c.SetTheme(theme)
				})
				ui.Column().Style(s.Width(264), s.Background(func() s.Color { return c.Theme().Background })).Children(func() {
					d.renderFilterChips(workspaceActions{
						AssetStatus: assetStatusActive,
						SetAssetStatus: func(status assetStatusMode) {
							if status == assetStatusArchived {
								called++
							}
						},
					}, nil, ui.NewSignal(0))
				})
			}, size[0], size[1])
			chip := func(label string) ui.AccessInfo {
				t.Helper()
				el, ok := v.AccessByRole(ui.RoleToggleButton, label)
				if !ok {
					t.Fatalf("missing %s", label)
				}
				return el
			}
			start := chip("Archived")
			if err := v.Focus("Archived"); err != nil {
				t.Fatal(err)
			}
			for _, isDark := range []bool{true, false, true} {
				dark.Set(isDark)
				v.Frame()
				inactive, active := chip("Archived"), chip("Active")
				if inactive.Checked || !active.Checked || inactive.Bounds != start.Bounds || !v.Focused("Archived") {
					t.Fatalf("theme change moved or changed chip/focus: %+v", inactive)
				}
				pixels := v.Image()
				i, a := inactive.Bounds, active.Bounds
				iFill := pixels.RGBAAt(int(i.X+7), int(i.Y+i.H-5))
				aFill := pixels.RGBAAt(int(a.X+7), int(a.Y+a.H-5))
				if isDark && (max(iFill.R, iFill.G, iFill.B) > 85 || max(aFill.R, aFill.G, aFill.B) > 100) ||
					!isDark && (min(iFill.R, iFill.G, iFill.B) < 210 || min(aFill.R, aFill.G, aFill.B) < 210) {
					t.Fatalf("dark=%t inactive fill=%v active fill=%v", isDark, iFill, aFill)
				}
			}
			v.Key(0, ui.KeyEnter)
			v.Frame()
			if called != 1 {
				t.Fatalf("focused Archived chip activated %d times, want one", called)
			}
		})
	}
}
