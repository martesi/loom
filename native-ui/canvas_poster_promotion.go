package nativeui

import (
	"image"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const canvasPromotionDelay = 120 * time.Millisecond

type canvasPosterProjection struct {
	key      canvasPosterKey
	tier     int
	viewport service.Viewport
	card     ui.Rect
	host     ui.Rect
	scale    float32
	mode     string
}

type canvasPosterPromotion struct {
	key        canvasPosterKey
	projection canvasPosterProjection
	since      time.Time
	bitmap     *ui.Bitmap
	loadedTier int
	pending    *image.RGBA
	paintedAt  time.Time
}

// The projected rect already includes camera zoom. Use Wails' object-cover
// width, backing scale and source width cap.
func canvasWailsPreviewTier(card ui.Rect, sourceWidth, sourceHeight int, scale float32) int {
	if !finiteCanvasBound(card.W) || !finiteCanvasBound(card.H) || !finiteCanvasBound(scale) ||
		card.W <= 0 || card.H <= 0 || scale <= 0 || sourceWidth <= 0 || sourceHeight <= 0 {
		return canvasPosterTier
	}
	width, height := float64(sourceWidth), float64(sourceHeight)
	required := min(max(float64(card.W), float64(card.H)*width/height)*float64(scale), width)
	switch {
	case required <= 320:
		return canvasPosterTier
	case required <= 640:
		return 640
	case required <= 1280:
		return 1280
	default:
		return 2048
	}
}

func projectedCanvasPoster(boxes []displayedCanvasBox, keys []canvasPosterKey, selected int64, viewport service.Viewport, host ui.Rect, scale float32) canvasPosterProjection {
	key := canvasPosterKey{id: selected}
	if selected <= 0 || !slices.Contains(keys, key) {
		return canvasPosterProjection{}
	}
	for _, box := range boxes {
		if box.item.ID == selected {
			tier := canvasWailsPreviewTier(box.bounds, box.item.Width, box.item.Height, scale)
			if tier > canvasPosterTier {
				return canvasPosterProjection{key: key, tier: tier, viewport: viewport, card: box.bounds, host: host, scale: scale}
			}
			break
		}
	}
	return canvasPosterProjection{}
}

func (d *Desktop) canvasPosterPromotionCurrentOnUI(projection canvasPosterProjection) bool {
	return projection.key.id > 0 && projection.key.id == d.selectedID && d.workspace != nil &&
		d.workspace.Viewport == projection.viewport && d.workspace.Mode == projection.mode &&
		!d.canvasPointer.pan && d.canvasPointer.move == nil && d.canvasPointer.resize == nil &&
		d.assetLifecycleReadyOnUI() && !d.paletteRescanPending &&
		!d.competingTrashModalOnUI() && d.trashConfirmation == nil
}

func (d *Desktop) resetCanvasPosterPromotionOnUI(keepBitmap bool) {
	upgrade := &d.canvasPosterPromotion
	if upgrade.projection.key.id == 0 && (keepBitmap || upgrade.key.id == 0) {
		return
	}
	upgrade.projection, upgrade.since, upgrade.paintedAt = canvasPosterProjection{}, time.Time{}, time.Time{}
	upgrade.pending = nil
	if !keepBitmap {
		upgrade.key, upgrade.bitmap, upgrade.loadedTier = canvasPosterKey{}, nil, 0
	}
	if d.preview != nil {
		d.deferUIEffect(d.preview.setCanvasPosterPromotion(d.posterSource, canvasPosterKey{}, 0))
	}
}

// Called by Draw after the real host projection. MyGo's frame clock gives one
// repaint at the stability deadline; there is no background retry timer.
func (d *Desktop) observeCanvasPosterPromotionOnUI(p *ui.Painter, scope posterScope, keys []canvasPosterKey, projection canvasPosterProjection) {
	key := canvasPosterKey{id: d.selectedID}
	upgrade := &d.canvasPosterPromotion
	if !slices.Contains(keys, key) {
		d.resetCanvasPosterPromotionOnUI(false)
		return
	}
	if upgrade.key != key {
		d.resetCanvasPosterPromotionOnUI(false)
		upgrade.key = key
	}
	if !d.canvasPosterPromotionCurrentOnUI(projection) {
		d.resetCanvasPosterPromotionOnUI(true)
		return
	}
	if d.preview == nil {
		return
	}
	if upgrade.projection != projection {
		d.resetCanvasPosterPromotionOnUI(true)
		upgrade.projection, upgrade.since = projection, p.Now()
	}
	if remaining := canvasPromotionDelay - p.Now().Sub(upgrade.since); remaining > 0 {
		p.After(remaining)
		return
	}
	// Never replace an empty card. The real baseline completion repaints and
	// can admit this already settled upgrade on the next frame.
	if d.canvasPosterBitmaps[key] == nil {
		return
	}
	if upgrade.pending != nil {
		upgrade.bitmap, upgrade.loadedTier = ui.NewBitmap(upgrade.pending), projection.tier
		upgrade.pending = nil
	}
	if upgrade.loadedTier != projection.tier {
		d.deferUIEffect(d.preview.setCanvasPosterPromotion(scope, key, projection.tier))
	}
	// Keep the last accepted rendition on a higher-tier miss, as Wails does.
	if upgrade.bitmap != nil {
		upgrade.paintedAt = p.Now()
	}
}

func (d *Desktop) canvasPosterForDraw(p *ui.Painter, canvas *service.CanvasData, projection canvasPosterProjection) *ui.Bitmap {
	var bitmap *ui.Bitmap
	d.runOnUI(func() {
		scope := posterScope{canvas: canvas}
		upgrade := d.canvasPosterPromotion
		if scope != d.posterSource || !d.posterScopeCurrentOnUI(scope) || upgrade.bitmap == nil ||
			projection != upgrade.projection || projection.scale != p.Scale() || !d.canvasPosterPromotionCurrentOnUI(projection) {
			return
		}
		now := p.Now()
		if remaining := canvasPromotionDelay - now.Sub(upgrade.since); remaining > 0 {
			// MyGo can repaint only the Draw callbacks that requested the
			// deadline. The selected child must repaint as well as the host.
			p.After(remaining)
		} else if upgrade.paintedAt == now {
			bitmap = upgrade.bitmap
		}
	})
	return bitmap
}

func (p *desktopPreview) setCanvasPosterPromotion(scope posterScope, key canvasPosterKey, tier int) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	batch := &p.canvasPosters
	if p.closed || batch.scope != scope || batch.promotion == key && batch.promotionTier == tier ||
		(key.id > 0 && (scope.canvas == nil || !batch.done[key] || !slices.Contains(batch.keys, key))) {
		return nil
	}
	var cancel func()
	if batch.activePromotion {
		cancel = batch.cancel
	}
	batch.promotion, batch.promotionTier, batch.promotionDone = key, tier, false
	batch.promotionVersion++
	return func() {
		if cancel != nil {
			cancel()
		}
		p.signal()
	}
}
