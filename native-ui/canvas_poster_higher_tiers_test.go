package nativeui

import (
	"context"
	"encoding/base64"
	"image/color"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

// Lossless WebP fixtures: 1280×640 blue/cyan and 2048×1024 red/yellow.
const canvasPoster1280 = "UklGRlIAAABXRUJQVlA4TEUAAAAv/8SfAA9wr/KznI/7/EcLyKRt5t/0DPRPRP8n4LnL5T/+4z/+4z/+4z/+4z/+4z/+4z/+4z/+4z/+4z/+4z/+4z/+czcA"
const canvasPoster2048 = "UklGRo4AAABXRUJQVlA4TIEAAAAv/8f/AA/wrey/658BZf6jBWTSNvNvegp6J6L/E/D85fMf//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//Ef//EfnwEA"

func TestNativeCanvasUsesSettledHigherCachedTiers(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined cached previews require Linux or Windows")
	}
	fixture := seedCanvasPromotionFixture(t, true)
	id := fixture.ids["poster.png"]
	// The Wails shell keeps the Canvas full width. The second card lies
	// inside at 2.5× and outside at 3.5×, independent of drawer width.
	if err := (&service.ImageService{}).SetPosition(fixture.path, fixture.ids["second.png"], 335, 186); err != nil {
		t.Fatal(err)
	}
	seedHigherCanvasPoster(t, fixture.path, id, 1280, canvasPoster1280)
	type lookup struct {
		request service.PreviewRequest
		outcome service.PreviewOutcome
		err     error
	}
	requests := make(chan lookup, 8)
	release := make(chan struct{})
	d := NewDesktop(nil)
	dispatch := newQueuedDispatcher()
	d.attachDispatcher(dispatch)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	d.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, req service.PreviewRequest) (service.PreviewResult, error) {
		result, err := session.Lookup(ctx, req)
		if req.ImageID == id && req.Tier > 320 {
			requests <- lookup{req, result.Outcome, err}
			if req.Tier == 2048 && result.Outcome == service.PreviewReady {
				<-release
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

	read := func(tier int, outcome service.PreviewOutcome) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case got := <-requests:
				if got.request.ImageID != id || got.request.IsVideo || got.request.Tier != tier || got.outcome != outcome {
					t.Fatalf("unexpected poster lookup: %+v, want current still tier %d outcome %v", got, tier, outcome)
				}
				return
			case update := <-dispatch.updates:
				// An unselected completion may already be queued. Let
				// the one-slot worker return to the newly selected tier.
				update()
			case <-deadline:
				d.preview.mu.Lock()
				batch := d.preview.canvasPosters
				d.preview.mu.Unlock()
				t.Fatalf("no cached poster lookup for %d: projection=%+v loaded=%d demand=%d active=%t done=%t",
					tier, selectedCanvasPromotion(d).projection, selectedCanvasPromotion(d).loadedTier, batch.promotionTier,
					batch.activePromotion, batch.promotionDone)
			}
		}
	}
	expectTier := func(tier, side int, visible ...int64) {
		t.Helper()
		awaitRepositoryPhase(t, dispatch, func() bool { return selectedCanvasPromotion(d).loadedTier != tier }, tester.Frame, "selected Canvas tier")
		w, h := selectedCanvasPromotion(d).bitmap.Size()
		if w != side || h != side/2 || len(d.canvasPosterBitmaps) != len(visible) {
			t.Fatalf("tier %d stored %d×%d with %d baseline posters; want max side %d and keys %v", tier, w, h, len(d.canvasPosterBitmaps), side, visible)
		}
		for _, visibleID := range visible {
			if d.canvasPosterBitmaps[canvasPosterKey{id: visibleID}] == nil {
				t.Fatalf("tier %d lost the visible baseline for image %d", tier, visibleID)
			}
		}
	}
	zoom := func(value float64) {
		t.Helper()
		d.runOnUI(func() { d.changeCameraOnUI(service.Viewport{Zoom: value}) })
		tester.Frame()
	}

	tester.SetScale(2)
	tester.Frame()
	tester.Advance(canvasPromotionDelay)
	read(640, service.PreviewReady)
	expectTier(640, 320, id, fixture.ids["second.png"])
	assertCanvasPromotionPixels(t, tester, fixture, true)

	zoom(2.5)
	assertCanvasTransitionPixel(t, tester, fixture, color.RGBA{R: 224, G: 32, B: 208, A: 255})
	tester.Advance(canvasPromotionDelay - time.Millisecond)
	assertNoCanvasPromotionDemand(t, d)
	assertCanvasTransitionPixel(t, tester, fixture, color.RGBA{R: 224, G: 32, B: 208, A: 255})
	tester.Advance(time.Millisecond)
	read(1280, service.PreviewReady)
	expectTier(1280, 640, id, fixture.ids["second.png"])
	assertHigherCanvasPixels(t, tester, fixture, color.RGBA{R: 19, G: 67, B: 238}, color.RGBA{R: 44, G: 229, B: 238})

	zoom(3.5)
	tester.Advance(canvasPromotionDelay)
	read(2048, service.PreviewMiss)
	awaitCanvasPromotionOutcome(t, d, dispatch, tester, true)
	if selectedCanvasPromotion(d).loadedTier != 1280 {
		t.Fatal("missing 2048 cache discarded the last accepted 1280 rendition")
	}
	assertHigherCanvasPixels(t, tester, fixture, color.RGBA{R: 19, G: 67, B: 238}, color.RGBA{R: 44, G: 229, B: 238})

	seedHigherCanvasPoster(t, fixture.path, id, 2048, canvasPoster2048)
	tester.Advance(time.Second)
	select {
	case got := <-requests:
		t.Fatalf("stable miss retried without a projection change: %+v", got)
	default:
	}
	tester.SetScale(1)
	tester.Frame()
	tester.Advance(canvasPromotionDelay)
	tester.SetScale(2)
	tester.Frame()
	tester.Advance(canvasPromotionDelay)
	read(2048, service.PreviewReady)
	close(release)
	awaitCanvasPromotionStaged(t, d, dispatch)
	tester.SetScale(1)
	tester.Frame()
	if selectedCanvasPromotion(d).pending != nil || selectedCanvasPromotion(d).loadedTier != 1280 {
		t.Fatal("new DPI accepted the staged 2048 result or lost the prior accepted bitmap")
	}
	low := selectedCanvasPromotion(d).projection
	if low.key.id != id || low.viewport.Zoom != 3.5 || low.scale != 1 || low.tier != 1280 {
		t.Fatalf("expected the same selected card in the lower realized tier: %+v", low)
	}
	tester.Advance(canvasPromotionDelay)
	assertHigherCanvasPixels(t, tester, fixture, color.RGBA{R: 19, G: 67, B: 238}, color.RGBA{R: 44, G: 229, B: 238})

	tester.SetScale(2)
	tester.Frame()
	tester.Advance(canvasPromotionDelay)
	read(2048, service.PreviewReady)
	// The second card now lies outside the host and releases its baseline.
	expectTier(2048, 1024, id)
	high := selectedCanvasPromotion(d).projection
	outside := false
	for _, asset := range d.workspace.Canvas.Images {
		if asset.ID == fixture.ids["second.png"] {
			outside = asset.CanvasX*high.viewport.Zoom+high.viewport.X >= float64(high.host.W)
			break
		}
	}
	if !outside {
		t.Fatal("the second fixture card must be outside the actual Canvas host")
	}
	assertHigherCanvasPixels(t, tester, fixture, color.RGBA{R: 233, G: 52, B: 52}, color.RGBA{R: 239, G: 217, B: 40})

	zoom(2.5)
	assertCanvasTransitionPixel(t, tester, fixture, color.RGBA{R: 233, G: 52, B: 52, A: 255})
	zoom(1)
	tester.SetScale(1)
	tester.Frame()
	tester.Advance(canvasPromotionDelay)
	assertCanvasPromotionPixels(t, tester, fixture, false)
	assertNoCanvasPromotionDemand(t, d)
}

