package nativeui

import (
	"context"
	"image"
	"image/jpeg"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestCanvasDetailNoticeOnlyForTerminalDegradation(t *testing.T) {
	work := canvasPosterWork{promotion: 1, tier: 2048, crop: canvasPosterCrop{
		source: image.Pt(6000, 4000), pixels: image.Rect(1000, 1000, 2200, 1700), output: image.Pt(1200, 700),
	}}
	low := image.NewRGBA(image.Rect(0, 0, 160, 100))
	// A sufficiently dense verified alternate is not a quality failure.
	enough := &image.RGBA{Rect: image.Rect(0, 0, 6000, 4000)}
	if got := canvasPromotionDetailCompletion(work, service.PreviewResult{Outcome: service.PreviewReady}, low, false, true); got != canvasDetailFailed {
		t.Fatalf("degraded crop was not detected: %v", got)
	}
	if got := canvasPromotionDetailCompletion(work, service.PreviewResult{Outcome: service.PreviewReady}, enough, false, true); got != canvasDetailReady {
		t.Fatalf("sufficient alternate was treated as failure: %v", got)
	}
	for _, result := range []service.PreviewResult{
		{Outcome: service.PreviewBusy}, {Outcome: service.PreviewCanceled}, {Outcome: service.PreviewFailed, CleanupFailed: true},
	} {
		if got := canvasPromotionDetailCompletion(work, result, nil, false, true); got != canvasDetailNone {
			t.Fatalf("transient/canceled/cleanup result became detail toast: %v", result)
		}
	}
	work.promotion = 0
	if got := canvasPromotionDetailCompletion(work, service.PreviewResult{Outcome: service.PreviewFailed}, nil, false, true); got != canvasDetailNone {
		t.Fatal("passive poster became a detail toast")
	}
}

func TestNativeZoomDetailFailureKeepsOlderPreviewAndShowsOneNotice(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined previews require Linux or Windows")
	}
	fixture := seedCanvasPromotionFixture(t, false)
	id := fixture.ids["poster.png"]
	old := filepath.Join(fixture.path, "poster.png")
	name := "synthetic-private-name.jpg"
	path := filepath.Join(fixture.path, name)
	source := image.Pt(8200, 4000) // Exceeds both portable and optional native decoder bounds.
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encErr := jpeg.Encode(file, image.NewGray(image.Rectangle{Max: source}), nil)
	if err := file.Close(); encErr != nil || err != nil {
		t.Fatalf("synthetic JPEG: %v / %v", encErr, err)
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec("UPDATE images SET file_path=? WHERE id=?", path, id); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec("UPDATE images SET width=?, height=? WHERE id=?", source.X, source.Y, id); err != nil {
		t.Fatal(err)
	}
	row, err := repo.GetImageByID(id)
	if err != nil {
		t.Fatal(err)
	}
	seedPreviewCache(t, fixture.path, row, canvasPosterTier)
	repo.Close()
	x, y, w, h := 10.0, 10.0, float64(source.X+2), float64(source.Y+2)
	api := &service.ImageService{}
	if err := api.SetGeometry(fixture.path, []service.GeometryUpdate{{ImageID: id, X: &x, Y: &y, W: &w, H: &h}}); err != nil {
		t.Fatal(err)
	}
	if err := api.SetViewport(fixture.path, service.Viewport{Zoom: .1}); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(nil)
	q := newQueuedDispatcher()
	d.attachDispatcher(q)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	key := canvasPosterKey{id: id}
	// Crop decode remains real. The lower-tier branch can only see the
	// existing cache, regardless of local optional FFmpeg availability.
	d.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, req service.PreviewRequest) (service.PreviewResult, error) {
		lookup := req
		if req.ImageID == id {
			lookup.Tier = canvasPosterTier
		}
		got, err := session.Lookup(ctx, lookup)
		got.Tier = req.Tier
		return got, err
	}
	logged := &lightboxNoticeTestLog{}
	restoreLog := log.Writer()
	log.SetOutput(logged)
	defer log.SetOutput(restoreLog)
	d.openRepository(fixture.path)
	awaitDesktopLoad(t, d, q)
	v := ui.NewTester(d.View, 1000, 700)
	v.Frame()
	if err := openCanvasInJourney(v); err != nil {
		t.Fatal(err)
	}
	awaitRepositoryPhase(t, q, func() bool { return d.canvasPosterBitmaps[key] == nil }, v.Frame, "retained Canvas preview")
	baseline := d.canvasPosterBitmaps[key]
	if v.HasText(canvasDetailNoticeTitle) {
		t.Fatal("passive overview showed a notice")
	}
	d.runOnUI(func() { d.changeCameraOnUI(service.Viewport{X: -700, Y: -450, Zoom: 1}) })
	v.Frame()
	v.Advance(canvasPromotionDelay)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(7 * time.Second)
	for !v.HasText(canvasDetailNoticeTitle) {
		select {
		case update := <-q.updates:
			update()
			v.Frame()
		case <-tick.C:
			v.Frame()
		case <-deadline:
			t.Fatalf("zoom detail notice did not appear: staged=%t eligible=%t, traces=%s",
				d.canvasDetailNotice.key.id != 0, d.visibleCanvasDetailNoticeOnUI().reason != "", logged.String())
		}
	}
	if !v.HasText(canvasDetailNoticeReason) || d.canvasPosterBitmaps[key] != baseline || len(d.canvasPosterPromotions[key].tiles) > 0 {
		t.Fatalf("degraded notice or old pixels missing: %v", v.Texts())
	}
	notice, ok := v.AccessByRole(ui.RoleAlert, canvasDetailNoticeTitle)
	if !ok || strings.Contains(notice.Description, name) || strings.Contains(notice.Description, fixture.path) {
		t.Fatalf("detail notice exposed a filename or path: %+v", notice)
	}
	if !strings.Contains(logged.String(), "fallback=true") {
		t.Fatal("developer fallback trace disappeared")
	}
	if err := v.Click("Dismiss notification"); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	if v.HasText(canvasDetailNoticeTitle) || d.canvasPosterBitmaps[key] != baseline {
		t.Fatal("dismissal repeated the notice or discarded the baseline")
	}
}

func TestCanvasDetailNoticeFencesNavigationAndRecovery(t *testing.T) {
	viewport := service.Viewport{Zoom: 2}
	d := &Desktop{workspace: &WorkspaceData{Viewport: viewport}}
	plan := canvasPosterProjection{key: canvasPosterKey{id: 3}, viewport: viewport}
	d.canvasDetailZoom = canvasDetailZoom{workspace: d.workspace, viewport: viewport}
	d.applyPaintedCanvasDetailOnUI(plan, canvasDetailFailed)
	if d.canvasDetailNotice != plan {
		t.Fatal("eligible completion failed to stage the notice")
	}
	d.applyPaintedCanvasDetailOnUI(plan, canvasDetailReady)
	if d.canvasDetailNotice != (canvasPosterProjection{}) {
		t.Fatal("recovered detail did not clear the notice")
	}
	d.applyPaintedCanvasDetailOnUI(plan, canvasDetailFailed)
	if d.canvasDetailNotice != (canvasPosterProjection{}) {
		t.Fatal("same zoom gesture re-announced after recovery")
	}
	d.canvasDetailZoom.notified = false
	d.workspace = &WorkspaceData{Viewport: viewport} // New repository, same viewport.
	d.applyPaintedCanvasDetailOnUI(plan, canvasDetailFailed)
	if d.canvasDetailNotice != (canvasPosterProjection{}) {
		t.Fatal("old repository re-announced after navigation")
	}
}
