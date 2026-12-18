package nativeui

import (
	"context"
	"errors"
	"image"
	"image/draw"
	"log"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"loom/internal/service"
	"loom/internal/store"
)

const (
	canvasPosterTier         = 320
	canvasPosterLimit        = 12
	canvasPosterMaxSide      = 160
	canvasPosterDrawerLimit  = canvasPosterLimit + 1 // visible drawer rows and the Inspector
	canvasPosterOverviewSide = 48
	canvasPosterUploadBatch  = 24
)

type canvasPosterKey struct {
	id       int64
	isVideo  bool
	gridSide uint16
}

func posterKey(item service.ImageInfo) canvasPosterKey {
	return canvasPosterKey{id: item.ID, isVideo: store.IsVideoFile(item.FilePath)}
}

func visibleCanvasPosterKeys(boxes []displayedCanvasBox, width, height float32, selected int64, restoredLoose map[int64]bool) []canvasPosterKey {
	if width <= 0 || height <= 0 || !finiteCanvasBound(width) || !finiteCanvasBound(height) {
		return nil
	}
	var keys []canvasPosterKey
	var focused canvasPosterKey
	seen := make(map[canvasPosterKey]bool)
	for _, box := range boxes {
		b := box.bounds
		if (!box.item.Placed && !box.staged && !restoredLoose[box.item.ID]) || box.item.Missing || box.item.Trashed || box.item.ID <= 0 ||
			!finiteCanvasBound(b.X) || !finiteCanvasBound(b.Y) || !finiteCanvasBound(b.W) || !finiteCanvasBound(b.H) ||
			b.W <= 0 || b.H <= 0 || b.X >= width || b.Y >= height || b.X+b.W <= 0 || b.Y+b.H <= 0 {
			continue
		}
		key := posterKey(box.item)
		if key.isVideo {
			continue
		}
		if box.item.ID == selected {
			focused = key
		} else if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	if focused.id > 0 {
		keys = slices.Insert(keys, 0, focused)
	}
	return keys
}

// A zero scope has no demand. Each preview worker owns one scope at a time.
type posterScope struct {
	canvas   *service.CanvasData
	assets   assetPosterScope
	lightbox *lightboxState
	slide    int64
}

func (scope posterScope) boundedKeys(keys []canvasPosterKey) []canvasPosterKey {
	if scope.canvas == nil && !scope.assets.grid {
		return keys[:min(canvasPosterLimit, len(keys))]
	}
	// Canvas and Grid demand drain through the bounded upload batches.
	return keys
}

type canvasPosterBatch struct {
	scope            posterScope
	epoch            uint64
	keys             []canvasPosterKey
	positions        map[canvasPosterKey]int
	next             int
	linked           []canvasPosterKey
	done             map[canvasPosterKey]bool
	detailed         map[canvasPosterKey]bool
	active           canvasPosterKey
	activePromotion  bool
	cancel           context.CancelFunc
	promotion        canvasPosterKey
	promotionTier    int
	promotionCrop    canvasPosterCrop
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
	crop       canvasPosterCrop
	compact    bool
	linked     bool
}

func (p *desktopPreview) setPosterDemand(scope posterScope, keys []canvasPosterKey, retained map[canvasPosterKey]bool, linked []canvasPosterKey) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	batch := &p.canvasPosters
	if scope == (posterScope{}) {
		keys, linked = nil, nil
	} else {
		keys = scope.boundedKeys(keys)
	}
	if p.closed || (batch.scope == scope && slices.Equal(batch.keys, keys) && slices.Equal(batch.linked, linked)) {
		return nil
	}
	positions := make(map[canvasPosterKey]int, len(keys))
	for i, key := range keys {
		positions[key] = i
	}
	var cancel context.CancelFunc
	if batch.scope != scope {
		cancel = batch.cancel
		*batch = canvasPosterBatch{scope: scope, epoch: batch.epoch + 1}
	} else {
		if _, active := positions[batch.active]; !active || slices.Contains(batch.linked, batch.active) != slices.Contains(linked, batch.active) {
			cancel = batch.cancel
		}
		for key := range batch.done {
			if _, visible := positions[key]; !visible {
				delete(batch.done, key)
				delete(batch.detailed, key)
			} else if !retained[key] && slices.Contains(linked, key) != slices.Contains(batch.linked, key) {
				// A queued upload can lose its admission before Draw commits it.
				// Only retain a detail slot when that bitmap is already visible.
				delete(batch.done, key)
				delete(batch.detailed, key)
			}
		}
	}
	batch.keys, batch.linked = slices.Clone(keys), slices.Clone(linked)
	batch.positions, batch.next = positions, 0
	if len(retained) > 0 {
		if batch.done == nil {
			batch.done = make(map[canvasPosterKey]bool, len(retained))
		}
		remaining := canvasPosterLimit - len(batch.detailed)
		for i, key := range keys {
			detailSlot := scope.canvas == nil || batch.detailed[key]
			if scope.canvas != nil && !detailSlot && i < canvasPosterLimit && remaining > 0 {
				detailSlot = true
				remaining--
			}
			detailed, cached := retained[key]
			if !cached {
				continue
			}
			// Preserve the compact bitmap while the normal poster is missing.
			retained[key] = detailSlot && detailed
			if detailSlot && !detailed && !batch.detailed[key] {
				delete(batch.done, key)
				continue
			}
			batch.done[key] = true
			if detailSlot && detailed && scope.canvas != nil {
				if batch.detailed == nil {
					batch.detailed = make(map[canvasPosterKey]bool, canvasPosterLimit)
				}
				batch.detailed[key] = true
			}
		}
	}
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

// Lightbox takes priority over background work without dropping loaded posters.
func (p *desktopPreview) pauseCanvasPosters(paused bool) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.canvasPostersPaused == paused {
		return nil
	}
	p.canvasPostersPaused = paused
	cancel := p.canvasPosters.cancel
	return func() {
		if paused && cancel != nil {
			cancel()
		}
		p.signal()
	}
}

