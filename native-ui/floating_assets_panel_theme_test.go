package nativeui

import (
	"fmt"
	"image/color"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestFloatingAssetsPinnedPanelFollowsLiveTheme(t *testing.T) {
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			d := &Desktop{}
			d.canvasDrawers.assetsVisible, d.canvasDrawers.assetsPinned = true, true
			dark := ui.NewSignal(false)
			mounts := 0
			v := ui.NewTester(func() {
				c := ui.Current()
				ui.Effect(func() {
					theme := ui.LightTheme()
					if dark.Get() {
						theme = ui.DarkTheme()
					}
					c.SetTheme(theme)
				})
				d.renderFloatingAssets(func() {
					mounts++
					ui.Box().Role(ui.RoleRegion).Label("Assets body").Style(s.Width(s.Fill), s.Grow(1))
				}, ui.LightTheme())
			}, size[0], size[1])
			body, ok := v.AccessByRole(ui.RoleRegion, "Assets body")
			if !ok {
				t.Fatal("missing Assets panel body")
			}
			for _, isDark := range []bool{true, false, true} {
				dark.Set(isDark)
				v.Frame()
				current, ok := v.AccessByRole(ui.RoleRegion, "Assets body")
				if !ok || mounts != 1 || current.Bounds != body.Bounds || !d.canvasDrawers.assetsPinned {
					t.Fatalf("pinned panel remounted, moved or unpinned: mounts=%d bounds=%v pin=%t", mounts, current.Bounds, d.canvasDrawers.assetsPinned)
				}
				wantFill, wantDivider := color.RGBA{255, 255, 255, 255}, color.RGBA{217, 217, 222, 255}
				if isDark {
					wantFill, wantDivider = color.RGBA{24, 24, 27, 255}, color.RGBA{63, 63, 70, 255}
				}
				pixels := v.Image()
				if header, inner, divider := pixels.RGBAAt(150, 70), pixels.RGBAAt(180, int(size[1])-74), pixels.RGBAAt(150, 92); header != wantFill || inner != wantFill || divider != wantDivider {
					t.Fatalf("dark=%t: pinned header %v body %v divider %v; want fill %v divider %v", isDark, header, inner, divider, wantFill, wantDivider)
				}
			}
		})
	}
}
