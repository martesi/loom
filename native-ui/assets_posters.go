package nativeui

import (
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
}

func (d *Desktop) currentAssetPosterScopeOnUI() assetPosterScope {
	return assetPosterScope{d.workspace, d.assetFolder, d.paletteContextRevision}
}

func (d *Desktop) posterScopeCurrentOnUI(scope posterScope) bool {
	if d.closed || d.loading || d.cacheInvalidating || d.workspace == nil {
		return false
	}
	if scope.lightbox != nil {
		return d.lightbox == scope.lightbox && d.lightbox.repository == d.workspace &&
			d.lightbox.info && d.lightbox.position.id == scope.slide
	}
	if d.lightbox != nil {
		return false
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
	return canvasPosterKey{row.ID, store.IsVideoFile(row.FilePath)}
}

type assetPosterPaint struct {
	keys [canvasPosterLimit]canvasPosterKey
	len  int
}

func (paint *assetPosterPaint) add(key canvasPosterKey, bounds, clip ui.Rect) {
	if paint.len == len(paint.keys) || bounds.W <= 0 || bounds.H <= 0 || clip.W <= 0 || clip.H <= 0 ||
		bounds.X >= clip.X+clip.W || bounds.Y >= clip.Y+clip.H ||
		bounds.X+bounds.W <= clip.X || bounds.Y+bounds.H <= clip.Y ||
		slices.Contains(paint.keys[:paint.len], key) {
		return
	}
	paint.keys[paint.len] = key
	paint.len++
}