func (p *desktopPreview) nextCanvasPoster() (canvasPosterWork, desktopPreviewSession, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	batch := &p.canvasPosters
	if p.closed || p.canvasPostersPaused || p.repository == "" || batch.scope == (posterScope{}) ||
		(p.visible && p.selectedID > 0 && p.requestID != p.completedID) {
		return canvasPosterWork{}, nil, false
	}
	for batch.next < len(batch.keys) && batch.done[batch.keys[batch.next]] {
		batch.next++
	}
	_, promoteVisible := batch.positions[batch.promotion]
	// Keep nearby detail and drawer work ahead of overview-only thumbnails.
	if promoteVisible && !batch.promotionDone &&
		(batch.next == len(batch.keys) || batch.next >= canvasPosterLimit+canvasPosterDrawerLimit) {
		return canvasPosterWork{key: batch.promotion, repository: p.repository, repoGen: p.repoGen,
			epoch: batch.epoch, promotion: batch.promotionVersion, tier: batch.promotionTier, crop: batch.promotionCrop,
			linked: slices.Contains(batch.linked, batch.promotion)}, p.session, true
	}
	if batch.next < len(batch.keys) {
		key := batch.keys[batch.next]
		return canvasPosterWork{key: key, repository: p.repository, repoGen: p.repoGen, epoch: batch.epoch,
			compact: key.gridSide == 0 && batch.scope.canvas != nil && (batch.next >= canvasPosterLimit || len(batch.detailed) >= canvasPosterLimit),
			linked:  slices.Contains(batch.linked, key)}, p.session, true
	}
	return canvasPosterWork{}, nil, false
}

