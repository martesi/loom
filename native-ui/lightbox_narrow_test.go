package nativeui

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

func TestLightboxControlsFitNarrowWindow(t *testing.T) {
	for _, width := range []int{680, 900} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			isolateConfigDir(t)
			path, first, second, _ := seedLightboxFixture(t)
			if _, err := repoapp.New(nil).Open(path); err != nil {
				t.Fatal(err)
			}
			desktop := NewDesktop(nil)
			dispatcher := newQueuedDispatcher()
			desktop.attachDispatcher(dispatcher)
			t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
			tester := ui.NewTester(desktop.View, width, 480)
			if err := tester.Click(filepath.Base(path)); err != nil {
				t.Fatal(err)
			}
			awaitDesktopWorkspace(t, desktop, dispatcher)
			tester.Frame()
			var opened bool
			desktop.runOnUI(func() { opened = desktop.openLightboxOnUI(first.ID) })
			if !opened {
				t.Fatal("first asset did not open in Lightbox")
			}
			tester.Frame()

			buttonBounds := func(label string) ui.Rect {
				t.Helper()
				dialog, found := tester.AccessByRole(ui.RoleDialog, "Image preview")
				if !found {
					t.Fatal("preview dialog is missing")
				}
				button, found := tester.AccessByRole(ui.RoleButton, label)
				if !found {
					t.Fatalf("preview control %q is missing", label)
				}
				b, d := button.Bounds, dialog.Bounds
				if b.W <= 0 || b.H <= 0 || b.X < d.X || b.Y < d.Y || b.X+b.W > d.X+d.W || b.Y+b.H > d.Y+d.H {
					t.Fatalf("preview control %q is clipped: control=%+v dialog=%+v", label, b, d)
				}
				return b
			}
			click := func(label string) {
				t.Helper()
				b := buttonBounds(label)
				tester.ClickAt(b.X+b.W/2, b.Y+b.H/2)
				tester.Frame()
			}
			for _, label := range []string{
				"Close preview", "Previous image", "Next image", "Zoom out image", "Zoom in image",
				"Image info", "Preview back", "Preview forward", "Save original", "Copy preview",
			} {
				buttonBounds(label)
			}

			s := desktop.lightbox
			click("Next image")
			if s.position.id != second.ID {
				t.Fatal("Next did not open the second image")
			}
			click("Previous image")
			if s.position.id != first.ID {
				t.Fatal("Previous did not return to the first image")
			}
			if cachedPreviewFixtureSupported() {
				waitLightboxBitmap(t, s, dispatcher, tester)
				click("Zoom in image")
				if s.camera.zoom <= 1 {
					t.Fatal("Zoom in did not change the image scale")
				}
				click("Zoom out image")
				if s.camera.zoom != 1 {
					t.Fatal("Zoom out did not restore fit")
				}
				click("Zoom in image")
				click("Next image")
				if s.position.id != second.ID || s.camera.zoom != 1 {
					t.Fatal("Next did not advance and reset zoom from a zoomed image")
				}
			}
			click("Image info")
			if _, found := tester.AccessByRole(ui.RoleRegion, "Image information"); !found {
				t.Fatal("Image Info did not open its panel")
			}
			click("Close preview")
			if desktop.lightbox != nil {
				t.Fatal("Close did not dismiss the preview")
			}
		})
	}
}
