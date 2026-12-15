package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestFloatingAssetsPeekContextMenu(t *testing.T) {
	isolateConfigDir(t)
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	for _, s := range [][2]float32{{680, 480}, {1200, 800}} {
		for _, mode := range []string{"peek", "latched", "pinned"} {
			t.Run(fmt.Sprintf("%.0f-%s", s[0], mode), func(t *testing.T) {
				f := seedArchivedAssetsFixture(t, "Atlas")
				d, _, v := openPreviewWindowMedia(t, f.path)
				v.Resize(s[0], s[1])
				v.Frame()
				v.MoveTo(ui.Point{X: 45, Y: 28})
				v.Frame()
				if mode != "peek" {
					v.ClickAt(ui.Point{X: 45, Y: 28})
					v.Frame()
				}
				if mode == "pinned" {
					if err := v.Click("Pin Assets drawer"); err != nil {
						t.Fatal(err)
					}
					v.Frame()
				}
				lab := assetListItemLabel(f.images["active-plain.png"].ID, "active-plain.png")
				a, ok := v.AccessNamed(lab)
				if !ok {
					t.Fatalf("row absent: %v", v.Texts())
				}
				p := ui.Point{X: a.Bounds.X + a.Bounds.W - 9, Y: a.Bounds.Y + a.Bounds.H/2}
				v.MoveTo(p)
				v.Frame()
				v.Advance(240 * time.Millisecond)
				v.Frame()
				if !d.canvasDrawers.assetsVisible {
					t.Fatal("crossing from trigger into Assets dismissed the panel")
				}
				v.PressButton(p, 1, 1)
				v.ReleaseButton(p, 1)
				v.Frame()
				item, ok := v.AccessByRole(ui.RoleMenuItem, "Preview")
				if !ok {
					t.Fatalf("context menu absent: %v", v.Texts())
				}
				q := ui.Point{X: item.Bounds.X + item.Bounds.W - 12, Y: item.Bounds.Y + item.Bounds.H/2}
				if q.X <= 280 {
					t.Fatalf("menu does not cross panel: row=%v menu=%v", a.Bounds, item.Bounds)
				}
				v.MoveTo(q)
				v.Frame()
				v.Advance(240 * time.Millisecond)
				v.Frame()
				if !d.canvasDrawers.assetsVisible {
					t.Fatal("hover leave closed Assets with its context menu active")
				}
				if _, ok := v.AccessByRole(ui.RoleMenuItem, "Preview"); !ok {
					t.Fatal("entered menu but lost it")
				}
				v.Key(0, ui.KeyEscape)
				v.Frame()
				if _, ok := v.AccessByRole(ui.RoleMenuItem, "Preview"); ok || !v.Focused(lab) || !d.canvasDrawers.assetsVisible {
					t.Fatalf("Escape focus/visibility failed: focus=%v visible=%v", v.Focused(lab), d.canvasDrawers.assetsVisible)
				}
				v.MoveTo(ui.Point{X: s[0] - 30, Y: 80})
				v.Frame()
				v.Advance(240 * time.Millisecond)
				v.Frame()
				if d.canvasDrawers.assetsVisible != (mode != "peek") {
					t.Fatalf("mode %s wrong visibility after leaving", mode)
				}
			})
		}
	}
}
