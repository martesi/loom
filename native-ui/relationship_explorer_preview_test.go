package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestRelationshipNavigationBackRejectsGatedRealPreviewResult(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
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
	if err := repo.SetCanvasPosition(source.ID, 80, 80); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id, pairing_order) VALUES (?, ?, 0)`, source.ID, derived.ID); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if cachePath := seedPreviewCache(t, repoPath, derived, previewTier); cachePath == "" {
		t.Fatal("fixture cache path is empty")
	}
	opened, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	if err := tester.Click(filepath.Base(opened.Path)); err != nil {
		t.Fatalf("open real cached-preview repository: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("source.png · " + fmt.Sprint(source.ID)); err != nil {
		t.Fatalf("select real source asset: %v; texts=%q", err, tester.Texts())
	}
	type lookupResult struct {
		result service.PreviewResult
		err    error
	}
	lookupFinished := make(chan lookupResult, 1)
	lookupCanceled := make(chan struct{})
	lookupReturned := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseGate := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseGate)
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, lookupErr := realLookup(ctx, session, request)
		lookupFinished <- lookupResult{result: result, err: lookupErr}
		<-ctx.Done()
		close(lookupCanceled)
		<-release
		close(lookupReturned)
		return result, lookupErr
	}
	if err := tester.Click(relationshipActionName("derived.png · " + fmt.Sprint(derived.ID))); err != nil {
		t.Fatalf("navigate through mounted real relationship: %v; texts=%q", err, tester.Texts())
	}
	if desktop.selectedID != derived.ID {
		t.Fatalf("relationship navigation selected %d, want %d", desktop.selectedID, derived.ID)
	}
	select {
	case outcome := <-lookupFinished:
		if outcome.err != nil || outcome.result.Outcome != service.PreviewReady || outcome.result.Image == nil {
			t.Fatalf("real cached preview did not produce a ready image before gating: outcome=%#v", outcome)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real cached preview lookup did not finish before the gate")
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("Back while real preview result is gated: %v", err)
	}
	select {
	case <-lookupCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("Back did not cancel the gated real preview request")
	}
	releaseGate()
	select {
	case <-lookupReturned:
	case <-time.After(5 * time.Second):
		t.Fatal("gated real preview lookup did not return")
	}
	desktop.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := desktop.preview.wait(ctx); err != nil {
		t.Fatalf("preview shutdown did not drain the gated result: %v", err)
	}
	for {
		select {
		case update := <-dispatcher.updates:
			update()
		default:
			tester.Frame()
			if desktop.workspace != nil || desktop.selectedID != 0 || desktop.previewStatus.Kind == previewViewReady {
				t.Fatalf("stale real preview or workspace was published after Back: workspace=%#v selection=%d preview=%#v",
					desktop.workspace, desktop.selectedID, desktop.previewStatus)
			}
			return
		}
	}
}
