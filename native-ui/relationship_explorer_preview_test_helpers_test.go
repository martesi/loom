package nativeui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func newRelationshipPreviewJourney(t *testing.T) (*Desktop, *queuedDispatcher, *ui.Tester, string, int64, int64) {
	t.Helper()
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "Delayed relationship preview")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repoPath, "source.png"), color.RGBA{R: 180, G: 90, B: 60, A: 255})
	writePNG(t, filepath.Join(repoPath, "derived.png"), color.RGBA{R: 60, G: 90, B: 180, A: 255})
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	var source, derived store.Image
	for _, image := range images {
		switch filepath.Base(image.FilePath) {
		case "source.png":
			source = image
		case "derived.png":
			derived = image
		}
	}
	if source.ID <= 0 || derived.ID <= 0 || source.ID == derived.ID {
		_ = repo.Close()
		t.Fatalf("preview fixture endpoints = source:%d derived:%d", source.ID, derived.ID)
	}
	if err := repo.SetCanvasPosition(source.ID, 80, 80); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if _, err := repo.LinkSource(source.ID, derived.ID); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	seedPreviewCache(t, repoPath, derived, previewTier)
	opened, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	desktop.preview.canvasPosterLookup = skipBackgroundPosterInOrderingTest
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	if err := tester.Click(filepath.Base(opened.Path)); err != nil {
		t.Fatalf("open real cached-preview repository: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatal(err)
	}
	clickCanvasAsset(t, tester, desktop, source.ID, "source.png")
	return desktop, dispatcher, tester, repoPath, source.ID, derived.ID
}

// A queued dispatcher deliberately holds callbacks in these ordering tests.
// Keep unrelated posters out of that queue and leave selected lookups real.
func skipBackgroundPosterInOrderingTest(context.Context, desktopPreviewSession, service.PreviewRequest) (service.PreviewResult, error) {
	return service.PreviewResult{Outcome: service.PreviewMiss}, os.ErrNotExist
}
