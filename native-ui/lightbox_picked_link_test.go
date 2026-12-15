//go:build linux || windows

package nativeui

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativePickedLinkShowsOriginalWithoutExportingIt(t *testing.T) {
	isolateConfigDir(t)
	sandbox := t.TempDir()
	outside := filepath.Join(sandbox, "rulings.png")
	data := image.NewGray(image.Rect(0, 0, 1600, 960))
	draw.Draw(data, data.Bounds(), image.NewUniform(color.Gray{Y: 224}), image.Point{}, draw.Src)
	for x := 0; x < 1600; x += 6 {
		draw.Draw(data, image.Rect(x, 0, x+1, 960), image.NewUniform(color.Gray{Y: 20}), image.Point{}, draw.Src)
	}
	file, err := os.Create(outside)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, data), file.Close()); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(filepath.Join(sandbox, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if err := (&service.SettingsService{}).Set(repo.Path, "import_mode", "link"); err != nil {
		t.Fatal(err)
	}
	ids, err := service.ImportPickedMedia(repo.Path, []string{outside})
	if err != nil || len(ids) != 1 {
		t.Fatalf("native picker Link: %v / %v", ids, err)
	}

	desktop := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	var copies, downloads int
	desktop.lightboxClipboard.writePNG = func([]byte) error { copies++; return nil }
	desktop.lightboxSavePicker = func(string) (string, error) { downloads++; return "", nil }
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	desktop.openRepository(repo.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	openFolderPreviewForID(t, desktop, dispatcher, tester, ids[0])
	s := desktop.lightbox
	waitLightboxBitmap(t, s, dispatcher, tester)
	if w, h := s.bitmap.Size(); w != 1600 || h != 960 || !s.viewOnly || s.thumbnailOnly || s.originalReason != "" {
		t.Fatalf("selected approved Link: %dx%d viewOnly=%t badge=%t reason=%q", w, h, s.viewOnly, s.thumbnailOnly, s.originalReason)
	}
	for i := 0; i < 2; i++ {
		if err := tester.Click("Zoom in"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	frame := tester.Image()
	var transitions int
	for x := 480; x < 720; x++ {
		if frame.RGBAAt(x, 400).R > 150 && frame.RGBAAt(x+1, 400).R < 75 {
			transitions++
		}
	}
	if transitions < 15 {
		t.Fatalf("zoom lost linked original detail: %d high contrast transitions", transitions)
	}
	for _, label := range []string{"Copy file path", "Reveal in File Manager"} {
		node, ok := tester.AccessByRole(ui.RoleButton, label)
		if !ok || !node.Disabled {
			t.Fatalf("%s became available for restricted original", label)
		}
	}
	desktop.runOnUI(func() { desktop.copyLightboxPreviewOnUI(s); desktop.saveLightboxOriginalOnUI(s) })
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Frame()
	if copies != 0 || downloads != 0 || s.copySource != nil {
		t.Fatal("preview expanded linked-original export")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.lightbox != nil {
		t.Fatal("Escape did not dismiss linked original")
	}
}
