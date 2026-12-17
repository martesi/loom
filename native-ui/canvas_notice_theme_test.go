package nativeui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasEmptyAndNoticesFollowLiveTheme(t *testing.T) {
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	for _, size := range [][2]int{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			isolateConfigDir(t)
			target := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Existing window"))
			empty := bootstrapCameraTestRepo(t, filepath.Join(t.TempDir(), "Empty Canvas"))
			path := empty.Path
			if err := empty.Close(); err != nil {
				t.Fatal(err)
			}
			d, q, v := openNativeArrangeJourney(t, path, size[0], size[1])
			d.repoWindowIsOpen = func(path string) bool { return path == target.Path }
			var confirm func()
			d.openRepositoryWindow = func(path string, callback func()) error {
				if path != target.Path {
					t.Fatalf("picked incorrect repository %s", path)
				}
				confirm = callback
				return nil
			}
			if err := openRecentMenu(v); err != nil {
				t.Fatal(err)
			}
			if err := v.Click(target.Name); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if confirm == nil || v.HasText(repositoryFocusNoticeTitle) {
				t.Fatal("focus flag missing or confirmed too soon")
			}
			confirm()
			v.Frame()
			notice := d.windowFocusNotice
			const failText = "controlled camera save failure"
			realExecute := d.executeRepositoryCommand
			d.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
				if command.kind == setCameraCommand {
					return commandFailed, errors.New(failText)
				}
				return realExecute(command)
			})
			d.changeCamera(service.Viewport{X: 14, Y: 6, Zoom: 1})
			awaitCameraStatus(t, d, q, v, "Camera not saved: "+failText)
			host, viewport := d.canvasHost, d.workspace.Viewport
			initialBounds := map[ui.AccessRole]ui.Rect{}
			for _, theme := range []string{"light", "dark", "light-again"} {
				reads := len(v.Untracked())
				if theme != "light" {
					v.Key(ui.Cmd, ui.KeyComma)
					awaitSettingsLoad(t, d, v, q)
					if err := v.Click("Appearance"); err != nil {
						t.Fatal(err)
					}
					v.Frame()
					clickSettingsSelector(t, v, "Theme")
					value := "Dark"
					if theme == "light-again" {
						value = "Light"
					}
					if err := v.Click(value); err != nil {
						t.Fatal(err)
					}
					v.Frame()
					awaitSettingsSave(t, d, v, q, SettingTheme)
					v.Key(0, ui.KeyEscape)
					v.Frame()
				}
				if d.canvasHost != host || d.workspace.Viewport != viewport || d.windowFocusNotice != notice ||
					!v.HasText(cameraFailureTitle) || v.HasText(repositoryFocusNoticeTitle) {
					t.Fatal("theme changed Canvas, camera, or visible notices")
				}
				palette := ui.LightTheme()
				if theme == "dark" {
					palette = ui.DarkTheme()
				}
				if newly := v.Untracked()[reads:]; len(newly) != 0 {
					t.Errorf("untracked reads while changing notice colors: %v", newly)
				}
				v.Advance(250 * time.Millisecond)
				img := v.Image()
				rgba := func(c s.Color) color.RGBA { return color.RGBA{c.R, c.G, c.B, c.A} }
				noticeFill, noticeInk, noticeBorder := color.RGBA{255, 255, 255, 255}, color.RGBA{15, 23, 42, 255}, color.RGBA{226, 232, 240, 255}
				if theme == "dark" {
					noticeFill, noticeInk, noticeBorder = color.RGBA{28, 28, 30, 255}, color.RGBA{244, 244, 245, 255}, color.RGBA{39, 39, 42, 255}
				}
				for _, part := range []struct {
					role              ui.AccessRole
					label             string
					fill, ink, border color.RGBA
				}{
					{ui.RoleHeading, "Start with an asset", rgba(palette.Surface), rgba(palette.Text), color.RGBA{}},
					{ui.RoleGroup, "Action failure", noticeFill, noticeInk, noticeBorder},
				} {
					row, ok := v.AccessByRole(part.role, part.label)
					if !ok {
						t.Fatalf("missing role %v label %q: %v", part.role, part.label, v.Texts())
					}
					b := row.Bounds
					if theme == "light" {
						initialBounds[part.role] = b
					} else if b != initialBounds[part.role] {
						t.Errorf("theme moved role %v: %v -> %v", part.role, initialBounds[part.role], b)
					}
					x, y := int(b.X+b.W-8), int(b.Y+b.H/2)
					if part.role == ui.RoleGroup {
						x, y = int(b.X+12), int(b.Y+6)
					}
					if fill := img.RGBAAt(x, y); fill != part.fill {
						t.Errorf("%s %v fill=%v, want %v", theme, part.role, fill, part.fill)
					}
					rect := image.Rect(int(b.X)+3, int(b.Y)+3, int(b.X+b.W)-3, int(b.Y+b.H)-3)
					ink := 0
					for y := rect.Min.Y; y < rect.Max.Y; y++ {
						for x := rect.Min.X; x < rect.Max.X; x++ {
							if img.RGBAAt(x, y) == part.ink {
								ink++
							}
						}
					}
					if ink < 10 {
						t.Errorf("%s %v: only %d ink pixels in %v", theme, part.role, ink, part.ink)
					}
					if part.border.A != 0 && img.RGBAAt(int(b.X+b.W/2), int(b.Y)) != part.border {
						t.Errorf("%s camera notice border did not use current danger ink", theme)
					}
				}
			}
			if err := v.Click("Dismiss notification"); err != nil {
				t.Fatal(err)
			}
			v.Advance(250 * time.Millisecond)
			if v.HasText(cameraFailureTitle) || !v.HasText(repositoryFocusNoticeTitle) {
				t.Fatal("Dismiss did not hide only the camera failure and reveal the focus confirmation")
			}
		})
	}
}
