package nativeui

import (
	"context"
	"image"
	"image/draw"
	"slices"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"loom/internal/service"
	"loom/internal/store"
)

const (
	canvasPosterTier    = 320
	canvasPosterLimit   = 12
	canvasPosterMaxSide = 160
)

type canvasPosterKey struct {
	id      int64
	isVideo bool
}

func posterKey(item service.ImageInfo) canvasPosterKey {
	return canvasPosterKey{item.ID, store.IsVideoFile(item.FilePath)}
}

func visibleCanvasPosterKeys(boxes []displayedCanvasBox, width, height float32, selected int64) []canvasPosterKey {
	if width <= 0 || height <= 0 || !finiteCanvasBound(width) || !finiteCanvasBound(height) {
		return nil
	}
	var keys []canvasPosterKey
	var focused canvasPosterKey
	for _, box := range boxes {
		b := box.bounds
		if !box.item.Placed || box.item.Missing || box.item.Trashed || box.item.ID <= 0 ||
			!finiteCanvasBound(b.X) || !finiteCanvasBound(b.Y) || !finiteCanvasBound(b.W) || !finiteCanvasBound(b.H) ||
			b.W <= 0 || b.H <= 0 || b.X >= width || b.Y >= height || b.X+b.W <= 0 || b.Y+b.H <= 0 {
			continue
		}
		if box.item.ID == selected {
			focused = posterKey(box.item)
		} else if len(keys) < canvasPosterLimit {
			key := posterKey(box.item)
			if !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
		if focused.id > 0 && len(keys) >= canvasPosterLimit-1 || selected == 0 && len(keys) == canvasPosterLimit {
			break
		}
	}
	if focused.id > 0 {
		keys = append([]canvasPosterKey{focused}, keys[:min(len(keys), canvasPosterLimit-1)]...)
	}
	return keys
}

// A zero scope has no demand. At most one surface owns the worker and bitmaps.
type posterScope struct {
	canvas   *service.CanvasData
	assets   assetPosterScope
	lightbox *lightboxState
	slide    int64
}

type canvasPosterBatch struct {
	scope            posterScope
	epoch            uint64
	keys             []canvasPosterKey
	done             map[canvasPosterKey]bool
	active           canvasPosterKey
	activePromotion  bool
	cancel           context.CancelFunc
	promotion        canvasPosterKey
	promotionTier    int
	promotionVersion uint64
	promotionDone    bool
}

type canvasPosterWork struct {
	key        canvasPosterKey
	repository string
	repoGen    uint64
	epoch      uint64
	promotion  uint64
	tier       int
}

func (p *desktopPreview) setPosterDemand(scope posterScope, keys []canvasPosterKey) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	batch := &p.canvasPosters
	if scope == (posterScope{}) {
		keys = nil
	} else {
		keys = keys[:min(canvasPosterLimit, len(keys))]
	}
	if p.closed || (batch.scope == scope && slices.Equal(batch.keys, keys)) {
		return nil
	}
	var cancel context.CancelFunc
	if batch.scope != scope {
		cancel = batch.cancel
		*batch = canvasPosterBatch{scope: scope, epoch: batch.epoch + 1}
	} else {
		if !slices.Contains(keys, batch.active) {
			cancel = batch.cancel
		}
		for key := range batch.done {
			if !slices.Contains(keys, key) {
				delete(batch.done, key)
			}
		}
	}
	batch.keys = slices.Clone(keys)
	return func() {
		if cancel != nil {
			cancel()
		}
		p.signal()
	}
}

// clearCanvasPostersLocked invalidates even an in-flight result from the same
// path after a repository lifetime change. The worker owns and drains lookup.
func (p *desktopPreview) clearCanvasPostersLocked() context.CancelFunc {
	cancel := p.canvasPosters.cancel
	p.canvasPosters = canvasPosterBatch{epoch: p.canvasPosters.epoch + 1}
	return cancel
}

func (p *desktopPreview) nextCanvasPoster() (canvasPosterWork, desktopPreviewSession, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	batch := &p.canvasPosters
	if p.closed || p.repository == "" || batch.scope == (posterScope{}) ||
		(p.visible && p.selectedID > 0 && p.requestID != p.completedID) {
		return canvasPosterWork{}, nil, false
	}
	for _, key := range batch.keys {
		if !batch.done[key] {
			return canvasPosterWork{key: key, repository: p.repository, repoGen: p.repoGen, epoch: batch.epoch}, p.session, true
		}
	}
	if batch.promotion.id > 0 && !batch.promotionDone && slices.Contains(batch.keys, batch.promotion) {
		return canvasPosterWork{key: batch.promotion, repository: p.repository, repoGen: p.repoGen,
			epoch: batch.epoch, promotion: batch.promotionVersion, tier: batch.promotionTier}, p.session, true
	}
	return canvasPosterWork{}, nil, false
}

