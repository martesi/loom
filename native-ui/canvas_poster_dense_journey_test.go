package nativeui

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/media"
	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeCanvasPaintsDenseRealPostersAtMinimumZoom(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined native previews are unavailable")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("real poster encoding requires FFmpeg")
	}
	isolateConfigDir(t)
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	const total = 20
	names := make([]string, total)
	ids := make(map[string]int64, total)
	for i := range names {
		ext := ".png"
		if i%2 == 0 {
			ext = ".jpg"
		}
		names[i] = fmt.Sprintf("sample-%02d%s", i, ext)
		writeDensePosterOriginal(t, filepath.Join(repo.Path, names[i]), ext)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != total {
		t.Fatalf("poster fixture scan: rows=%d err=%v", len(rows), err)
	}
	for _, row := range rows {
		ids[filepath.Base(row.FilePath)] = row.ID
	}
	if err := repo.SetSetting(canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	svc := &service.ImageService{}
	geometry := make([]service.GeometryUpdate, 0, total)
	for i, name := range names {
		x, y := 80+float64(i%5)*490, 80+float64(i/5)*350
		w, h := 400., 280.
		geometry = append(geometry, service.GeometryUpdate{ImageID: ids[name], X: &x, Y: &y, W: &w, H: &h})
	}
	if err := svc.SetGeometry(repo.Path, geometry); err != nil {
		t.Fatal(err)
	}
	// Keep the dense poster grid below the floating Assets control.
	if err := svc.SetViewport(repo.Path, service.Viewport{Y: 70, Zoom: .05}); err != nil {
		t.Fatal(err)
	}

	session, err := service.OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	// The linked JPEG has an exact disk thumbnail from before it was moved.
	// All regular PNG/JPEG originals exercise cold production rendering.
	id := ids[names[0]]
	original := filepath.Join(repo.Path, names[0])
	got, err := session.LookupRendition(t.Context(), service.PreviewRequest{ImageID: id, Tier: 320})
	if got.Outcome != service.PreviewReady || err != nil {
		t.Fatalf("compute linked JPEG cache revision: outcome=%v err=%v", got.Outcome, err)
	}
	cache := filepath.Join(repo.Path, ".loom", "thumbs", fmt.Sprintf("%d-320-%s.webp", id, got.Revision))
	if err := (media.FFmpegProcessor{}).Preview(t.Context(), original, cache, 320, false); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), names[0])
	if err := os.Rename(original, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, original); err != nil {
		if os.IsPermission(err) {
			t.Skipf("cannot create fixture link: %v", err)
		}
		t.Fatal(err)
	}
	fixture := nativeArrangeFixture{path: repo.Path, ids: ids}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
	deadline := time.Now().Add(15 * time.Second)
	for len(desktop.canvasPosterBitmaps) < total && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		drainQueuedUpdates(dispatcher)
		tester.Frame()
	}
	shot := tester.Image()
	for _, name := range names {
		card := canvasPointerCard(t, tester, fixture, name, false)
		if !canvasPosterHasFixturePixels(shot, card) {
			t.Errorf("Canvas card %s at 5%% zoom does not show encoded green pixels: %v", name, card)
		}
	}
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	desktop.runOnUI(func() { desktop.assetSortActionOnUI()(assetsNameAscending) })
	tester.Frame()
	first := canvasPosterKey{id: id}
	for deadline := time.Now().Add(8 * time.Second); desktop.assetPosterOnUI(first) == nil && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
		drainQueuedUpdates(dispatcher)
		tester.Frame()
	}
	row, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, names[0]))
	well := ui.Rect{X: row.Bounds.X + 8, Y: row.Bounds.Y + (row.Bounds.H-36)/2, W: 50, H: 36}
	if !found || !canvasPosterHasFixturePixels(tester.Image(), well) {
		t.Fatal("Assets list did not paint the linked JPEG from the exact on-disk cache")
	}
}

func writeDensePosterOriginal(t *testing.T, path, ext string) {
	t.Helper()
	frame := image.NewRGBA(image.Rect(0, 0, 320, 224))
	for y := range 224 {
		for x := range 320 {
			frame.SetRGBA(x, y, color.RGBA{R: 17, G: uint8(213 + x%30), B: 19, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if ext == ".jpg" {
		err = jpeg.Encode(file, frame, nil)
	} else {
		err = png.Encode(file, frame)
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("encode source: %v; close source: %v", err, closeErr)
	}
}
