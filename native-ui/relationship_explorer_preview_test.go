package nativeui

import (
	"context"
	"image/color"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestRelationshipNavigationBackRejectsGatedRealPreviewResult(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("native media preview requires Linux or Windows")
	}
	d, queue, tester, _, source, derived := newRelationshipPreviewJourney(t)
	release, canceled, decision := openGatedRelatedPreview(t, d, queue, tester, source, derived)
	defer release()
	viewer := d.lightbox
	if err := tester.Click("Back"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if d.lightbox != viewer || viewer.position.id != source || d.selectedID != source || viewer.bitmap != nil {
		t.Fatal("Lightbox history did not return to the source without changing the Canvas selection")
	}
	awaitSignal(t, canceled, "Back canceled the real derived lookup")
	release()
	assertObsoleteRelatedResult(t, decision)
	assertWindowPreviewColor(t, d, queue, tester, color.RGBA{R: 180, G: 90, B: 60, A: 255})
	if d.lightbox.position.id != source || d.selectedID != source || d.lightbox.position.id == derived {
		t.Fatal("late related pixels changed the Lightbox history or underlying Canvas selection")
	}
}

func TestRelationshipPreviewCloseRejectsGatedRealPreviewResult(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("native media preview requires Linux or Windows")
	}
	d, queue, tester, _, source, derived := newRelationshipPreviewJourney(t)
	release, canceled, decision := openGatedRelatedPreview(t, d, queue, tester, source, derived)
	defer release()
	viewer := d.lightbox
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.lightbox != nil || d.selectedID != source {
		t.Fatal("Escape did not close the related preview and preserve the Canvas selection")
	}
	d.Close()
	awaitSignal(t, canceled, "Close canceled the real derived lookup")
	release()
	assertObsoleteRelatedResult(t, decision)
	select {
	case <-d.lightboxPreview.done:
	case <-time.After(5 * time.Second):
		t.Fatal("closed window did not drain the related preview")
	}
	if !d.closed || d.lightbox != nil || viewer.bitmap != nil || d.selectedID != source {
		t.Fatal("late related pixels changed the closed window state")
	}
}

// Wrap the native session only to hold the result between its real lookup and
// UI publication. The lookup still uses the active row's verified provenance.
type gatedRelatedPreviewSession struct {
	*service.PreviewSession
}

func openGatedRelatedPreview(t *testing.T, d *Desktop, queue *queuedDispatcher, tester *ui.Tester, source, derived int64) (func(), <-chan struct{}, <-chan bool) {
	t.Helper()
	sourceRow, okSource := lightboxAsset(d.workspace, source)
	derivedRow, okDerived := lightboxAsset(d.workspace, derived)
	if !okSource || !okDerived {
		t.Fatal("real related preview rows are missing from the loaded workspace")
	}
	d.lightboxPreview = newDesktopPreviewWithPresentation(d, d.applyLightboxPreviewOnUI, false)
	result := make(chan service.PreviewResult, 1)
	decision := make(chan bool, 1)
	canceled, gate := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release)
	d.lightboxPreview.openSession = func(path string) (desktopPreviewSession, error) {
		session, err := service.OpenPreviewSession(path)
		if err != nil {
			return nil, err
		}
		return &gatedRelatedPreviewSession{session}, nil
	}
	d.lightboxPreview.lookup = func(ctx context.Context, session desktopPreviewSession, req service.PreviewRequest) (service.PreviewResult, error) {
		row := sourceRow
		if req.ImageID == derived {
			row = derivedRow
		}
		found, err := session.(*gatedRelatedPreviewSession).LookupLightboxRendition(ctx, req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
		// Let the normal worker retry contention before holding the result.
		transientBusy := found.Outcome == service.PreviewBusy && !found.CleanupFailed
		if req.ImageID == derived && !transientBusy {
			result <- found
			<-ctx.Done()
			close(canceled)
			<-gate
		}
		return found, err
	}
	d.lightboxPreview.afterLookup = func(identity previewIdentity, current bool) {
		if identity.imageID == derived {
			decision <- current
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	previewCanvasCardForJourney(t, tester, canvasAssetLabel(source, "source.png"))
	if d.lightbox == nil || d.lightbox.position.id != source {
		t.Fatal("Canvas double-click did not preview the selected source")
	}
	waitLightboxBitmap(t, d.lightbox, queue, tester)
	click("Show info panel")
	showRelatedForTest(t, tester)
	click("derived.png")
	if d.lightbox.position.id != derived || d.lightbox.bitmap != nil || d.selectedID != source {
		t.Fatal("related tile did not open its own still while preserving Canvas selection")
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case actual := <-result:
			if actual.Outcome != service.PreviewReady || actual.Image == nil {
				t.Fatalf("real derived pixels did not decode before the gate: %+v", actual)
			}
			return release, canceled, decision
		case update := <-queue.updates:
			update()
		case <-deadline:
			t.Fatal("real derived preview did not reach the publication gate")
		}
	}
}

func assertObsoleteRelatedResult(t *testing.T, decision <-chan bool) {
	t.Helper()
	select {
	case current := <-decision:
		if current {
			t.Fatal("late related pixels were still current after navigation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("preview worker did not adjudicate the canceled request")
	}
}
