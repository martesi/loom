package nativeui

import (
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

// Real 640×320 lossless WebP with magenta and orange halves.
const promotedCanvasFixture = "UklGRlYAAABXRUJQVlA4TEkAAAAvf8JPAB8gJCBTnRM6gQAR4f9NCQLZxJ8njy+k+Y88MzFgpm2bQht/UBuBvpMj+j8BaTt7bfmP//iP//iP//iP//iP//iP/34tAA=="

func TestCanvasPreviewTier(t *testing.T) {
	for _, tt := range []struct {
		name                   string
		w, h, scale            float32
		sourceW, sourceH, want int
	}{
		{"threshold", 320, 180, 1, 1600, 1200, 320},
		{"next tier", 321, 180, 1, 1600, 1200, 640},
		{"cover and DPI", 160, 120, 2, 1600, 800, 640},
		{"640 inclusive", 320, 100, 2, 1600, 800, 640},
		{"1280 not promoted", 321, 100, 2, 1600, 800, 1280},
		{"2048 not promoted", 641, 100, 2, 1600, 800, 2048},
		{"source long-edge cap", 640, 320, 2, 300, 150, 320},
		{"portrait cover and DPI", 120, 160, 2, 800, 1600, 640},
		{"portrait source cap", 640, 320, 2, 150, 300, 320},
		{"unknown source", 640, 320, 2, 300, 0, 320},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := canvasPreviewTier(ui.Rect{W: tt.w, H: tt.h}, tt.sourceW, tt.sourceH, tt.scale); got != tt.want {
				t.Fatalf("tier = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestNativeCanvasPromotesSettledSelectedCachedPoster(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined cached previews require Linux or Windows")
	}
	for _, action := range []string{"ready", "miss", "stale viewport", "stale DPR"} {
		t.Run(action, func(t *testing.T) {
			fixture := seedCanvasPromotionFixture(t, action != "miss")
			id := fixture.ids["poster.png"]
			type result struct {
				request service.PreviewRequest
				outcome service.PreviewOutcome
				context context.Context
			}
			read := make(chan result, 4)
			release := make(chan struct{})
			desktop := NewDesktop(nil)
			dispatcher := newQueuedDispatcher()
			desktop.attachDispatcher(dispatcher)
			t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
			t.Cleanup(func() {
				select {
				case <-release:
				default:
					close(release)
				}
			})
			desktop.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
				res, err := session.Lookup(ctx, request)
				if request.ImageID == id && request.Tier == 640 {
					read <- result{request, res.Outcome, ctx}
					<-release // Hold a real decoded result, not a substituted preview.
				}
				return res, err
			}
			desktop.openRepository(fixture.path)
			awaitDesktopLoad(t, desktop, dispatcher)
			tester := ui.NewTester(desktop.View, float32(1100), float32(720))
			tester.Frame()
			if err := openCanvasInJourney(tester); err != nil {
				t.Fatal(err)
			}
			awaitCanvasPosters(t, desktop, dispatcher, tester, 2, 2)
			card := canvasPointerCard(t, tester, fixture, "poster.png", false)
			tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
			assertCanvasPromotionPixels(t, tester, fixture, false)
			tester.Key(ui.Cmd, ui.KeyEqual)
			tester.Frame()
			// 240 DIPs can use 320 cached pixels but not a higher tier.
			tester.Advance(canvasPromotionDelay)
			if desktop.canvasPosterRequest.tier > canvasPosterTier {
				t.Fatalf("240 backing pixels requested tier %d", desktop.canvasPosterRequest.tier)
			}
			// The same real projection crosses 320 backing pixels at DPR 2.
			tester.SetScale(2)
			advanceBeforeCanvasPromotion(tester)
			assertNoCanvasPromotionDemand(t, desktop)
			assertCanvasPromotionPixels(t, tester, fixture, false)
			tester.Frame()
			var loaded result
			deadline := time.After(5 * time.Second)
			frames := time.NewTicker(5 * time.Millisecond)
			defer frames.Stop()
		waitForLookup:
			for {
				select {
				case loaded = <-read:
					break waitForLookup
				case <-frames.C:
					// Native dispatches and settle timers keep running while
					// the worker cancels a prior 320 lookup or starts the 640 one.
					drainQueuedUpdates(dispatcher)
					tester.Frame()
				case <-deadline:
					t.Fatalf("no 640 cache lookup after settling projection %+v; pending %+v",
						selectedCanvasPromotion(desktop).projection, desktop.canvasPosterRequest)
				}
			}
			want := service.PreviewReady
			if action == "miss" {
				want = service.PreviewMiss
			}
			if loaded.request.ImageID != id || loaded.request.Tier != 640 || loaded.outcome != want {
				t.Fatalf("promotion lookup = %+v, want selected %d and outcome %v", loaded.request, id, want)
			}
			assertCanvasPromotionPixels(t, tester, fixture, false)
			if action == "stale viewport" {
				// A new camera intent cancels even while its projected tier
				// stays 640. Return to DPR 1 before allowing that result back.
				tester.Key(ui.Cmd, ui.KeyMinus)
				if loaded.context.Err() != context.Canceled {
					t.Fatal("obsolete projected viewport did not cancel")
				}
				tester.SetScale(1)
				tester.Frame()
			}
			close(release)
			if action == "stale DPR" {
				// Deliver the actual cached result before MyGo renders the
				// new scale. A queued UI callback alone cannot publish it.
				awaitCanvasPromotionStaged(t, desktop, dispatcher)
				tester.SetScale(1)
				tester.Frame()
				if selectedCanvasPromotion(desktop).bitmap != nil {
					t.Fatal("the new Draw kept a staged result from the old device scale")
				}
			}
			awaitCanvasPromotionOutcome(t, desktop, dispatcher, tester, action == "ready")
			assertCanvasPromotionPixels(t, tester, fixture, action == "ready")
			if action == "ready" {
				w, h := selectedCanvasPromotion(desktop).bitmap.Size()
				if w != 640 || h != 320 || len(desktop.canvasPosterBitmaps) != 2 {
					t.Fatalf("promotion dimensions = %d×%d; retained baseline count = %d", w, h, len(desktop.canvasPosterBitmaps))
				}
				// A settled low tier uses the original 320 cache again, even
				// after a successful higher rendition without a selection change.
				tester.SetScale(1)
				tester.Advance(canvasPromotionDelay)
				tester.Frame()
				awaitCanvasPromotionOutcome(t, desktop, dispatcher, tester, false)
				assertCanvasPromotionPixels(t, tester, fixture, false)
				if desktop.canvasPosterRequest.tier > canvasPosterTier {
					t.Fatal("lower scale still requested high detail")
				}
			}
			tester.Advance(time.Second)
			select {
			case unexpected := <-read:
				t.Fatalf("stable scope made a second upgrade request: %+v", unexpected.request)
			default:
			}
		})
	}
}

func seedCanvasPromotionFixture(t *testing.T, warm bool) nativeArrangeFixture {
	t.Helper()
	return seedCanvasPromotionSizedFixture(t, warm, 1600, 800)
}

func seedCanvasPromotionSizedFixture(t *testing.T, warm bool, width, height int) nativeArrangeFixture {
	t.Helper()
	fixture := seedNativeArrangeFixture(t, "Canvas cached promotion", chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "poster", Width: 120, Height: 100}, {ID: "second", Width: 120, Height: 100},
	}}, nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Y: 90, Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	// The poster sources match the display metadata; cached WebPs remain separate.
	for _, name := range []string{"poster.png", "second.png"} {
		f, err := os.Create(filepath.Join(fixture.path, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := base64.StdEncoding.DecodeString(promotedCanvasFixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		// Set display dimensions even when ffprobe is unavailable to the fixture.
		if _, err := repo.DB.Exec("UPDATE images SET width = ?, height = ? WHERE id = ?", width, height, row.ID); err != nil {
			t.Fatal(err)
		}
		seedPreviewCache(t, fixture.path, row, 320)
		if warm || row.ID != fixture.ids["poster.png"] {
			cache := seedPreviewCache(t, fixture.path, row, 640)
			if err := os.WriteFile(cache, bytes, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return fixture
}

// MyGo 1.0 advances the clock by 16 ms for each Frame, and Advance
// adds a final Frame. Stop at 112 ms; the next Frame crosses 120 ms.
func advanceBeforeCanvasPromotion(tester *ui.Tester) {
	const frame = 16 * time.Millisecond
	for elapsed := frame; elapsed < canvasPromotionDelay; elapsed += frame {
		tester.Frame()
	}
}

func assertNoCanvasPromotionDemand(t *testing.T, desktop *Desktop) {
	t.Helper()
	desktop.preview.mu.Lock()
	defer desktop.preview.mu.Unlock()
	if desktop.preview.canvasPosters.promotion.id != 0 {
		t.Fatal("an unsettled or low-tier projection admitted an upgrade")
	}
}

func awaitCanvasPromotionStaged(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		drainQueuedUpdates(dispatcher)
		if selectedCanvasPromotion(desktop).pending != nil {
			return
		}
	}
	t.Fatal("real decoded cache result did not stage before the next Draw")
}

func awaitCanvasPromotionOutcome(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, promoted bool) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		drainQueuedUpdates(dispatcher)
		tester.Frame()
		desktop.preview.mu.Lock()
		batch := desktop.preview.canvasPosters
		settled := !batch.activePromotion && (batch.promotion.id == 0 || batch.promotionDone)
		desktop.preview.mu.Unlock()
		if settled && (selectedCanvasPromotion(desktop).bitmap != nil) == promoted {
			return
		}
	}
	t.Fatal("promotion result did not settle")
}

func assertCanvasPromotionPixels(t *testing.T, tester *ui.Tester, fixture nativeArrangeFixture, promoted bool) {
	t.Helper()
	card := canvasPointerCard(t, tester, fixture, "poster.png", true)
	scale := float64(tester.Image().Bounds().Dx()) / 1100
	card.X, card.Y = float32(float64(card.X)*scale), float32(float64(card.Y)*scale)
	card.W, card.H = float32(float64(card.W)*scale), float32(float64(card.H)*scale)
	img := tester.Image()
	// The accessible card lookup above retains the filename. Sample low
	// inside that same card to catch an opaque caption over the image.
	for _, y := range []float32{card.Y + card.H/3, card.Y + card.H - 6*float32(scale)} {
		left := img.RGBAAt(int(card.X+card.W/4), int(y))
		right := img.RGBAAt(int(card.X+card.W*3/4), int(y))
		if promoted {
			if left.R < 180 || left.G > 80 || left.B < 150 || right.R < 180 || right.G < 65 || right.B > 85 {
				t.Fatalf("Canvas did not paint both promoted regions at y=%g: %v %v", y, left, right)
			}
		} else if left.G < 205 || left.R > 90 || left.B > 90 {
			t.Fatalf("Canvas lost its baseline preview at y=%g: %v %v", y, left, right)
		}
	}
}

func selectedCanvasPromotion(d *Desktop) canvasPosterPromotion {
	if upgrade := d.canvasPosterPromotions[canvasPosterKey{id: d.selectedID}]; upgrade != nil {
		return *upgrade
	}
	return canvasPosterPromotion{}
}

func TestNativeCanvasPromotesUnselectedVisibleCards(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined cached previews require Linux or Windows")
	}
	fixture := seedCanvasPromotionFixture(t, true)
	desktop, dispatch, tester := openNativeArrangeJourney(t, fixture.path, 1100, 720)
	awaitCanvasPosters(t, desktop, dispatch, tester, 2, 2)
	tester.SetScale(2)
	advanceBeforeCanvasPromotion(tester)
	assertNoCanvasPromotionDemand(t, desktop)
	tester.Frame()
	awaitRepositoryPhase(t, dispatch, func() bool {
		for _, id := range fixture.ids {
			entry := desktop.canvasPosterPromotions[canvasPosterKey{id: id}]
			if entry == nil || entry.loadedTier != 640 {
				return true
			}
		}
		return false
	}, tester.Frame, "unselected Canvas tiers")
	if desktop.selectedID != 0 {
		t.Fatal("preview promotion selected a card")
	}
	for _, name := range []string{"poster.png", "second.png"} {
		card := canvasPointerCard(t, tester, fixture, name, false)
		pixels := tester.Image()
		scale := float32(pixels.Bounds().Dx()) / 1100
		left := pixels.RGBAAt(int((card.X+card.W/4)*scale), int((card.Y+card.H/3)*scale))
		right := pixels.RGBAAt(int((card.X+card.W*3/4)*scale), int((card.Y+card.H/3)*scale))
		if left.R < 180 || left.G > 80 || left.B < 150 || right.R < 180 || right.G < 65 || right.B > 85 {
			t.Fatalf("unselected card %s retained low-tier pixels: %v / %v", name, left, right)
		}
	}
}

func TestNativeCanvasPromotesEligibleCardBeyondBaseSlotLimit(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined cached previews require Linux or Windows")
	}
	var input chronolayout.Input
	for i := range canvasPosterLimit {
		input.Nodes = append(input.Nodes, chronolayout.Node{ID: fmt.Sprintf("base-%02d", i), Width: 120, Height: 80})
	}
	input.Nodes = append(input.Nodes, chronolayout.Node{ID: "poster", Width: 120, Height: 80})
	fixture := seedNativeArrangeFixture(t, "Canvas promotion skips small cards", input, nativeArrangeFixtureOptions{})
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	rows, err := repo.ListImages()
	if err != nil || len(rows) != canvasPosterLimit+1 {
		t.Fatalf("load fixture rows: %d, %v", len(rows), err)
	}
	target := rows[len(rows)-1]
	id := target.ID
	if _, err := repo.DB.Exec("UPDATE images SET width = 1600, height = 800 WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	x, y, width, height := 720.0, 285.0, 360.0, 180.0
	api := &service.ImageService{}
	if err := api.SetGeometry(fixture.path, []service.GeometryUpdate{{ImageID: id, X: &x, Y: &y, W: &width, H: &height}}); err != nil {
		t.Fatal(err)
	}
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := api.SetViewport(fixture.path, service.Viewport{Y: 90, Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		seedPreviewCache(t, fixture.path, row, canvasPosterTier)
	}
	seedHigherCanvasPoster(t, fixture.path, id, 640, promotedCanvasFixture)
	desktop, dispatch, tester := openNativeArrangeJourney(t, fixture.path, 1200, 930)
	desktop.runOnUI(func() { desktop.selectCanvasAssetOnUI(0) })
	tester.Frame()
	key := canvasPosterKey{id: id}
	keys := desktop.canvasPosterDemand.canvasKeys
	if len(keys) != canvasPosterLimit+1 || keys[canvasPosterLimit] != key || desktop.selectedID != 0 {
		t.Fatalf("fixture must put the only eligible card %d after %d visible base slots, without selection: %v (selected %d)", id, canvasPosterLimit, keys, desktop.selectedID)
	}
	awaitCanvasPosters(t, desktop, dispatch, tester, len(keys), len(keys))
	tester.Advance(canvasPromotionDelay)
	awaitRepositoryPhase(t, dispatch, func() bool {
		entry := desktop.canvasPosterPromotions[key]
		return entry == nil || entry.loadedTier != 640
	}, tester.Frame, "eligible Canvas poster after the base slot limit")
	if desktop.selectedID != 0 || len(desktop.canvasPosterPromotions) != 1 {
		t.Fatalf("promotion changed selection or spent more than one detail slot: %d, %d",
			desktop.selectedID, len(desktop.canvasPosterPromotions))
	}
	card := canvasPointerCard(t, tester, fixture, filepath.Base(target.FilePath), false)
	pixels := tester.Image()
	left := pixels.RGBAAt(int(card.X+card.W/4), int(card.Y+card.H/3))
	right := pixels.RGBAAt(int(card.X+card.W*3/4), int(card.Y+card.H/3))
	if left.R < 180 || left.G > 80 || left.B < 150 || right.R < 180 || right.G < 65 || right.B > 85 {
		t.Fatalf("eligible card retained low-tier pixels: %v / %v", left, right)
	}
}

func TestCanvasPromotionBudgetKeepsEligibleSelectionFirst(t *testing.T) {
	var boxes []displayedCanvasBox
	var keys []canvasPosterKey
	for i := range canvasPosterLimit + 3 {
		id := int64(i + 1)
		box := displayedCanvasBox{item: service.ImageInfo{ID: id, FilePath: "still.png", Width: 1600, Height: 800},
			bounds: ui.Rect{W: 400, H: 200}}
		switch i {
		case 0:
			box.item.FilePath = "video.mp4"
		case 1:
			box.bounds.W, box.bounds.H = 120, 60
		}
		boxes = append(boxes, box)
		keys = append(keys, posterKey(box.item))
	}
	selected := keys[len(keys)-1]
	got := projectedCanvasPosters(boxes, keys, selected.id, service.Viewport{Zoom: 1}, ui.Rect{W: 1200, H: 920}, 1, "edit")
	if len(got) != canvasPosterLimit || got[0].key != selected {
		t.Fatalf("detail budget and selected priority: got %d projections, want %d with %v first: %+v", len(got), canvasPosterLimit, selected, got)
	}
	for i, projection := range got[1:] {
		if projection.key != keys[i+2] || projection.tier != 640 {
			t.Fatalf("detail slot %d: got %+v, want %v at tier 640", i+1, projection, keys[i+2])
		}
	}
}
