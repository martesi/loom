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
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestLightboxLinkedThumbnailUsesCachedPixels(t *testing.T) {
	testLightboxLinkedPreview(t, image.Pt(7000, 4000), false)
}

func TestLightboxSiblingLinkDisplaysOriginalAndCopiesResolvedPath(t *testing.T) {
	testLightboxLinkedPreview(t, image.Pt(1440, 1440), true)
}

func TestLightboxSiblingLinkUsesTilesForWideOriginal(t *testing.T) {
	testLightboxLinkedPreview(t, image.Pt(8200, 500), true)
}

func testLightboxLinkedPreview(t *testing.T, want image.Point, original bool) {
	t.Helper()
	if !cachedPreviewFixtureSupported() {
		t.Skip("disk preview requires Linux or Windows")
	}
	isolateConfigDir(t)
	path := t.TempDir()
	for _, name := range []string{"linked.jpg", "regular.jpg"} {
		bounds := image.Rect(0, 0, 80, 60)
		if name == "linked.jpg" {
			bounds = image.Rectangle{Max: want}
		}
		var pixels draw.Image
		if name == "linked.jpg" && !original {
			// A valid still whose decoded planes exceed the working budget.
			pixels = image.NewGray(bounds)
		} else {
			pixels = image.NewRGBA(bounds)
		}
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
	if !s.hasImage() || thumbnail == original {
		t.Fatalf("wrong linked image presentation: %q", tester.Texts())
	}
	_, alert := tester.AccessByRole(ui.RoleAlert, lightboxOriginalErrorTitle)
	if alert == original {
		t.Fatalf("wrong linked original failure notice: %q", tester.Texts())
	}
	if original {
		var size image.Point
		if s.tiles != nil {
			size = s.tiles.size
		} else {
			size.X, size.Y = s.bitmap.Size()
		}
		if size != want || s.camera.zoom != 1 || (s.tiles != nil) != (want.X > 4096) {
			t.Fatalf("sibling original did not open at full resolution and fit: %v, zoom %g, tiled %t", size, s.camera.zoom, s.tiles != nil)
		}
		if pixel.R <= 150 || pixel.G >= 50 || pixel.B >= 50 {
			t.Fatalf("sibling link did not display the red original: %v", pixel)
		}
		for _, label := range []string{"Copy file path", "Reveal in File Manager"} {
			if button, ok := tester.AccessNamed(label); !ok || button.Disabled {
				t.Fatalf("%s is unavailable for a linked original", label)
			}
		}
		if err := tester.Click("Copy file path"); err != nil {
			t.Fatal(err)
		}
		awaitRepositoryPhase(t, dispatcher, func() bool { return tester.Clipboard() == "" }, tester.Frame, "linked original clipboard")
		wantPath, err := filepath.EvalSymlinks(target)
		if err != nil || tester.Clipboard() != wantPath {
			t.Fatalf("copied %q, want original %q (%v)", tester.Clipboard(), wantPath, err)
		}
		if err := os.Rename(target, target+".moved"); err != nil {
			t.Fatal(err)
		}
		if err := tester.Click("Copy file path"); err != nil {
			t.Fatal(err)
		}
		awaitRepositoryPhase(t, dispatcher, func() bool { return s.fileCheck != nil }, tester.Frame, "missing linked original")
		if !s.revealNotice.visible() || s.revealNotice.title != copyPathErrorTitle || tester.Clipboard() != wantPath {
			t.Fatal("a missing external target did not report failure and preserve the clipboard")
		}
	} else {
		if pixel.B <= 150 || pixel.R >= 50 || pixel.G >= 50 {
			t.Fatalf("decoder-ineligible link must show the blue cache, not original pixels: %v", pixel)
		}
		if alert, _ := tester.AccessByRole(ui.RoleAlert, lightboxOriginalErrorTitle); !strings.Contains(alert.Description, "memory budget") {
			t.Fatalf("actual budget refusal did not identify the reason: %+v", alert)
		}
	}

	if err := tester.Click("Next image"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	waitLightboxBitmap(t, s, dispatcher, tester)
	tester.Frame()
	if s.position.id != regular.ID || tester.HasText("Thumbnail only") || tester.HasText(lightboxOriginalErrorTitle) {
		t.Fatal("the regular JPEG retained the linked thumbnail state")
	}
}
