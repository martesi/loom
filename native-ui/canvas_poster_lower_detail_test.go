package nativeui

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
	vpxwebp "github.com/gen2brain/vpx/webp"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeCanvasKeepsCached320For250BackingPixels(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined previews require Linux or Windows")
	}
	fixture := seedCanvasPromotionFixture(t, false)
	id := fixture.ids["poster.png"]
	x, y, w, h := 180.0, 90.0, 252.0, 127.0 // 250x125 after the Canvas inset.
	if err := (&service.ImageService{}).SetGeometry(fixture.path, []service.GeometryUpdate{{ImageID: id, X: &x, Y: &y, W: &w, H: &h}}); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if closeErr := repo.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	var webp bytes.Buffer
	if err := vpxwebp.Encode(&webp, image.NewGray(image.Rect(0, 0, 320, 160)), vpxwebp.EncodeOptions{Quality: 80, Threads: 1}); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == id {
			seedPreviewCacheBytes(t, fixture.path, row, 320, webp.Bytes())
		}
	}
	d, q, v := openNativeArrangeJourney(t, fixture.path, 1100, 720)
	if card := canvasPointerCard(t, v, fixture, "poster.png", false); card.W != 252 || card.H != 127 {
		t.Fatalf("mounted card to test width = %v", card)
	}
	awaitCanvasPosters(t, d, q, v, 2, 2)
	v.Advance(canvasPromotionDelay)
	key := canvasPosterKey{id: id}
	bitmap := d.canvasPosterBitmaps[key]
	if p := d.canvasPosterPromotions[key]; p != nil && p.projection.tier == 320 {
		awaitRepositoryPhase(t, q, func() bool { return p.bitmap == nil }, v.Frame, "320-tier raster")
		bitmap = p.bitmap
	}
	if got, _ := bitmap.Size(); got < 250 {
		t.Fatalf("250 physical pixels render a %d-wide bitmap despite the available 320 rendition", got)
	}
	if normal := d.retainedPosters[key].detail; normal == nil || normal == bitmap {
		t.Fatal("transient 320 detail replaced the repository-lifetime poster")
	} else if w, h := normal.Size(); max(w, h) > canvasPosterMaxSide {
		t.Fatalf("repository-lifetime detail grew to %dx%d", w, h)
	}
	host := committedCanvasBounds(t, v)
	pan := func(dx float32) {
		from := ui.Point{X: host.X + host.W/2, Y: host.Y + host.H/2}
		to := ui.Point{X: from.X + dx, Y: from.Y}
		v.PressButton(from, 2, 1)
		v.MoveTo(to)
		v.ReleaseButton(to, 2)
		v.Frame()
	}
	pan(31)
	pan(-30)
	v.Advance(canvasPromotionDelay)
	if p := d.canvasPosterPromotions[key]; p == nil || p.bitmap != bitmap {
		t.Fatal("quick pans did not reuse the settled 320 detail")
	}
	pan(-487)
	if d.canvasPosterPromotions[key] != nil || d.canvasPosterBitmaps[key] != nil {
		t.Fatal("offscreen 320 promotion or visible baseline remained resident")
	}
}

func TestCanvasSmallPromotionsLeaveDenseOverviewAndHigherTiersFirst(t *testing.T) {
	low := displayedCanvasBox{item: service.ImageInfo{ID: 1, FilePath: "small.png", Width: 1600, Height: 800}, bounds: ui.Rect{W: 252, H: 127}}
	high := displayedCanvasBox{item: service.ImageInfo{ID: 2, FilePath: "large.png", Width: 1600, Height: 800}, bounds: ui.Rect{W: 402, H: 202}}
	host := ui.Rect{W: 640, H: 480}
	boxes := []displayedCanvasBox{low, high}
	keys := []canvasPosterKey{posterKey(low.item), posterKey(high.item)}
	project := func() []canvasPosterProjection {
		return projectedCanvasPosters(boxes, keys, low.item.ID, service.Viewport{Zoom: 1}, host, 1, "edit")
	}
	if got := project(); len(got) != 2 || got[0].key != keys[1] || got[1].key != keys[0] {
		t.Fatalf("small selected card should follow high detail queue: %+v", got)
	}
	for len(keys) <= canvasPosterLimit {
		keys = append(keys, canvasPosterKey{id: int64(len(keys) + 1)})
	}
	if got := project(); len(got) != 1 || got[0].key != keys[1] {
		t.Fatalf("dense overview should only add existing high-detail work: %+v", got)
	}
}