func seedHigherCanvasPoster(t *testing.T, path string, id int64, tier int, payload string) {
	t.Helper()
	repo, err := store.OpenReadOnly(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	row, err := repo.GetImageByID(id)
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seedPreviewCache(t, path, row, tier), bytes, 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertHigherCanvasPixels(t *testing.T, tester *ui.Tester, fixture nativeArrangeFixture, left, right color.RGBA) {
	t.Helper()
	card := canvasPointerCard(t, tester, fixture, "poster.png", true)
	img := tester.Image()
	scale := float32(img.Bounds().Dx()) / 1100
	for _, sample := range []struct {
		fraction float32
		want     color.RGBA
	}{{0.25, left}, {0.75, right}} {
		x, y := (card.X+card.W*sample.fraction)*scale, (card.Y+card.H/3)*scale
		got := img.RGBAAt(int(x), int(y))
		if got.R != sample.want.R || got.G != sample.want.G || got.B != sample.want.B || got.A != 255 {
			t.Fatalf("Canvas painted %v at (%g,%g), want %v", got, x, y, sample.want)
		}
	}
}

func assertCanvasTransitionPixel(t *testing.T, tester *ui.Tester, fixture nativeArrangeFixture, want color.RGBA) {
	t.Helper()
	card := canvasPointerCard(t, tester, fixture, "poster.png", true)
	img := tester.Image()
	scale := float32(img.Bounds().Dx()) / 1100
	x, y := (card.X+card.W/4)*scale, (card.Y+card.H/3)*scale
	if got := img.RGBAAt(int(x), int(y)); got != want {
		t.Fatalf("Canvas flashed to %v during a detail transition; keep %v", got, want)
	}
}
