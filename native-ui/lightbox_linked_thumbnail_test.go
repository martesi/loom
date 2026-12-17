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

func TestLightboxLinkedThumbnailUsesCachedPixels(t *testing.T) {
	testLightboxLinkedPreview(t, false)
}

func TestLightboxSiblingLinkDisplaysOriginalWithoutFileActions(t *testing.T) {
	testLightboxLinkedPreview(t, true)
}

func testLightboxLinkedPreview(t *testing.T, original bool) {
	t.Helper()
	if !cachedPreviewFixtureSupported() {
		t.Skip("disk preview requires Linux or Windows")
	}
	isolateConfigDir(t)
	path := t.TempDir()
	for _, name := range []string{"linked.jpg", "regular.jpg"} {
		bounds := image.Rect(0, 0, 80, 60)
		if name == "linked.jpg" {
			if original {
				bounds = image.Rect(0, 0, 1440, 1440)
			} else {
				// A present original beyond both portable and native JPEG axis limits.
				bounds = image.Rect(0, 0, 8200, 500)
			}
		}
		pixels := image.NewRGBA(bounds)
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
	target := filepath.Join(t.TempDir(), "original-media")
	if err := os.Rename(linked.FilePath, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, linked.FilePath); err != nil {
		t.Skipf("file symlink unavailable: %v", err)
	}

	desktop := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	desktop.openRepository(path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	openFolderPreviewForID(t, desktop, dispatcher, tester, linked.ID)
	s := desktop.lightbox
	awaitRepositoryPhase(t, dispatcher, func() bool { return s.status == "Loading preview…" }, tester.Frame, "linked thumbnail")
	tester.Frame()
	_, thumbnail := tester.AccessByRole(ui.RoleStatus, "Thumbnail only")
	pixel := tester.Image().RGBAAt(600, 400)
	if s.bitmap == nil || thumbnail == original || s.viewOnly != original {
		t.Fatalf("wrong linked image presentation: %q", tester.Texts())
	}
	_, alert := tester.AccessByRole(ui.RoleAlert, lightboxOriginalErrorTitle)
	if alert == original {
		t.Fatalf("wrong linked original failure notice: %q", tester.Texts())
	}
	if original {
		if w, h := s.bitmap.Size(); w != 1440 || h != 1440 || s.camera.zoom != 1 {
			t.Fatalf("sibling original did not open at full resolution and fit: %dx%d, zoom %g", w, h, s.camera.zoom)
		}
		if pixel.R <= 150 || pixel.G >= 50 || pixel.B >= 50 {
			t.Fatalf("sibling link did not display the red original: %v", pixel)
		}
		for _, label := range []string{"Copy file path", "Reveal in File Manager"} {
			if button, ok := tester.AccessNamed(label); !ok || !button.Disabled {
				t.Fatalf("%s permits a file action from a display-only original", label)
			}
		}
	} else if pixel.B <= 150 || pixel.R >= 50 || pixel.G >= 50 {
		t.Fatalf("decoder-ineligible link must show the blue cache, not original pixels: %v", pixel)
	}

	if err := tester.Click("Next image"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	waitLightboxBitmap(t, s, dispatcher, tester)
	tester.Frame()
	if s.position.id != regular.ID || s.viewOnly || tester.HasText("Thumbnail only") || tester.HasText(lightboxOriginalErrorTitle) {
		t.Fatal("the regular JPEG retained the linked thumbnail state")
	}
}
