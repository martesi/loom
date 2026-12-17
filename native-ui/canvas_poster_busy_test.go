package nativeui

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeCanvasPromotionRecoversFromTransientBusy(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined cached previews require Linux or Windows")
	}
	fixture := seedCanvasPromotionFixture(t, true)
	key := canvasPosterKey{id: fixture.ids["poster.png"]}
	d := NewDesktop(nil)
	dispatch := newQueuedDispatcher()
	d.attachDispatcher(dispatch)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	busy := make(chan struct{}, 1)
	d.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, req service.PreviewRequest) (service.PreviewResult, error) {
		result, err := session.Lookup(ctx, req)
		if req.ImageID == key.id && req.Tier == 640 && result.Outcome == service.PreviewBusy {
			select {
			case busy <- struct{}{}:
			default:
			}
		}
		return result, err
	}

	d.openRepository(fixture.path)
	awaitDesktopLoad(t, d, dispatch)
	tester := ui.NewTester(d.View, float32(1100), float32(720))
	tester.Frame()
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatal(err)
	}
	awaitCanvasPosters(t, d, dispatch, tester, 2, 2)
	card := canvasPointerCard(t, tester, fixture, "poster.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Frame()
	tester.SetScale(2)
	tester.Frame()
	release := sync.OnceFunc(store.LockRepoOperations(fixture.path))
	t.Cleanup(release)
	tester.Advance(canvasPromotionDelay)
	frames := time.NewTicker(5 * time.Millisecond)
	defer frames.Stop()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
waitForBusy:
	for {
		select {
		case <-busy:
			release()
			break waitForBusy
		case <-frames.C:
			// As on a native host, let the previous rendition finish
			// dispatching before the selected 640 lookup takes the slot.
			drainQueuedUpdates(dispatch)
			tester.Frame()
		case <-deadline.C:
			t.Fatal("higher-tier lookup did not encounter the held repository lock")
		}
	}
	awaitRepositoryPhase(t, dispatch, func() bool {
		entry := d.canvasPosterPromotions[key]
		return entry == nil || entry.loadedTier != 640
	}, tester.Frame, "Canvas promotion after transient contention")
	card = canvasPointerCard(t, tester, fixture, "poster.png", true)
	shot := tester.Image()
	pixel := shot.RGBAAt(int(2*(card.X+card.W/4)), int(2*(card.Y+card.H/3)))
	if pixel.R < 180 || pixel.G > 80 || pixel.B < 150 {
		t.Fatalf("Canvas did not paint the recovered high-detail pixels: %v", pixel)
	}
}
