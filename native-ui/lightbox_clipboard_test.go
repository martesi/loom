package nativeui

import (
	"bytes"
	"errors"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLightboxCopyPreviewPublishesCurrentPixels(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("cached preview requires Linux or Windows")
	}
	isolateConfigDir(t)
	repoPath, first, second, _ := seedLightboxFixture(t)
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	var copied []byte
	var writes int
	var writeErr error
	desktop.lightboxClipboard.writePNG = func(data []byte) error {
		writes++
		copied = append([]byte(nil), data...)
		return writeErr
	}
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	desktop.openRepository(repoPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	waitCopy := func() {
		t.Helper()
		awaitRepositoryPhase(t, dispatcher, func() bool {
			return desktop.lightboxClipboard.pending
		}, func() { tester.Frame() }, "preview copy")
	}
	openFolderPreviewForID(t, desktop, dispatcher, tester, first.ID)
	s := desktop.lightbox
	if s == nil {
		t.Fatal("Lightbox did not open")
	}
	waitLightboxBitmap(t, s, dispatcher, tester)
	desktop.runOnUI(func() { desktop.copyLightboxPreviewOnUI(desktop.lightbox) })
	tester.Frame()
	waitCopy()
	img, err := png.Decode(bytes.NewReader(copied))
	if err != nil || writes != 1 || s.copyStatus != "Preview copied." {
		t.Fatalf("copy did not publish a valid PNG: writes=%d, status=%q, decode=%v", writes, s.copyStatus, err)
	}
	want := s.copySource
	if img.Bounds() != want.Bounds() {
		t.Fatalf("copied bounds = %v, want %v", img.Bounds(), want.Bounds())
	}
	for y := want.Bounds().Min.Y; y < want.Bounds().Max.Y; y++ {
		for x := want.Bounds().Min.X; x < want.Bounds().Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			wr, wg, wb, wa := want.At(x, y).RGBA()
			if r != wr || g != wg || b != wb || a != wa {
				t.Fatalf("copied pixel (%d,%d) differs from the displayed preview", x, y)
			}
		}
	}

	// Change the visible slide before delivery of the queued encode result.
	desktop.runOnUI(func() { desktop.copyLightboxPreviewOnUI(desktop.lightbox) })
	tester.Frame()
	click("Next image")
	if s.position.id != second.ID {
		t.Fatal("test did not move to the second slide while copying")
	}
	waitCopy()
	if writes != 1 || s.copyStatus != "" {
		t.Fatalf("previous slide replaced the clipboard or reported success: writes=%d status=%q", writes, s.copyStatus)
	}

	waitLightboxBitmap(t, s, dispatcher, tester)
	writeErr = errors.New("fixture clipboard is unavailable")
	desktop.runOnUI(func() { desktop.copyLightboxPreviewOnUI(desktop.lightbox) })
	tester.Frame()
	waitCopy()
	if writes != 2 || s.copyStatus != "Could not copy the preview. Try saving the original." {
		t.Fatalf("copy failure is not actionable: writes=%d status=%q", writes, s.copyStatus)
	}
}
