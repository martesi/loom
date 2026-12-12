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
	projection canvasPosterProjection
	since      time.Time
	bitmap     *ui.Bitmap
	loadedTier int
	pending    *image.RGBA
	completed  bool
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

// Include only in-frame baseline demand, with the focused card first when
// present. All other entries use the same Wails tier calculation.
func projectedCanvasPosters(boxes []displayedCanvasBox, keys []canvasPosterKey, selected int64, viewport service.Viewport, host ui.Rect, scale float32, mode string) []canvasPosterProjection {
	// Spend the bounded detail slots only on visible cards that need a
	// higher tier. The selected card takes the first slot when eligible.
	result := make([]canvasPosterProjection, 0, min(len(keys), canvasPosterLimit))
	var focused canvasPosterProjection
	for _, box := range boxes {
		key := posterKey(box.item)
		if key.isVideo || (len(result) == canvasPosterLimit && key.id != selected) {
			continue
		}
		tier := canvasWailsPreviewTier(box.bounds, box.item.Width, box.item.Height, scale)
		if tier <= canvasPosterTier || !slices.Contains(keys, key) {
			continue
		}
		projection := canvasPosterProjection{key: key, tier: tier, viewport: viewport, card: box.bounds, host: host, scale: scale, mode: mode}
		if key.id == selected {
			focused = projection
		} else if !slices.ContainsFunc(result, func(q canvasPosterProjection) bool { return q.key == key }) {
			result = append(result, projection)
		}
	}
	if focused.key.id != 0 {
		return slices.Insert(result[:min(len(result), canvasPosterLimit-1)], 0, focused)
	}
	return result
}

func (d *Desktop) canvasPosterPromotionCurrentOnUI(projection canvasPosterProjection) bool {
	return projection.key.id > 0 && d.workspace != nil &&
		d.workspace.Viewport == projection.viewport && d.workspace.Mode == projection.mode &&
		!d.canvasPointer.pan && d.canvasPointer.move == nil && d.canvasPointer.resize == nil &&
		d.assetLifecycleReadyOnUI() && !d.paletteRescanPending &&
		!d.competingTrashModalOnUI() && d.trashConfirmation == nil
}

func (d *Desktop) requestCanvasPosterPromotionOnUI(projection canvasPosterProjection) {
	if projection == d.canvasPosterRequest {
		return
	}
	d.canvasPosterRequest = projection
	if d.preview != nil {
		d.deferUIEffect(d.preview.setCanvasPosterPromotion(d.posterSource, projection.key, projection.tier))
	}
}

func (d *Desktop) resetCanvasPosterPromotionOnUI(keepBitmap bool) {
	if keepBitmap {
		for _, upgrade := range d.canvasPosterPromotions {
			upgrade.reset()
		}
	} else {
		d.canvasPosterPromotions = nil
	}
	d.requestCanvasPosterPromotionOnUI(canvasPosterProjection{})
}

func (up *canvasPosterPromotion) reset() {
	up.projection, up.since, up.paintedAt = canvasPosterProjection{}, time.Time{}, time.Time{}
	up.pending, up.completed = nil, false
}

// Draw supplies the actual projected geometry and backing scale. Keep
// one request in flight and advance to the next card on completion.
func (d *Desktop) observeCanvasPosterPromotionOnUI(p *ui.Painter, keys []canvasPosterKey, projections []canvasPosterProjection) {
	// Keep a prior visible rendition only if it does not take a slot
	// from an eligible projection. A gesture temporarily has no demand.
	spare := canvasPosterLimit - len(projections)
	for key, upgrade := range d.canvasPosterPromotions {
		if !slices.Contains(keys, key) {
			delete(d.canvasPosterPromotions, key)
			continue
		}
		if slices.ContainsFunc(projections, func(q canvasPosterProjection) bool { return q.key == key }) {
			continue
		}
		if spare == 0 {
			delete(d.canvasPosterPromotions, key)
			continue
		}
		spare--
		upgrade.reset()
	}

	var next canvasPosterProjection
	for _, projection := range projections {
		if !d.canvasPosterPromotionCurrentOnUI(projection) || d.preview == nil {
			continue
		}
		if d.canvasPosterPromotions == nil {
			d.canvasPosterPromotions = make(map[canvasPosterKey]*canvasPosterPromotion, canvasPosterLimit)
		}
		upgrade := d.canvasPosterPromotions[projection.key]
		if upgrade == nil {
			upgrade = &canvasPosterPromotion{}
			d.canvasPosterPromotions[projection.key] = upgrade
		}
		if upgrade.projection != projection {
			upgrade.reset()
			upgrade.projection, upgrade.since = projection, p.Now()
		}
		if remaining := canvasPromotionDelay - p.Now().Sub(upgrade.since); remaining > 0 {
			p.After(remaining)
			continue
		}
		if d.canvasPosterBitmaps[projection.key] == nil {
			continue
		}
		if upgrade.pending != nil {
			upgrade.bitmap, upgrade.loadedTier = ui.NewBitmap(upgrade.pending), projection.tier
			upgrade.pending = nil
		}
		if next.key.id == 0 && !upgrade.completed && upgrade.loadedTier != projection.tier {
			next = projection
		}
		// Keep the lower successful tier visible through a higher-tier miss.
		if upgrade.bitmap != nil {
			upgrade.paintedAt = p.Now()
		}
	}
	d.requestCanvasPosterPromotionOnUI(next)
}

func (d *Desktop) canvasPosterForDraw(p *ui.Painter, canvas *service.CanvasData, projection canvasPosterProjection) *ui.Bitmap {
	var bitmap *ui.Bitmap
	d.runOnUI(func() {
		scope := posterScope{canvas: canvas}
		upgrade := d.canvasPosterPromotions[projection.key]
		if scope != d.posterSource || !d.posterScopeCurrentOnUI(scope) || upgrade == nil || upgrade.bitmap == nil ||
			projection != upgrade.projection || projection.scale != p.Scale() || !d.canvasPosterPromotionCurrentOnUI(projection) {
			return
		}
		now := p.Now()
		if remaining := canvasPromotionDelay - now.Sub(upgrade.since); remaining > 0 {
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
