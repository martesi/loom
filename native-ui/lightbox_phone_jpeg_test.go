package nativeui

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestLightboxPhoneJPEGKeepsOrientedZoomAndClipboard(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("disk preview requires Linux or Windows")
	}
	red := color.RGBA{230, 24, 24, 255}
	green := color.RGBA{24, 230, 24, 255}
	blue := color.RGBA{24, 24, 230, 255}
	yellow := color.RGBA{230, 230, 24, 255}
	const width, height = 4032, 3024
	photo := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(photo, photo.Bounds(), image.NewUniform(color.Gray{Y: 224}), image.Point{}, draw.Src)
	for x := 0; x < width; x += 6 {
		draw.Draw(photo, image.Rect(x, 0, x+1, height), image.NewUniform(color.Gray{Y: 20}), image.Point{}, draw.Src)
	}
	markers := [4]color.RGBA{red, green, blue, yellow}
	for i, c := range markers {
		x, y := (i%2)*(width-400), (i/2)*(height-400)
		draw.Draw(photo, image.Rect(x, y, x+400, y+400), image.NewUniform(c), image.Point{}, draw.Src)
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, photo, &jpeg.Options{Quality: 93}); err != nil {
		t.Fatal(err)
	}
	original := encoded.Bytes()
	for _, tc := range []struct {
		name    string
		data    []byte
		bounds  image.Rectangle
		mask    [4]color.RGBA
		rotated bool
	}{
		{"plain", original, image.Rect(0, 0, width, height), markers, false},
		{"rotated", phoneFixtureRotate(original), image.Rect(0, 0, height, width), [4]color.RGBA{blue, red, yellow, green}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateConfigDir(t)
			dir := t.TempDir()
			const filename = "phone.jpg"
			if err := os.WriteFile(filepath.Join(dir, filename), tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			repo, err := store.Bootstrap(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { repo.Close() })
			if _, err = repo.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			rows, err := repo.ListImages()
			if err != nil || len(rows) != 1 {
				t.Fatalf("phone source not registered: %v / %v", rows, err)
			}
			desktop := NewDesktop(nil)
			dispatcher := attachPaletteTestDispatcher(t, desktop)
			tester := ui.NewTester(desktop.View, float32(1200), float32(800))
			var clipboard []byte
			desktop.lightboxClipboard.writePNG = func(bytesPNG []byte) error { clipboard = bytes.Clone(bytesPNG); return nil }
			desktop.openRepository(repo.Path)
			awaitDesktopLoad(t, desktop, dispatcher)
			tester.Frame()
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			openFolderPreviewForID(t, desktop, dispatcher, tester, rows[0].ID)
			s := desktop.lightbox
			if s == nil {
				t.Fatal("folder row did not open the Lightbox")
			}
			waitLightboxBitmap(t, s, dispatcher, tester)
			tester.Frame()
			if w, h := s.bitmap.Size(); w != tc.bounds.Dx() || h != tc.bounds.Dy() {
				t.Fatalf("viewer bitmap = %dx%d, want %v", w, h, tc.bounds)
			}
			for i := 0; i < 5 && s.camera.zoom < s.camera.maxZoom(); i++ {
				click("Zoom in")
			}
			stage, ok := tester.AccessByRole(ui.RoleRegion, "Preview image")
			if !ok || s.camera.zoom != s.camera.maxZoom() || s.camera.zoom <= 2 {
				t.Fatalf("camera did not zoom to the phone pixels: %g", s.camera.zoom)
			}
			shot := tester.Image()
			x, y := int(stage.Bounds.X+stage.Bounds.W/2), int(stage.Bounds.Y+stage.Bounds.H/2)
			var transitions int
			for offset := -120; offset < 120; offset++ {
				if tc.rotated {
					if shot.RGBAAt(x, y+offset).R > 128 && shot.RGBAAt(x, y+offset+1).R <= 128 {
						transitions++
					}
				} else if shot.RGBAAt(x+offset, y).R > 128 && shot.RGBAAt(x+offset+1, y).R <= 128 {
					transitions++
				}
			}
			if transitions < 15 {
				t.Fatalf("zoom blurred or misoriented phone rulings: %d", transitions)
			}
			desktop.runOnUI(func() { desktop.copyLightboxPreviewOnUI(desktop.lightbox) })
			tester.Frame()
			awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.lightboxClipboard.pending }, tester.Frame, "phone clipboard")
			copied, err := png.Decode(bytes.NewReader(clipboard))
			if err != nil {
				t.Fatal(err)
			}
			if copied.Bounds() != tc.bounds {
				t.Fatalf("clipboard dimensions = %v, want %v", copied.Bounds(), tc.bounds)
			}
			for i, want := range tc.mask {
				x, y := 200+(i%2)*(tc.bounds.Dx()-400), 200+(i/2)*(tc.bounds.Dy()-400)
				got := color.RGBAModel.Convert(copied.At(x, y)).(color.RGBA)
				if absInt(int(got.R)-int(want.R)) > 12 || absInt(int(got.G)-int(want.G)) > 12 || absInt(int(got.B)-int(want.B)) > 12 {
					t.Fatalf("clipboard orientation marker %d: got %v, want %v", i, got, want)
				}
			}
		})
	}
}

func phoneFixtureRotate(jpegData []byte) []byte {
	// TIFF image-width/height are unchanged; EXIF Orientation 6 is 90° CW.
	exif := []byte{'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	app1 := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(len(exif)+2))
	return bytes.Join([][]byte{jpegData[:2], app1, exif, jpegData[2:]}, nil)
}