func (p *desktopPreview) matchesCanvasPosterLocked(work canvasPosterWork) bool {
	batch := &p.canvasPosters
	_, visible := batch.positions[work.key]
	return !p.closed && work.repository == p.repository && work.repoGen == p.repoGen &&
		work.epoch == batch.epoch && visible &&
		work.linked == slices.Contains(batch.linked, work.key) &&
		(work.promotion == 0 || work.promotion == batch.promotionVersion && work.key == batch.promotion && work.tier == batch.promotionTier && work.crop == batch.promotionCrop)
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

type canvasPosterUpload struct {
	work    canvasPosterWork
	pixels  *image.RGBA
	compact *image.RGBA
	tiles   []canvasPosterTileRaster
	detail  canvasDetailCompletion
}

// Dense overview posters share one frame-rate-limited publication. Keep the
// staging buffer small, and check selected preview priority before every read.
func (p *desktopPreview) runCanvasPoster() bool {
	p.mu.Lock()
	scope := p.canvasPosters.scope
	dense := (scope.canvas != nil || scope.assets.grid) && len(p.canvasPosters.keys) > canvasPosterLimit
	hasFirstBatch := len(p.canvasPosters.done) != 0
	p.mu.Unlock()
	limit, budget := 1, previewUploadInterval/2
	if dense {
		limit = canvasPosterUploadBatch
		// Get the first visible pixels on screen immediately. Thereafter
		// amortize UI rebuilds while retaining at most one small batch.
		if hasFirstBatch {
			budget = 2 * previewUploadInterval
		}
	}
	var staged [canvasPosterUploadBatch]canvasPosterUpload
	uploads := staged[:0]
	didWork := false
	deadline := time.Now().Add(budget)
	for range limit {
		if !p.runCanvasPosterWork(&uploads) {
			break
		}
		didWork = true
		if !time.Now().Before(deadline) {
			break
		}
	}
	if len(uploads) > 0 {
		p.dispatchPreviewOnUI(func() {
			changed := false
			for _, upload := range uploads {
				if p.desktop.commitCanvasPosterOnUI(p, upload.work, upload.pixels, upload.compact, upload.tiles, upload.detail) {
					changed = true
				}
			}
			if changed && p.desktop.dispatcher != nil {
				p.desktop.deferUIEffect(p.desktop.dispatcher.Invalidate)
			}
		})
	}
	return didWork
}

// File access and decode remain on the preview worker, outside the UI thread.
func (p *desktopPreview) runCanvasPosterWork(uploads *[]canvasPosterUpload) bool {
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
	if p.canvasPostersPaused || !p.matchesCanvasPosterLocked(work) || p.session != session ||
		(p.visible && p.selectedID > 0 && p.requestID != p.completedID) {
		p.mu.Unlock()
		return true
	}
	p.canvasPosters.active, p.canvasPosters.cancel = work.key, cancel
	p.canvasPosters.activePromotion = work.promotion != 0
	lightbox := p.canvasPosters.scope.lightbox != nil
	canvas := p.canvasPosters.scope.canvas != nil
	p.mu.Unlock()
	tier, side := canvasPosterTier, canvasPosterMaxSide
	if work.key.gridSide != 0 {
		side = int(work.key.gridSide)
		if side > tier && !work.key.isVideo {
			tier = 640
		}
	} else if work.promotion != 0 {
		tier, side = work.tier, work.tier
	} else if work.compact {
		side = canvasPosterOverviewSide
	}
	req := service.PreviewRequest{ImageID: work.key.id, Tier: tier, IsVideo: work.key.isVideo, RequestID: work.epoch, Version: work.repoGen}
	lookup := func() (service.PreviewResult, error) {
		if p.canvasPosterLookup != nil {
			return p.canvasPosterLookup(ctx, session, req)
		}
		if actual, ok := session.(*service.PreviewSession); ok {
			if work.linked {
				return actual.LookupCanvasRendition(ctx, req)
			}
			return actual.LookupPosterRendition(ctx, req)
		}
		return session.Lookup(ctx, req)
	}
	var result service.PreviewResult
	var err error
	var tiles []canvasPosterTileRaster
	var cropDiagnostic service.PreviewDiagnostic
	var cropFailure error
	var cropRejected bool
	if work.linked && work.crop != (canvasPosterCrop{}) {
		if actual, ok := session.(*service.PreviewSession); ok {
			crop := service.CanvasCrop{Rect: work.crop.pixels, SourceSize: work.crop.source, OutputSize: work.crop.output}
			result, tiles, err = work.crop.lookupTiles(ctx, req, func(requested []image.Rectangle, complete bool) (service.PreviewResult, []*image.RGBA, error) {
				var decoded []*image.RGBA
				result, err := retryPreviewBusy(ctx, func() (service.PreviewResult, error) {
					var r service.PreviewResult
					var e error
					switch {
					case complete && len(requested) == 1:
						r, e = actual.LookupCanvasCropWithJPEGDecoder(ctx, req, crop, canvasPlatformJPEG())
						decoded = nil
						if pixels, ok := r.Image.(*image.RGBA); ok {
							decoded = []*image.RGBA{pixels}
							r.Image = nil
						}
					case complete:
						r, decoded, e = actual.LookupCanvasCropTilesWithJPEGDecoder(ctx, req, crop, requested, canvasPlatformJPEGTiles())
					default:
						r, decoded, e = actual.LookupCanvasCropTileSubsetWithJPEGDecoder(ctx, req, crop, requested, canvasPlatformJPEGTiles())
					}
					return r, e
				}, 2)
				return result, decoded, err
			})
			cropDiagnostic = result.Diagnostic
			cropRejected = !result.CleanupFailed && (result.Outcome == service.PreviewFailed || result.Outcome == service.PreviewMiss)
			if result.Outcome == service.PreviewFailed && !result.CleanupFailed {
				cropFailure = err
			}
		}
	}
	switch {
	case len(tiles) > 0 || result.CleanupFailed || result.Outcome == service.PreviewCanceled || ctx.Err() != nil:
		// Keep verified viewport pixels. Do not reread a stale source or
		// bypass failed file cleanup with a lower-tier lookup.
	case lightbox:
		result, err = retryLightboxBusy(ctx, lookup)
	case canvas:
		// Contention can clear without a change to the camera. Keep the
		// delay short so another visible card does not wait on this one.
		result, err = retryPreviewBusy(ctx, lookup, 2)
	default:
		result, err = lookup()
	}
	var gridFallbackErr error
	// A linked asset can have a warm 320 poster without being eligible for a
	// larger raster. Keep the confinement failure in developer diagnostics.
	if work.key.gridSide != 0 && req.Tier != canvasPosterTier && ctx.Err() == nil &&
		service.CanRetrySmallerPoster(result, err) {
		if result.Outcome == service.PreviewFailed {
			gridFallbackErr = err
		}
		req.Tier = canvasPosterTier
		result, err = lookup()
	}
	if len(tiles) == 0 && !result.Diagnostic.Present() && cropDiagnostic.Present() {
		result.Diagnostic = cropDiagnostic
	}
	var pixels *image.RGBA
	if err == nil && ctx.Err() == nil && canvasPosterResultMatches(req, result) {
		pixels = scaleCanvasPoster(result.Image, side)
	}
	detail := canvasPromotionDetailCompletion(work, result, pixels, len(tiles) != 0, cropRejected)
	logErr := err
	if cropFailure != nil {
		logErr = errors.Join(err, cropFailure)
	}
	result.Image = nil
	if result.CleanupFailed {
		if canvas {
			p.recordCanvasLookupFailure(req, result, logErr)
		} else {
			p.recordDiagnostic(previewDiagnosticLookup, err, true)
		}
	}
	p.mu.Lock()
	current := ctx.Err() == nil && p.matchesCanvasPosterLocked(work)
	if p.canvasPosters.epoch == work.epoch {
		p.canvasPosters.active, p.canvasPosters.cancel = canvasPosterKey{}, nil
		p.canvasPosters.activePromotion = false
	}
	downgrade := false
	if current {
		batch := &p.canvasPosters
		if pixels != nil && work.key.gridSide == 0 && work.promotion == 0 && batch.scope.canvas != nil && !work.compact {
			// A request can be in flight while the UI restores retained detail.
			// If all detail slots are now filled, publish a compact copy instead.
			downgrade = !batch.detailed[work.key] && len(batch.detailed) >= canvasPosterLimit
			if !downgrade {
				if batch.detailed == nil {
					batch.detailed = make(map[canvasPosterKey]bool, canvasPosterLimit)
				}
				batch.detailed[work.key] = true
			}
		}
		// A compact request can finish just after this key gains a detail slot.
		// Let the worker request normal detail next without blanking the card.
		needsDetail := pixels != nil && work.promotion == 0 && work.compact && batch.scope.canvas != nil &&
			batch.positions[work.key] < canvasPosterLimit && len(batch.detailed) < canvasPosterLimit
		if !needsDetail {
			p.finishCanvasPosterLocked(work)
		}
	}
	p.mu.Unlock()
	if current && gridFallbackErr != nil {
		log.Printf("native preview failure operation=lookup surface=assets_grid image_id=%d tier=640 fallback=%t error=%s",
			req.ImageID, pixels != nil, previewDiagnosticError(gridFallbackErr))
	}
	if current && work.key.gridSide != 0 && result.Outcome == service.PreviewFailed && !result.CleanupFailed {
		p.recordDiagnostic(previewDiagnosticLookup, err, false)
	}
	if current && work.linked && !result.CleanupFailed && (result.Outcome == service.PreviewFailed || result.Diagnostic.Present() || cropFailure != nil) {
		p.recordCanvasLookupFailure(req, result, logErr)
	}
	if current && (pixels != nil || work.promotion != 0) {
		if downgrade {
			pixels = scaleCanvasPoster(pixels, canvasPosterOverviewSide)
			work.compact = true
		}
		var compact *image.RGBA
		if pixels != nil && work.key.gridSide == 0 && !lightbox && !work.compact && work.promotion == 0 &&
			max(pixels.Bounds().Dx(), pixels.Bounds().Dy()) > canvasPosterOverviewSide {
			compact = scaleCanvasPoster(pixels, canvasPosterOverviewSide)
		}
		*uploads = append(*uploads, canvasPosterUpload{work: work, pixels: pixels, compact: compact, tiles: tiles, detail: detail})
	}
	return true
}

func canvasPosterResultMatches(req service.PreviewRequest, result service.PreviewResult) bool {
	return result.Image != nil && canvasPosterResultIdentityMatches(req, result)
}

func canvasPosterResultIdentityMatches(req service.PreviewRequest, result service.PreviewResult) bool {
	return result.Outcome == service.PreviewReady &&
		result.ImageID == req.ImageID && result.Tier == req.Tier && result.IsVideo == req.IsVideo &&
		result.RequestID == req.RequestID && result.Version == req.Version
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
	linkedKeys []canvasPosterKey
	drawer     assetPosterScope
	drawerKeys []canvasPosterKey
	inspector  canvasPosterKey
}

func canvasDrawerPosterKeys(canvas []canvasPosterKey, inspector canvasPosterKey, drawer []canvasPosterKey) []canvasPosterKey {
	if inspector.id == 0 && len(drawer) == 0 {
		return canvas
	}
	detail := min(len(canvas), canvasPosterLimit)
	var extras []canvasPosterKey
	seen := make(map[canvasPosterKey]bool, detail+len(drawer)+1)
	for _, key := range canvas[:detail] {
		seen[key] = true
	}
	appendExtra := func(key canvasPosterKey) {
		if key.id > 0 && !key.isVideo && !seen[key] {
			extras = append(extras, key)
			seen[key] = true
		}
	}
	appendExtra(inspector)
	for _, key := range drawer {
		appendExtra(key)
	}
	if len(extras) == 0 {
		return canvas
	}
	// Keep the Canvas detail slots first, but do not make the mounted
	// drawer wait for every small Canvas poster in a dense overview.
	keys := make([]canvasPosterKey, 0, len(canvas)+len(extras))
	keys = append(keys, canvas[:detail]...)
	keys = append(keys, extras...)
	for _, key := range canvas[detail:] {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	return keys
}

func (d *Desktop) canvasPosterKeysWithDrawerOnUI(keys []canvasPosterKey, inspector canvasPosterKey) []canvasPosterKey {
	demand := &d.canvasPosterDemand
	var drawer []canvasPosterKey
	if d.drawerAssetsVisibleOnUI() && demand.drawer == d.currentAssetPosterScopeOnUI() {
		drawer = demand.drawerKeys
	}
	return canvasDrawerPosterKeys(keys, inspector, drawer)
}

// Only the visible Canvas detail budget can read uncached symlink targets.
// The drawer and dense overview can still consume previously cached tiers.
func canvasLinkedPosterKeys(keys []canvasPosterKey, projections []canvasPosterProjection) []canvasPosterKey {
	var detail [canvasPosterLimit]canvasPosterKey
	linked := detail[:0]
	for _, projection := range projections {
		if projection.tier > canvasPosterTier {
			linked = append(linked, projection.key)
		}
	}
	for _, key := range keys {
		if len(linked) == canvasPosterLimit {
			break
		}
		if !key.isVideo && !slices.Contains(linked, key) {
			linked = append(linked, key)
		}
	}
	return linked
}

// Draw runs after View, when the host's current layout is known.
func (d *Desktop) setDrawnCanvasPosters(p *ui.Painter, canvas *service.CanvasData, keys []canvasPosterKey, projections []canvasPosterProjection) {
	d.runOnUI(func() {
		scope := posterScope{canvas: canvas}
		if d.posterScopeCurrentOnUI(scope) {
			demand := &d.canvasPosterDemand
			drawerExpired := len(demand.drawerKeys) != 0 &&
				(!d.drawerAssetsVisibleOnUI() || demand.drawer != d.currentAssetPosterScopeOnUI())
			if drawerExpired {
				demand.drawer, demand.drawerKeys = assetPosterScope{}, nil
			}
			inspector := d.canvasInspectorPosterKeyOnUI()
			linked := canvasLinkedPosterKeys(keys, projections)
			if demand.canvas != canvas || !slices.Equal(demand.canvasKeys, keys) || d.posterSource != scope ||
				drawerExpired || demand.inspector != inspector || !slices.Equal(demand.linkedKeys, linked) {
				demand.canvas, demand.canvasKeys, demand.inspector, demand.linkedKeys = canvas, keys, inspector, linked
				d.setPosterScopeOnUI(scope, d.canvasPosterKeysWithDrawerOnUI(keys, inspector))
			}
			d.observeCanvasPosterPromotionOnUI(p, keys, projections)
		}
	})
}

func (d *Desktop) clearDrawerPostersOnUI() {
	demand := &d.canvasPosterDemand
	if len(demand.drawerKeys) != 0 {
		demand.drawer, demand.drawerKeys = assetPosterScope{}, nil
		if scope := (posterScope{canvas: demand.canvas}); d.posterSource == scope && d.posterScopeCurrentOnUI(scope) {
			d.setPosterScopeOnUI(scope, d.canvasPosterKeysWithDrawerOnUI(demand.canvasKeys, demand.inspector))
		}
	}
}

type retainedPoster struct {
	compact *ui.Bitmap
	detail  *ui.Bitmap
}

func (d *Desktop) retainedPosterOnUI(key canvasPosterKey) *ui.Bitmap {
	if d.closed || d.loading || d.cacheInvalidating || d.workspace == nil {
		return nil
	}
	return d.retainedPosters[key].compact
}

func (d *Desktop) resetRetainedPostersOnUI() {
	if len(d.retainedPosters) > 0 {
		d.canvasPosterRevision++
	}
	d.retainedPosters = nil
	d.clearPostersOnUI()
}

// Catalog updates may replace a file without changing its database ID.
func (d *Desktop) reconcileRetainedPostersOnUI(active, archived, trashed []service.LibraryRow) {
	if len(d.retainedPosters) == 0 || d.workspace == nil {
		return
	}
	type source struct {
		path, fingerprint string
		revision          int64
		unavailable       bool
	}
	sources := make(map[canvasPosterKey]source, len(d.retainedPosters))
	for _, rows := range [][]service.LibraryRow{active, archived, trashed} {
		for _, row := range rows {
			key := assetPosterKey(row)
			if _, visited := d.retainedPosters[key]; visited {
				sources[key] = source{row.FilePath, row.SourceFingerprint, row.SourceRevision, row.Missing || row.Trashed}
			}
		}
	}
	before := len(d.retainedPosters)
	for _, rows := range [][]service.LibraryRow{d.workspace.Assets, d.workspace.ArchivedAssets, d.workspace.TrashedAssets} {
		for _, row := range rows {
			key := assetPosterKey(row)
			current, found := sources[key]
			if !found || current != (source{row.FilePath, row.SourceFingerprint, row.SourceRevision, row.Missing || row.Trashed}) {
				delete(d.retainedPosters, key)
			}
		}
	}
	if len(d.retainedPosters) != before {
		d.canvasPosterRevision++
		d.clearPostersOnUI()
	}
}

func (d *Desktop) clearPostersOnUI() {
	d.canvasPosterDemand = canvasAndDrawerPosterDemand{}
	d.setPosterScopeOnUI(posterScope{}, nil)
}

func (d *Desktop) setPosterScopeOnUI(scope posterScope, keys []canvasPosterKey) {
	if !d.posterScopeCurrentOnUI(scope) {
		scope, keys = posterScope{}, nil
	}
	keys = scope.boundedKeys(keys)
	if d.posterSource != scope {
		d.posterSource, d.canvasPosterBitmaps = scope, nil
		d.canvasPosterRevision++
		d.canvasPosterPromotions, d.canvasPosterRequest = nil, canvasPosterProjection{}
		d.resetCanvasDetailNoticeOnUI()
	}
	if len(d.canvasPosterBitmaps) != 0 {
		visible := make(map[canvasPosterKey]bool, len(keys))
		for _, key := range keys {
			visible[key] = true
		}
		for key := range d.canvasPosterBitmaps {
			if !visible[key] {
				delete(d.canvasPosterBitmaps, key)
				d.canvasPosterRevision++
			}
		}
	}
	var retained map[canvasPosterKey]bool
	for _, key := range keys {
		entry := d.retainedPosters[key]
		if entry.compact != nil {
			if retained == nil {
				retained = make(map[canvasPosterKey]bool)
			}
			retained[key] = entry.detail != nil
		}
	}
	if d.preview == nil {
		return
	}
	// The worker assigns the retained bitmaps against its active detail budget.
	// Don't change the presentation if the demand itself did not change.
	var linked []canvasPosterKey
	if scope.canvas != nil && scope.canvas == d.canvasPosterDemand.canvas {
		linked = d.canvasPosterDemand.linkedKeys
	}
	effect := d.preview.setPosterDemand(scope, keys, retained, linked)
	if effect == nil {
		return
	}
	for key, useDetail := range retained {
		entry := d.retainedPosters[key]
		bitmap := entry.compact
		if useDetail {
			bitmap = entry.detail
		}
		if d.canvasPosterBitmaps == nil {
			d.canvasPosterBitmaps = make(map[canvasPosterKey]*ui.Bitmap, len(keys))
		}
		if d.canvasPosterBitmaps[key] != bitmap {
			d.canvasPosterBitmaps[key] = bitmap
			d.canvasPosterRevision++
		}
	}
	d.deferUIEffect(effect)
}

func (d *Desktop) canvasPosterOnUI(key canvasPosterKey) *ui.Bitmap {
	if d.posterSource.canvas == nil || !d.posterScopeCurrentOnUI(d.posterSource) {
		return nil
	}
	return d.canvasPosterBitmaps[key]
}

func (d *Desktop) commitCanvasPosterOnUI(p *desktopPreview, work canvasPosterWork, pixels, compact *image.RGBA, tiles []canvasPosterTileRaster, detail canvasDetailCompletion) bool {
	p.mu.Lock()
	scope := p.canvasPosters.scope
	current := p.matchesCanvasPosterLocked(work)
	p.mu.Unlock()
	if !current || !d.posterScopeCurrentOnUI(scope) || d.workspace.Repository.Path != work.repository {
		return false
	}
	// The modal shares the repository, but not the underlying surface's bitmaps.
	if s := scope.lightbox; s != nil {
		if p != d.lightboxPreview {
			return false
		}
		if s.relatedPosterBitmaps == nil {
			s.relatedPosterBitmaps = make(map[canvasPosterKey]*ui.Bitmap, canvasPosterLimit)
		}
		s.relatedPosterBitmaps[work.key] = ui.NewBitmap(pixels)
		s.relatedPosterRevision++
		return true
	}
	if p != d.preview || scope != d.posterSource {
		return false
	}
	if work.promotion != 0 {
		upgrade := d.canvasPosterPromotions[work.key]
		if upgrade == nil || !d.canvasPosterPromotionCurrentOnUI(upgrade.projection) ||
			d.canvasPosterRequest != upgrade.projection || upgrade.projection.tier != work.tier ||
			d.canvasPosterBitmaps[work.key] == nil {
			return false
		}
		// A dispatch may run before MyGo paints a new window size/DPR.
		// Stage the result; only the host Draw can admit it for display.
		upgrade.pending, upgrade.completed = pixels, true
		upgrade.pendingTiles = tiles
		upgrade.pendingDetail = detail
	} else {
		entry := d.retainedPosters[work.key]
		// An older overview lookup can finish after this slot reused normal detail.
		if work.compact && entry.detail != nil && d.canvasPosterBitmaps[work.key] == entry.detail {
			return false
		}
		if d.canvasPosterBitmaps == nil {
			d.canvasPosterBitmaps = make(map[canvasPosterKey]*ui.Bitmap, canvasPosterLimit)
		}
		bitmap := ui.NewBitmap(pixels)
		d.canvasPosterBitmaps[work.key] = bitmap
		if work.key.gridSide != 0 {
			// These larger textures are a visible Grid demand only.
			d.canvasPosterRevision++
			return true
		}
		if d.retainedPosters == nil {
			d.retainedPosters = make(map[canvasPosterKey]retainedPoster)
		}
		if work.compact {
			entry.compact = bitmap
		} else {
			entry.detail = bitmap
			if compact == nil {
				entry.compact = bitmap
			} else {
				entry.compact = ui.NewBitmap(compact)
			}
		}
		d.retainedPosters[work.key] = entry
	}
	d.canvasPosterRevision++
	return true
}

func canvasPosterCard(bounds func() ui.Rect, bitmap *ui.Bitmap, promoted func(*ui.Painter) canvasPosterPaint) ui.Element {
	width := func() float32 { return max(1, bounds().W-2) }
	height := func() float32 { return max(1, bounds().H-2) }
	style := s.Of(s.Position(s.Absolute), s.Left(1), s.Top(1), s.Width(width), s.Height(height))
	if promoted == nil {
		return ui.Image(bitmap).Fit(ui.Cover).Style(style)
	}
	return ui.Box().Style(style).Draw(func(p *ui.Painter, bounds ui.Rect) {
		paint := promoted(p)
		if len(paint.tiles) > 0 {
			p.Clip(bounds, 0, func() {
				for _, tile := range paint.tiles {
					dst := tile.destination
					dst.X += bounds.X
					dst.Y += bounds.Y
					p.ImageRegion(tile.bitmap, ui.Rect{}, dst)
				}
			})
			return
		}
		if paint.bitmap != nil {
			p.Image(paint.bitmap, bounds, ui.Cover)
			return
		}
		p.Image(bitmap, bounds, ui.Cover)
	})
}
