package nativeui

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeRescanShowsColdScannedPNG(t *testing.T) {
	report := requireColdPNGEncoder(t)
	isolateConfigDir(t)
	repoPath := t.TempDir()
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	repoPath = repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(repoPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()

	const name = "new-cold-scanned.png"
	writeColdFixturePNG(t, filepath.Join(repoPath, name))
	runWorkspaceCommand(t, desktop, tester, "rescan-repository")
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	row := rowForName(desktop.workspace.Assets, name)
	if row.ID == 0 || desktop.paletteRescanError != "" {
		t.Fatalf("mounted Rescan did not register the new PNG: %+v / %s", row, desktop.paletteRescanError)
	}
	repo, err = store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := repo.GetImageByID(row.ID)
	if closeErr := repo.Close(); err != nil || closeErr != nil || asset.SourceRevision <= 0 || asset.SourceFingerprint == "" {
		t.Fatalf("Rescan did not persist the source fingerprint: %+v / %v / %v", asset, err, closeErr)
	}
	cache, err := service.SystemPreviewCachePath(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	thumbs := filepath.Join(cache, "thumbs")
	if items, err := os.ReadDir(thumbs); (err != nil && !os.IsNotExist(err)) || len(items) != 0 {
		t.Fatalf("fixture must reach selection with a cold cache: %v, %v", items, err)
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	awaitCanvasPosters(t, desktop, dispatcher, tester, 1, 1)
	assertColdPNGVisible(t, tester, row.ID, name, repoPath, report, true)
	openFolderPreviewForID(t, desktop, dispatcher, tester, row.ID)
	assertWindowPreviewColor(t, desktop, dispatcher, tester, color.RGBA{G: 245, A: 255})
}

func requireColdPNGEncoder(t *testing.T) string {
	t.Helper()
	if os.Getenv("LOOM_TEST_COLD_PNG") != "1" {
		t.Skip("set LOOM_TEST_COLD_PNG=1 to require the real FFmpeg encoder")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatalf("the required FFmpeg/libwebp build is missing: %v", err)
	}
	report := filepath.Join(t.TempDir(), "loom-encoder-report.log")
	t.Setenv("FFREPORT", "file='"+filepath.ToSlash(report)+"':level=32")
	// Establish that this exact installed executable accepts the reporting knob.
	if output, err := exec.CommandContext(t.Context(), ffmpeg, "-version").CombinedOutput(); err != nil {
		t.Fatalf("FFmpeg report control failed: %v: %s", err, output)
	}
	if err := os.Remove(report); err != nil {
		t.Fatalf("FFmpeg report control did not create the disposable report: %v", err)
	}
	if !cachedPreviewFixtureSupported() {
		t.Fatal("cold PNG preview fixture requires a supported Linux or Windows host")
	}
	return report
}

func writeColdFixturePNG(t *testing.T, path string) {
	t.Helper()
	// Wider than the rendition tier so the original Wails scale takes effect.
	source := image.NewRGBA(image.Rect(0, 0, 800, 400))
	draw.Draw(source, source.Bounds(), image.NewUniform(color.RGBA{G: 245, A: 255}), image.Point{}, draw.Src)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err, closeErr := png.Encode(file, source), file.Close(); err != nil || closeErr != nil {
		t.Fatalf("write cold fixture PNG: %v / %v", err, closeErr)
	}
}

func assertColdPNGVisible(t *testing.T, tester *ui.Tester, id int64, name, repoPath, report string, persisted bool) {
	t.Helper()
	cache, err := service.SystemPreviewCachePath(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	thumbs := filepath.Join(cache, "thumbs")
	card, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, name))
	if !ok || card.Bounds.W <= 0 || card.Bounds.H <= 0 {
		t.Fatalf("mounted Assets drawer has no reachable %q row", name)
	}
	well := ui.Rect{X: card.Bounds.X + 8, Y: card.Bounds.Y + (card.Bounds.H-36)/2, W: 50, H: 36}
	if !canvasPosterHasFixturePixels(tester.Image(), well) {
		t.Fatal("selected card did not display decoded preview pixels")
	}
	if _, err := os.Lstat(report); !os.IsNotExist(err) {
		t.Fatalf("preview retained inherited FFREPORT: %v", err)
	}
	items, err := os.ReadDir(thumbs)
	if err != nil && (persisted || !os.IsNotExist(err)) {
		t.Fatal(err)
	}
	if persisted {
		if len(items) != 1 || filepath.Ext(items[0].Name()) != ".webp" {
			t.Fatalf("regular source did not persist the WebP poster: %v", items)
		}
	} else if len(items) != 0 {
		t.Fatalf("ephemeral preview wrote a cache entry: %v", items)
	}
}
