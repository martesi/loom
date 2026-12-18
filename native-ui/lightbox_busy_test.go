package nativeui

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestLightboxRecoversWhenRepositoryIsBrieflyBusy(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("native preview needs Linux or Windows")
	}
	isolateConfigDir(t)
	path, first, _, related := lightboxFixture(t, false)
	seedLightboxRelatedPoster(t, path, related)
	t.Setenv("PATH", t.TempDir())
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	relatedBusy := make(chan struct{}, 1)
	d.lightboxPreview = newDesktopPreviewWithPresentation(d, d.applyLightboxPreviewOnUI, false)
	d.lightboxPreview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := session.(*service.PreviewSession).LookupPosterRendition(ctx, request)
		if request.ImageID == related.ID && result.Outcome == service.PreviewBusy {
			select {
			case relatedBusy <- struct{}{}:
			default:
			}
		}
		return result, err
	}
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	d.openRepository(path)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	openCatalogDrawer(t, tester)
	_, legacy := tester.AccessNamed("Folders")
	if legacy {
		clickDrawerPaletteControl(t, tester, "Folders")
		awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder == nil || d.assetFolder.pending }, tester.Frame, "folder listing")
	}

	holdBriefly := func() {
		t.Helper()
		release := store.LockRepoOperations(path)
		var once sync.Once
		unlock := func() { once.Do(release) }
		timer := time.AfterFunc(130*time.Millisecond, unlock)
		t.Cleanup(func() { timer.Stop(); unlock() })
	}
	label := assetListItemLabel(first.ID, filepath.Base(first.FilePath))
	clickDrawerPaletteControl(t, tester, label)
	if legacy {
		holdBriefly()
		row, ok := tester.Find(label)
		if !ok {
			t.Fatalf("missing folder row %q", label)
		}
		tester.ClickCount(row.Center(), 2)
	} else {
		if err := tester.RightClick(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		holdBriefly()
		clickDrawerPaletteControl(t, tester, "Preview")
	}
	s := d.lightbox
	if s == nil || s.position.id != first.ID {
		t.Fatal("the selected asset did not open in Lightbox")
	}
	waitLightboxBitmap(t, s, dispatcher, tester)

	// Hold until the actual related rendition reports Busy, not a timer.
	release := sync.OnceFunc(store.LockRepoOperations(path))
	t.Cleanup(release)
	clickDrawerPaletteControl(t, tester, "Show info panel")
	showRelatedForTest(t, tester)
	deadline := time.After(5 * time.Second)
waitForBusy:
	for {
		select {
		case <-relatedBusy:
			break waitForBusy
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-deadline:
			t.Fatal("related Lightbox rendition did not encounter the held repository lock")
		}
	}
	release()
	awaitLightboxRelatedPoster(t, d, dispatcher, tester, canvasPosterKey{id: related.ID})
	tile, ok := tester.AccessByRole(ui.RoleButton, filepath.Base(related.FilePath))
	if !ok {
		t.Fatal("related Lightbox tile is missing")
	}
	x, y := int(tile.Bounds.X+tile.Bounds.W/2), int(tile.Bounds.Y+tile.Bounds.H/2)
	pixel := tester.Image().RGBAAt(x, y)
	if pixel.B <= 150 || pixel.R > 50 || pixel.G > 50 || pixel.A != 255 {
		t.Fatalf("related poster never recovered its source pixels: %v", pixel)
	}
}

func TestLightboxBusyRetryDoesNotRestartCanceledSlide(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	result, err := retryLightboxBusy(ctx, func() (service.PreviewResult, error) {
		calls++
		cancel()
		return service.PreviewResult{ImageID: 42, Outcome: service.PreviewBusy}, errors.New("fixture held the preview slot")
	})
	if calls != 1 || result.ImageID != 42 || result.Outcome != service.PreviewCanceled || !errors.Is(err, context.Canceled) {
		t.Fatalf("closed slide was retried or lost its identity: calls=%d result=%+v error=%v", calls, result, err)
	}
}
