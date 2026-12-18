package nativeui

import (
	"image"
	"math"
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
	crop     canvasPosterCrop
}

type canvasPosterPromotion struct {
	projection    canvasPosterProjection
	since         time.Time
	bitmap        *ui.Bitmap
	loadedTier    int
	pending       *image.RGBA
	tiles         []canvasPosterTilePaint
	pendingTiles  []canvasPosterTileRaster
	pendingDetail canvasDetailCompletion
	completed     bool
	paintedAt     time.Time
}

// Match the upload's long-edge limit. The projected rect already includes
// zoom; object-cover can require more source pixels than the visible rect.
func canvasPreviewTier(card ui.Rect, sourceWidth, sourceHeight int, scale float32) int {
	switch required := canvasPreviewSampleLongEdge(card, sourceWidth, sourceHeight, scale); {
	case required <= canvasPosterTier:
		return canvasPosterTier
	case required <= 640:
		return 640
	case required <= 1280:
		return 1280
	default:
		return 2048
	}
}

func canvasPreviewSampleLongEdge(card ui.Rect, sourceWidth, sourceHeight int, scale float32) float64 {
	if !finiteCanvasBound(card.W) || !finiteCanvasBound(card.H) || !finiteCanvasBound(scale) ||
		card.W <= 0 || card.H <= 0 || scale <= 0 || sourceWidth <= 0 || sourceHeight <= 0 {
		return 0
	}
	width, height := float64(sourceWidth), float64(sourceHeight)
	long := max(width, height)
	return min(max(float64(card.W)*(long/width), float64(card.H)*(long/height))*float64(scale), long)
}

// Include only in-frame baseline demand, with the focused card first when
// present. All other entries use the same tier calculation.
func projectedCanvasPosters(boxes []displayedCanvasBox, keys []canvasPosterKey, selected int64, viewport service.Viewport, host ui.Rect, scale float32, mode string) []canvasPosterProjection {
	// Spend the bounded detail slots only on visible cards that need a
	// higher tier. The selected card takes the first slot when eligible.
	result := make([]canvasPosterProjection, 0, min(len(keys), canvasPosterLimit))
	var focused canvasPosterProjection
	var low []canvasPosterProjection
	var focusedLow canvasPosterProjection
	visible := make(map[canvasPosterKey]bool, len(keys))
	for _, key := range keys {
		visible[key] = true
	}
	for _, box := range boxes {
		key := posterKey(box.item)
		if key.isVideo || (len(result) == canvasPosterLimit && key.id != selected) {
			continue
		}
		if !visible[key] {
			continue
		}
		tier := canvasPreviewTier(box.bounds, box.item.Width, box.item.Height, scale)
		projection := canvasPosterProjection{key: key, tier: tier, viewport: viewport, card: box.bounds, host: host, scale: scale, mode: mode}
		if tier == canvasPosterTier {
			// Leave dense overview demand alone. In sparse views fill spare
			// promotion slots only after the tiers that need more detail.
			inner := ui.Rect{W: max(1, box.bounds.W-2), H: max(1, box.bounds.H-2)}
			if len(keys) <= canvasPosterLimit && canvasPreviewSampleLongEdge(inner, box.item.Width, box.item.Height, scale) > canvasPosterMaxSide {
				if key.id == selected {
					focusedLow = projection
				} else if !slices.ContainsFunc(low, func(q canvasPosterProjection) bool { return q.key == key }) {
					low = append(low, projection)
				}
			}
			continue
		}
		projection.crop, _ = canvasPosterCropForView(box.bounds, host, image.Pt(box.item.Width, box.item.Height), scale)
		if key.id == selected {
			focused = projection
		} else if !slices.ContainsFunc(result, func(q canvasPosterProjection) bool { return q.key == key }) {
			result = append(result, projection)
		}
	}
	if focused.key.id != 0 {
		result = slices.Insert(result[:min(len(result), canvasPosterLimit-1)], 0, focused)
	}
	// Bound retained upper detail by actual backing pixels. Overlapping
	// cards outside this budget still use the whole-card tier.
	budget := (math.Ceil(float64(host.W)*float64(scale)) + 2) * (math.Ceil(float64(host.H)*float64(scale)) + 2)
	for i := range result {
		crop := &result[i].crop
		if cost := float64(crop.output.X) * float64(crop.output.Y); cost <= budget {
			budget -= cost
		} else {
			*crop = canvasPosterCrop{}
		}
	}
	if focusedLow.key.id != 0 && len(result) < canvasPosterLimit {
		result = append(result, focusedLow)
	}
	return append(result, low[:min(len(low), canvasPosterLimit-len(result))]...)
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
		d.deferUIEffect(d.preview.setCanvasPosterPromotion(d.posterSource, projection.key, projection.tier, projection.crop))
	}
}