func (p *desktopPreview) matchesCanvasPosterLocked(work canvasPosterWork) bool {
	batch := &p.canvasPosters
	return !p.closed && work.repository == p.repository && work.repoGen == p.repoGen &&
		work.epoch == batch.epoch && slices.Contains(batch.keys, work.key) &&
		(work.promotion == 0 || work.promotion == batch.promotionVersion && work.key == batch.promotion && work.tier == batch.promotionTier)
}

func (p *desktopPreview) finishCanvasPosterLocked(work canvasPosterWork) {
	if p.matchesCanvasPosterLocked(work) {
		if work.promotion != 0 {
			p.canvasPosters.promotionDone = true
			return
		}
		if p.canvasPosters.done == nil {
			p.canvasPosters.done = make(map[canvasPosterKey]bool, canvasPosterLimit)
		}
		p.canvasPosters.done[work.key] = true
	}
}

// runCanvasPoster runs on the existing inspector worker, never on the UI
// thread. A selected preview therefore keeps first claim on this session.
func (p *desktopPreview) runCanvasPoster() bool {
	work, session, found := p.nextCanvasPoster()
	if !found {
		return false
	}
	if _, supported := p.platformState(); !supported {
		p.mu.Lock()
		p.finishCanvasPosterLocked(work)
		p.mu.Unlock()
		return true
	}
	if session == nil {
		opened, err := p.openSession(work.repository)
		p.mu.Lock()
		keep := err == nil && p.matchesCanvasPosterLocked(work) && p.session == nil
		if keep {
			p.session = opened
		}
		if err != nil {
			p.finishCanvasPosterLocked(work)
		}
		p.mu.Unlock()
		switch {
		case err != nil:
			p.recordDiagnostic(previewDiagnosticOpen, err, false)
		case !keep:
			if err := p.closeSession(opened); err != nil {
				p.recordDiagnostic(previewDiagnosticSessionClose, err, true)
			}
		}
		return true
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.mu.Lock()
	if !p.matchesCanvasPosterLocked(work) || p.session != session ||
		(p.visible && p.selectedID > 0 && p.requestID != p.completedID) {
		p.mu.Unlock()
		return true
	}
	p.canvasPosters.active, p.canvasPosters.cancel = work.key, cancel
	p.canvasPosters.activePromotion = work.promotion != 0
	p.mu.Unlock()
	tier, side := canvasPosterTier, canvasPosterMaxSide
	if work.promotion != 0 {
		tier, side = work.tier, work.tier/2
	}
	req := service.PreviewRequest{ImageID: work.key.id, Tier: tier, IsVideo: work.key.isVideo, RequestID: work.epoch, Version: work.repoGen}
	var result service.PreviewResult
	var err error
	if p.canvasPosterLookup != nil {
		result, err = p.canvasPosterLookup(ctx, session, req)
	} else {
		result, err = lookupNativeRendition(ctx, session, req)
	}
	var pixels *image.RGBA
	if err == nil && ctx.Err() == nil && result.Outcome == service.PreviewReady && result.Image != nil &&
		result.ImageID == req.ImageID && result.Tier == req.Tier && result.IsVideo == req.IsVideo &&
		result.RequestID == req.RequestID && result.Version == req.Version {
		pixels = scaleCanvasPoster(result.Image, side)
	}
	result.Image = nil
	if result.CleanupFailed {
		p.recordDiagnostic(previewDiagnosticLookup, err, true)
	}
	p.mu.Lock()
	current := ctx.Err() == nil && p.matchesCanvasPosterLocked(work)
	if p.canvasPosters.epoch == work.epoch {
		p.canvasPosters.active, p.canvasPosters.cancel = canvasPosterKey{}, nil
		p.canvasPosters.activePromotion = false
	}
	if current {
		p.finishCanvasPosterLocked(work)
	}
	p.mu.Unlock()
	if current && (pixels != nil || work.promotion != 0) {
		p.dispatchPreviewOnUI(func() {
			p.desktop.commitCanvasPosterOnUI(p, work, pixels)
		})
	}
	return true
}

func scaleCanvasPoster(src image.Image, maxSide int) *image.RGBA {
	b := src.Bounds()
	if b.Empty() {
		return nil
	}
	side := max(b.Dx(), b.Dy())
	w, h := b.Dx(), b.Dy()
	if side > maxSide {
		w = max(1, w*maxSide/side)
		h = max(1, h*maxSide/side)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

type canvasAndDrawerPosterDemand struct {
	canvas     *service.CanvasData
	canvasKeys []canvasPosterKey
	drawer     assetPosterScope
	drawerKeys []canvasPosterKey
}

func spareDrawerPosterKeys(canvas, drawer []canvasPosterKey) []canvasPosterKey {
	if len(canvas) >= canvasPosterLimit || len(drawer) == 0 {
		return canvas
	}
	keys := canvas
	for _, key := range drawer {
		if !slices.Contains(keys, key) {
			if len(keys) == len(canvas) {
				keys = slices.Clone(canvas)
			}
			keys = append(keys, key)
			if len(keys) == canvasPosterLimit {
				break
			}
		}
	}
	return keys
}

func (d *Desktop) canvasPosterKeysWithDrawerOnUI(keys []canvasPosterKey) []canvasPosterKey {
	demand := &d.canvasPosterDemand
	if d.drawerAssetsVisibleOnUI() && demand.drawer == d.currentAssetPosterScopeOnUI() {
		return spareDrawerPosterKeys(keys, demand.drawerKeys)
	}
	return keys
}

// Draw runs after View, when the host's current layout is known.
func (d *Desktop) setDrawnCanvasPosters(p *ui.Painter, canvas *service.CanvasData, keys []canvasPosterKey, projections []canvasPosterProjection) {
	d.runOnUI(func() {
		scope := posterScope{canvas: canvas}
		if d.posterScopeCurrentOnUI(scope) {
			d.canvasPosterDemand.canvas, d.canvasPosterDemand.canvasKeys = canvas, keys
			d.setPosterScopeOnUI(scope, d.canvasPosterKeysWithDrawerOnUI(keys))
			d.observeCanvasPosterPromotionOnUI(p, keys, projections)
		}
	})
}

func (d *Desktop) clearPostersOnUI() {
	d.canvasPosterDemand = canvasAndDrawerPosterDemand{}
	d.setPosterScopeOnUI(posterScope{}, nil)
}

func (d *Desktop) setPosterScopeOnUI(scope posterScope, keys []canvasPosterKey) {
	if !d.posterScopeCurrentOnUI(scope) {
		scope, keys = posterScope{}, nil
	}
	keys = keys[:min(canvasPosterLimit, len(keys))]
	if d.posterSource != scope {
		d.posterSource, d.canvasPosterBitmaps = scope, nil
		d.canvasPosterPromotions, d.canvasPosterRequest = nil, canvasPosterProjection{}
	}
	for key := range d.canvasPosterBitmaps {
		if !slices.Contains(keys, key) {
			delete(d.canvasPosterBitmaps, key)
		}
	}
	if d.preview != nil {
		d.deferUIEffect(d.preview.setPosterDemand(scope, keys))
	}
}

func (d *Desktop) canvasPosterOnUI(key canvasPosterKey) *ui.Bitmap {
	if d.posterSource.canvas == nil || !d.posterScopeCurrentOnUI(d.posterSource) {
		return nil
	}
	return d.canvasPosterBitmaps[key]
}

func (d *Desktop) commitCanvasPosterOnUI(p *desktopPreview, work canvasPosterWork, pixels *image.RGBA) {
	if !d.posterScopeCurrentOnUI(d.posterSource) || d.workspace.Repository.Path != work.repository {
		return
	}
	p.mu.Lock()
	current := p.matchesCanvasPosterLocked(work) && p.canvasPosters.scope == d.posterSource
	p.mu.Unlock()
	if !current {
		return
	}
	if work.promotion != 0 {
		upgrade := d.canvasPosterPromotions[work.key]
		if upgrade == nil || !d.canvasPosterPromotionCurrentOnUI(upgrade.projection) ||
			d.canvasPosterRequest != upgrade.projection || upgrade.projection.tier != work.tier ||
			d.canvasPosterBitmaps[work.key] == nil {
			return
		}
		// A dispatch may run before MyGo paints a new window size/DPR.
		// Stage the result; only the host Draw can admit it for display.
		upgrade.pending, upgrade.completed = pixels, true
	} else {
		if d.canvasPosterBitmaps == nil {
			d.canvasPosterBitmaps = make(map[canvasPosterKey]*ui.Bitmap, canvasPosterLimit)
		}
		d.canvasPosterBitmaps[work.key] = ui.NewBitmap(pixels)
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func canvasPosterCard(c *ui.Context, bounds ui.Rect, bitmap *ui.Bitmap, promoted func(*ui.Painter) *ui.Bitmap) {
	width, height := max(1, bounds.W-2), max(1, bounds.H-2)
	if promoted == nil {
		ui.Image(c, bitmap).Absolute().Left(1).Top(1).Width(width).Height(height).Fit(ui.Cover)
	} else {
		ui.Box(c).Absolute().Left(1).Top(1).Width(width).Height(height).Draw(func(p *ui.Painter, bounds ui.Rect) {
			current := promoted(p)
			if current == nil {
				current = bitmap
			}
			p.Image(current, bounds, ui.Cover)
		})
	}
}
