package nativeui

import (
	"cmp"
	"math"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

type assetPosterScope struct {
	workspace *WorkspaceData
	folder    *assetFolderView
	// The palette shares the same repository catalog, filters, sort and selection.
	// Its context revision also fences in-place catalog updates.
	revision uint64
	grid     bool
	options  assetGalleryOptions
}

func (d *Desktop) currentAssetPosterScopeOnUI() assetPosterScope {
	scope := assetPosterScope{workspace: d.workspace, folder: d.assetFolder, revision: d.paletteContextRevision, grid: d.assetGallery}
	if scope.grid {
		scope.options = d.galleryOptions
	}
	return scope
}

func (d *Desktop) posterScopeCurrentOnUI(scope posterScope) bool {
	if d.closed || d.loading || d.cacheInvalidating || d.workspace == nil {
		return false
	}
	if scope.lightbox != nil {
		return d.lightbox == scope.lightbox && d.lightbox.repository == d.workspace &&
			d.lightbox.info && d.lightbox.position.id == scope.slide
	}
	if scope.canvas != nil {
		return d.page == canvasPage && d.workspace.Canvas == scope.canvas
	}
	return scope.assets.workspace != nil && d.page == assetsPage && scope.assets == d.currentAssetPosterScopeOnUI()
}

func (d *Desktop) assetsPosterDemandActionOnUI() func([]canvasPosterKey) {
	scope := posterScope{assets: d.currentAssetPosterScopeOnUI()}
	if !d.posterScopeCurrentOnUI(scope) {
		return nil
	}
	return func(keys []canvasPosterKey) {
		d.runOnUI(func() {
			// A paint callback from an obsolete frame must not clear new demand.
			if d.posterScopeCurrentOnUI(scope) {
				d.setPosterScopeOnUI(scope, keys)
			}
		})
	}
}

func (d *Desktop) drawerPosterDemandActionOnUI() func([]canvasPosterKey) {
	if !d.drawerAssetsVisibleOnUI() || d.workspace.Canvas == nil {
		return nil
	}
	assets, canvas := d.currentAssetPosterScopeOnUI(), d.workspace.Canvas
	return func(keys []canvasPosterKey) {
		d.runOnUI(func() {
			if !d.drawerAssetsVisibleOnUI() || assets != d.currentAssetPosterScopeOnUI() || canvas != d.workspace.Canvas {
				return
			}
			demand := &d.canvasPosterDemand
			if demand.drawer == assets && slices.Equal(demand.drawerKeys, keys) {
				return
			}
			demand.drawer, demand.drawerKeys = assets, append(demand.drawerKeys[:0], keys...)
			if scope := (posterScope{canvas: canvas}); demand.canvas == canvas && d.posterSource == scope {
				demand.inspector = d.canvasInspectorPosterKeyOnUI()
				d.setPosterScopeOnUI(scope, d.canvasPosterKeysWithDrawerOnUI(demand.canvasKeys, demand.inspector))
			}
		})
	}
}

func (d *Desktop) clearAssetsPostersOnUI() {
	if d.posterSource.assets.workspace != nil {
		d.clearPostersOnUI()
	}
}

func (d *Desktop) assetPosterOnUI(key canvasPosterKey) *ui.Bitmap {
	if d.posterSource.assets.workspace == nil || !d.posterScopeCurrentOnUI(d.posterSource) {
		return nil
	}
	return d.canvasPosterBitmaps[key]
}

func assetPosterKey(row service.LibraryRow) canvasPosterKey {
	return canvasPosterKey{id: row.ID, isVideo: store.IsVideoFile(row.FilePath)}
}

const assetGridPosterMaxSide = 512

type assetPosterWell struct {
	key           canvasPosterKey
	width, height int
	contain       bool
}

type assetPosterPaint struct {
	keys       [canvasPosterLimit]canvasPosterKey
	len        int
	wells      map[ui.Element]assetPosterWell
	gridKeys   map[canvasPosterKey]canvasPosterKey
	gridDemand []canvasPosterKey
	grid       bool
}

func (paint *assetPosterPaint) mount(asset service.LibraryRow, contain bool, element ui.Element) {
	if paint.wells == nil {
		paint.wells = make(map[ui.Element]assetPosterWell)
	}
	paint.wells[element] = assetPosterWell{assetPosterKey(asset), asset.Width, asset.Height, contain}
	ui.OnCleanup(func() { delete(paint.wells, element) })
}

func (paint *assetPosterPaint) demand() []canvasPosterKey {
	if paint.grid {
		return paint.gridDemand
	}
	return paint.keys[:paint.len]
}

func (paint *assetPosterPaint) key(base canvasPosterKey) canvasPosterKey {
	if key, ok := paint.gridKeys[base]; ok {
		return key
	}
	return base
}

func assetGridPosterSide(well assetPosterWell, bounds ui.Rect, scale float32) uint16 {
	width, height := float64(bounds.W), float64(bounds.H)
	long := max(width, height)
	if well.width > 0 && well.height > 0 {
		sourceW, sourceH := float64(well.width), float64(well.height)
		fit := max(width/sourceW, height/sourceH)
		if well.contain {
			fit = min(width/sourceW, height/sourceH)
		}
		long = max(sourceW, sourceH) * fit
	}
	size := long * float64(scale)
	if !finiteCanvasValue(size) || size <= 0 {
		return canvasPosterMaxSide
	}
	// Buckets avoid re-fetches for a one-pixel layout change.
	return uint16(min(assetGridPosterMaxSide, 32*math.Ceil(size/32)))
}

func (paint *assetPosterPaint) collect(clip ui.Rect, scale float32) {
	type candidate struct {
		well   assetPosterWell
		bounds ui.Rect
	}
	var visible []candidate
	for element, well := range paint.wells {
		bounds := element.Bounds()
		if !well.key.isVideo && assetPosterOverlaps(bounds, clip) {
			visible = append(visible, candidate{well, bounds})
		}
	}
	slices.SortFunc(visible, func(a, b candidate) int {
		if order := cmp.Compare(a.bounds.Y, b.bounds.Y); order != 0 {
			return order
		}
		if order := cmp.Compare(a.bounds.X, b.bounds.X); order != 0 {
			return order
		}
		return cmp.Compare(a.well.key.id, b.well.key.id)
	})
	paint.len = 0
	paint.gridDemand = paint.gridDemand[:0]
	clear(paint.gridKeys)
	for _, entry := range visible {
		key := entry.well.key
		if paint.grid {
			if _, seen := paint.gridKeys[key]; seen {
				continue
			}
			key.gridSide = assetGridPosterSide(entry.well, entry.bounds, scale)
			if paint.gridKeys == nil {
				paint.gridKeys = make(map[canvasPosterKey]canvasPosterKey)
			}
			paint.gridKeys[entry.well.key] = key
			paint.gridDemand = append(paint.gridDemand, key)
			continue
		}
		paint.add(key, entry.bounds, clip)
		if paint.len == len(paint.keys) {
			break
		}
	}
}

func assetPosterOverlaps(bounds, clip ui.Rect) bool {
	return bounds.W > 0 && bounds.H > 0 && bounds.X < clip.X+clip.W && bounds.Y < clip.Y+clip.H &&
		bounds.X+bounds.W > clip.X && bounds.Y+bounds.H > clip.Y
}

func (paint *assetPosterPaint) add(key canvasPosterKey, bounds, clip ui.Rect) {
	if key.isVideo || paint.len == len(paint.keys) || bounds.W <= 0 || bounds.H <= 0 || clip.W <= 0 || clip.H <= 0 ||
		bounds.X >= clip.X+clip.W || bounds.Y >= clip.Y+clip.H ||
		bounds.X+bounds.W <= clip.X || bounds.Y+bounds.H <= clip.Y ||
		slices.Contains(paint.keys[:paint.len], key) {
		return
	}
	paint.keys[paint.len] = key
	paint.len++
}
