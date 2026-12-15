package nativeui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasCardAndMarqueeFollowLiveTheme(t *testing.T) {
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	for _, size := range [][2]int{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			fixture, viewport := seedCanvasEdgeSelectionFixture(t)
			alpha := image.NewNRGBA(image.Rect(0, 0, 32, 24))
			draw.Draw(alpha, image.Rect(0, 0, 16, 24), image.NewUniform(color.NRGBA{R: 26, G: 204, B: 50, A: 255}), image.Point{}, draw.Src)
			f, err := os.Create(filepath.Join(fixture.path, "a.png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, alpha); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(fixture.path, "b.png")); err != nil {
				t.Fatal(err)
			}
			d, q, v := openNativeArrangeJourney(t, fixture.path, size[0], size[1])
			awaitCanvasPosters(t, d, q, v, 1, 1)
			a := canvasPointerCard(t, v, fixture, "a.png", false)
			b := canvasPointerCard(t, v, fixture, "b.png", false)
			missing, _ := v.AccessByRole(ui.RoleButton, canvasAssetLabel(fixture.ids["b.png"], "b.png"))
			if missing.Description != "File not found on disk" || !v.HasText("!") {
				t.Fatalf("missing source card unavailable: %+v", missing)
			}
			owner := d.canvasHost
			key := canvasPosterKey{id: fixture.ids["a.png"]}
			poster := d.canvasPosterBitmaps[key]
			var sourceInk color.RGBA
			for _, theme := range []string{"light", "dark"} {
				reads := len(v.Untracked())
				if theme == "dark" {
					v.Key(ui.Cmd, ui.KeyComma)
					awaitSettingsLoad(t, d, v, q)
					if err := v.Click("Appearance"); err != nil {
						t.Fatal(err)
					}
					v.Frame()
					clickSettingsSelector(t, v, "Theme")
					if err := v.Click("Dark"); err != nil {
						t.Fatal(err)
					}
					v.Frame()
					awaitSettingsSave(t, d, v, q, SettingTheme)
					v.Key(0, ui.KeyEscape)
					v.Frame()
				}
				if poster == nil || d.canvasPosterBitmaps[key] != poster || d.canvasHost != owner || d.workspace.Viewport != viewport || canvasPointerCard(t, v, fixture, "a.png", false) != a || canvasPointerCard(t, v, fixture, "b.png", false) != b {
					t.Fatal("appearance changed Canvas host, camera, or card bounds")
				}
				img := v.Image()
				plate := img.RGBAAt(int(a.X+a.W*.75), int(a.Y+a.H/2))
				border := img.RGBAAt(int(a.X), int(a.Y+a.H/2))
				opaque := img.RGBAAt(int(a.X+a.W*.25), int(a.Y+a.H/2))
				reds := map[color.RGBA]int{}
				for x := int(b.X); x < int(b.X+b.W); x++ {
					for y := int(b.Y); y < int(b.Y+b.H); y++ {
						c := img.RGBAAt(x, y)
						if c.R > 170 && c.G < 90 && c.B < 90 {
							reds[c]++
						}
					}
				}
				if theme == "light" {
					sourceInk = opaque
				}
				palette := ui.LightTheme()
				never := ui.DarkTheme().Danger
				if theme == "dark" {
					palette, never = ui.DarkTheme(), ui.LightTheme().Danger
				}
				rgba := func(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }
				if plate != rgba(palette.Surface.R, palette.Surface.G, palette.Surface.B) ||
					border != rgba(palette.Border.R, palette.Border.G, palette.Border.B) ||
					opaque != sourceInk || opaque.G < 180 || opaque.R > 55 || opaque.B > 80 ||
					reds[rgba(palette.Danger.R, palette.Danger.G, palette.Danger.B)] < 10 ||
					reds[rgba(never.R, never.G, never.B)] != 0 {
					t.Errorf("%s card chrome: plate=%v border=%v media=%v; current/stale ink %d/%d px",
						theme, plate, border, opaque, reds[rgba(palette.Danger.R, palette.Danger.G, palette.Danger.B)],
						reds[rgba(never.R, never.G, never.B)])
				}
				start := ui.Point{X: a.X - 16, Y: a.Y + a.H/2}
				end := ui.Point{X: a.X + a.W/2, Y: a.Y + a.H + 24}
				v.Press(start, 0)
				v.MoveTo(end)
				v.Frame()
				if !d.canvasPointer.marqueeStarted() || canvasPointerCard(t, v, fixture, "a.png", true) != a || d.selectedID != 0 {
					t.Fatal("no real marquee preview action")
				}
				img = v.Image()
				sweep := img.RGBAAt(int(start.X), int(start.Y+22))
				if sweep != rgba(palette.Accent.R, palette.Accent.G, palette.Accent.B) || len(v.Untracked()[reads:]) != 0 {
					t.Errorf("%s marquee ink=%v; new reads=%v", theme, sweep, v.Untracked()[reads:])
				}
				v.Release(end)
				v.Frame()
				if canvasPointerCard(t, v, fixture, "a.png", true) != a || d.canvasHost != owner || d.workspace.Viewport != viewport {
					t.Fatal("marquee release changed card/host/camera")
				}
				v.ClickAt(ui.Point{X: 24, Y: float32(size[1] - 52)})
				v.Frame()
				canvasPointerCard(t, v, fixture, "a.png", false)
			}
		})
	}
}
