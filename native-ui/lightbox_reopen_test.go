package nativeui

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestLightboxImmediateReopenUsesVerifiedOriginal(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined native previews require Linux or Windows")
	}
	isolateConfigDir(t)
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	const name = "original.png"
	writeColdFixturePNG(t, filepath.Join(root, name))
	repo, err := store.Bootstrap(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	d.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	var shown image.Image
	d.lightboxPreview = newDesktopPreviewWithPresentation(d, func(identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
		d.applyLightboxPreviewOnUI(identity, result, err, state)
		shown = result.Image
	}, false)
	closed := make(chan desktopPreviewSession, 1)
	closeSession := d.lightboxPreview.closeSession
	d.lightboxPreview.closeSession = func(session desktopPreviewSession) error {
		err := closeSession(session)
		select {
		case closed <- session:
		default:
		}
		return err
	}
	d.openRepository(root)
	awaitDesktopLoad(t, d, dispatcher)
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	tester.Frame()
	id := rowForName(d.workspace.Assets, name).ID
	open := func() image.Image {
		openFolderPreviewForID(t, d, dispatcher, tester, id)
		waitLightboxBitmap(t, d.lightbox, dispatcher, tester)
		return shown
	}
	dismiss := func() {
		tester.Key(0, ui.KeyEscape)
		tester.Advance(80 * time.Millisecond)
		tester.Frame()
		if d.lightbox != nil {
			t.Fatal("Escape did not close the Lightbox")
		}
	}
	first := open()
	_, originalSession, _, _ := d.lightboxPreview.current()
	dismiss()
	if next := open(); first == nil || first != next {
		t.Fatal("reopen did not present the same source-verified original buffer")
	}
	_, reopenedSession, _, _ := d.lightboxPreview.current()
	if reopenedSession == nil || reopenedSession != originalSession {
		t.Fatal("immediate reopen retired the active preview session")
	}
	dismiss()
	select {
	case got := <-closed:
		_, current, _, _ := d.lightboxPreview.current()
		if got != reopenedSession || current != nil {
			t.Fatal("idle retirement did not detach and close the last Lightbox session")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("idle preview session kept repository handles after the cache deadline")
	}
	if next := open(); next == first {
		t.Fatal("reopen after idle retirement reused the old original buffer")
	}
}