func (d *Desktop) resetCanvasPosterPromotionOnUI(keepBitmap bool) {
	d.resetCanvasDetailNoticeOnUI()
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
	up.tiles, up.pendingTiles, up.pendingDetail = nil, nil, canvasDetailNone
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
		if spare == 0 || !d.canvasPointer.pan && (upgrade.loadedTier == canvasPosterTier || upgrade.projection.tier == canvasPosterTier) {
			delete(d.canvasPosterPromotions, key)
			continue
		}
		spare--
		upgrade.reset()
	}

	var next canvasPosterProjection
	waitForHigher := false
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
		now := p.Now()
		if upgrade.projection != projection {
			upgrade.reset()
			upgrade.projection, upgrade.since = projection, now
		}
		// Settle replacement requests, not a bitmap already accepted for
		// this card. Keep its pixels visible until new detail arrives.
		upgrade.paintedAt = now
		need := !upgrade.completed && (upgrade.loadedTier != projection.tier || projection.crop != (canvasPosterCrop{}))
		if projection.tier > canvasPosterTier && need {
			waitForHigher = true
		}
		if remaining := canvasPromotionDelay - now.Sub(upgrade.since); remaining > 0 {
			p.RepaintAfter(remaining)
			continue
		}
		baseline := d.canvasPosterBitmaps[projection.key]
		if baseline == nil {
			continue
		}
		d.applyPaintedCanvasDetailOnUI(projection, upgrade.pendingDetail)
		upgrade.pendingDetail = canvasDetailNone
		if len(upgrade.pendingTiles) != 0 {
			upgrade.tiles = make([]canvasPosterTilePaint, len(upgrade.pendingTiles))
			for i, tile := range upgrade.pendingTiles {
				upgrade.tiles[i] = canvasPosterTilePaint{bitmap: ui.NewBitmap(tile.pixels), destination: tile.destination}
			}
			upgrade.pendingTiles = nil
		} else if upgrade.pending != nil {
			w, h := baseline.Size()
			size := upgrade.pending.Bounds().Size()
			if projection.tier != canvasPosterTier || max(size.X, size.Y) > max(w, h) {
				upgrade.bitmap, upgrade.loadedTier = ui.NewBitmap(upgrade.pending), projection.tier
			} else {
				upgrade.bitmap, upgrade.loadedTier = nil, 0
			}
			upgrade.pending = nil
		}
		if next.key.id == 0 && need && (projection.tier > canvasPosterTier || !waitForHigher) {
			next = projection
		}
	}
	d.requestCanvasPosterPromotionOnUI(next)
}

type canvasPosterPaint struct {
	bitmap *ui.Bitmap
	tiles  []canvasPosterTilePaint
}

func (d *Desktop) canvasPosterForDraw(p *ui.Painter, canvas *service.CanvasData, projection canvasPosterProjection) canvasPosterPaint {
	var paint canvasPosterPaint
	d.runOnUI(func() {
		scope := posterScope{canvas: canvas}
		upgrade := d.canvasPosterPromotions[projection.key]
		if scope != d.posterSource || !d.posterScopeCurrentOnUI(scope) || upgrade == nil ||
			projection != upgrade.projection || projection.scale != p.Scale() || !d.canvasPosterPromotionCurrentOnUI(projection) {
			return
		}
		if upgrade.paintedAt == p.Now() {
			paint = canvasPosterPaint{bitmap: upgrade.bitmap, tiles: upgrade.tiles}
		}
	})
	return paint
}

func (p *desktopPreview) setCanvasPosterPromotion(scope posterScope, key canvasPosterKey, tier int, crop canvasPosterCrop) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	batch := &p.canvasPosters
	if p.closed || batch.scope != scope || batch.promotion == key && batch.promotionTier == tier && batch.promotionCrop == crop ||
		(key.id > 0 && (scope.canvas == nil || !batch.done[key] || !slices.Contains(batch.keys, key))) {
		return nil
	}
	var cancel func()
	if batch.activePromotion {
		cancel = batch.cancel
	}
	batch.promotion, batch.promotionTier, batch.promotionCrop, batch.promotionDone = key, tier, crop, false
	batch.promotionVersion++
	return func() {
		if cancel != nil {
			cancel()
		}
		p.signal()
	}
}
