package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

func TestDesktopAssetsShowsPreseededCachedWebP(t *testing.T) {
	repoPath, asset, cachePath := seedCachedPreviewRepository(t, "cached preview pixels")
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	label := filepath.Base(repoPath)
	if err := tester.Click(label); err != nil {
		t.Fatalf("open recent repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("preseeded cache missing: %v", err)
	}
	assetLabel := fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)
	if err := tester.Click(assetLabel); err != nil {
		t.Fatalf("select asset %q from %q: %v", assetLabel, tester.Texts(), err)
	}
	if runtime.GOOS != "linux" {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewUnsupported)
		if !tester.HasText("Cached previews are unavailable on this platform.") {
			t.Fatal("unsupported preview message missing")
		}
		return
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	shot := tester.Image()
	if !hasExpectedPreviewBitmap(desktop.previewPixels) || !hasExpectedPreviewPixels(shot) {
		writeScreenshot(t, "workspace-cached-preview-missing-pixels", shot)
		t.Fatal("Assets detail pane did not render pixels from the preseeded cached WebP")
	}
	assertPreviewScreenshotRejectsShiftAndScale(t, shot)
	writeScreenshot(t, "workspace-cached-preview", shot)

	bitmap := desktop.previewBitmap
	if bitmap == nil {
		t.Fatal("window preview bitmap was not allocated")
	}
	if w, h := bitmap.Size(); w != previewBitmapSide || h != previewBitmapSide {
		t.Fatalf("preview bitmap dimensions changed to %dx%d", w, h)
	}
	if len(desktop.previewPixels.Pix) != previewBitmapSide*previewBitmapSide*4 {
		t.Fatalf("preview RGBA storage = %d bytes", len(desktop.previewPixels.Pix))
	}
}

func TestDesktopAssetsShowsPreseededCachedVideoWebP(t *testing.T) {
	repoPath, asset, cachePath := seedCachedVideoRepository(t, "cached video preview")
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	label := filepath.Base(repoPath)
	if err := tester.Click(label); err != nil {
		t.Fatalf("open video repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("preseeded video WebP missing: %v", err)
	}
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)); err != nil {
		t.Fatalf("select video asset: %v; texts=%q", err, tester.Texts())
	}
	if runtime.GOOS != "linux" {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewUnsupported)
		if !tester.HasText("Cached previews are unavailable on this platform.") {
			t.Fatal("unsupported preview message missing")
		}
		return
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	identity, _, _, _ := desktop.preview.current()
	if !identity.isVideo || identity.tier != 320 || previewTierForMedia(identity.isVideo) != 320 {
		t.Fatalf("video preview identity = video:%t tier:%d", identity.isVideo, identity.tier)
	}
	shot := tester.Image()
	if !hasExpectedPreviewBitmap(desktop.previewPixels) || !hasExpectedPreviewPixels(shot) {
		t.Fatal("video Assets detail pane did not render the preseeded 320px WebP cache")
	}
	assertPreviewScreenshotRejectsShiftAndScale(t, shot)
	writeScreenshot(t, "workspace-cached-video-preview", shot)
}

func TestDesktopAssetsShowsCacheMissWithoutGenerating(t *testing.T) {
	repoPath, asset, cachePath := seedCachedPreviewRepository(t, "cache miss no generation")
	if err := os.Remove(cachePath); err != nil {
		t.Fatal(err)
	}
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	label := filepath.Base(repoPath)
	if err := tester.Click(label); err != nil {
		t.Fatalf("open recent repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)); err != nil {
		t.Fatal(err)
	}
	want, message := previewViewMiss, "No cached preview is available. This view does not generate previews."
	if runtime.GOOS != "linux" {
		want, message = previewViewUnsupported, "Cached previews are unavailable on this platform."
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, want)
	if !tester.HasText(message) {
		t.Fatalf("cache miss state missing: %q", tester.Texts())
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("cache miss path was generated or replaced: %v", err)
	}
}
