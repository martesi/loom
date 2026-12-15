package nativeui

import (
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestLightboxLinkedThumbnailIsViewOnly(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("disk preview requires Linux or Windows")
	}
	isolateConfigDir(t)
	path := t.TempDir()
	for _, name := range []string{"linked.jpg", "regular.jpg"} {
		pixels := image.NewRGBA(image.Rect(0, 0, 80, 60))
		draw.Draw(pixels, pixels.Bounds(), image.NewUniform(color.RGBA{R: 220, A: 255}), image.Point{}, draw.Src)
		file, err := os.Create(filepath.Join(path, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(jpeg.Encode(file, pixels, nil), file.Close()); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	path = repo.Path
	defer repo.Close()
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 2 {
		t.Fatalf("JPEG fixture registration: %d / %v", len(rows), err)
	}
	linked, regular := rows[0], rows[1]
	if filepath.Base(linked.FilePath) != "linked.jpg" {
		linked, regular = regular, linked
	}
	// Distinct cached pixels make it apparent if the original is used instead.
	const blue = "UklGRhwAAABXRUJQVlA4TA8AAAAvH8AFAAcQUeT+ByKi/wEA"
	poster, err := base64.StdEncoding.DecodeString(blue)
	if err != nil {
		t.Fatal(err)
	}
	seedPreviewCacheBytes(t, path, linked, canvasPosterTier, poster)
	outside := filepath.Join(t.TempDir(), "external.jpg")
	if err := os.Rename(linked.FilePath, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, linked.FilePath); err != nil {
		t.Skipf("file symlink unavailable: %v", err)
	}

	desktop := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	var copies, downloads int
	desktop.lightboxClipboard.writePNG = func([]byte) error { copies++; return nil }
	desktop.lightboxSavePicker = func(string) (string, error) { downloads++; return "", nil }
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	desktop.openRepository(path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	openFolderPreviewForID(t, desktop, dispatcher, tester, linked.ID)
	s := desktop.lightbox
	awaitRepositoryPhase(t, dispatcher, func() bool { return s.status == "Loading preview…" }, tester.Frame, "linked thumbnail")
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleStatus, "Thumbnail only"); !ok || s.bitmap == nil {
		t.Fatalf("linked thumbnail or label absent: %q", tester.Texts())
	}
	if !tester.HasText("This linked original is outside approved preview access.") || s.originalReasonRequest == 0 {
		t.Fatalf("linked fallback lacks a safe selected-original reason: %q", tester.Texts())
	}
	if err := tester.Click("Zoom in"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("Thumbnail only") || !tester.HasText("This linked original is outside approved preview access.") {
		t.Fatal("zoom discarded the reason")
	}
	if pixel := tester.Image().RGBAAt(600, 400); pixel.B <= 150 || pixel.R >= 50 || pixel.G >= 50 {
		t.Fatalf("preview must show the actual blue cache, not original pixels: %v", pixel)
	}
	desktop.runOnUI(func() { desktop.copyLightboxPreviewOnUI(s); desktop.saveLightboxOriginalOnUI(s) })
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Frame()
	if copies != 0 || downloads != 0 || s.copySource != nil {
		t.Fatalf("thumbnail widened Copy or Download: %d, %d", copies, downloads)
	}

	if err := tester.Click("Next image"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	waitLightboxBitmap(t, s, dispatcher, tester)
	tester.Frame()
	if s.position.id != regular.ID || tester.HasText("Thumbnail only") || s.originalReason != "" {
		t.Fatal("the regular JPEG retained the linked thumbnail state")
	}
	desktop.runOnUI(func() { desktop.copyLightboxPreviewOnUI(s); desktop.saveLightboxOriginalOnUI(s) })
	tester.Frame()
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.lightboxClipboard.pending || desktop.lightboxSavePending }, tester.Frame, "regular JPEG controls")
	if copies != 1 || downloads != 1 {
		t.Fatalf("regular JPEG controls did not reach their handlers: %d, %d", copies, downloads)
	}
}
