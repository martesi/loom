package nativeui

import (
	"image"
	"image/draw"
	"math"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"loom/internal/service"
	"loom/internal/store"
)

func (d *Desktop) selectedAssetIsVideo() bool {
	if d.workspace == nil || d.selectedID <= 0 {
		return false
	}
	if d.page == canvasPage {
		asset, ok := lightboxAsset(d.workspace, d.selectedID)
		return ok && store.IsVideoFile(asset.FilePath)
	}
	for _, asset := range d.assetSelectionRowsOnUI() {
		if asset.ID == d.selectedID {
			return store.IsVideoFile(asset.FilePath)
		}
	}
	return false
}

func (d *Desktop) ensurePreviewBitmap() {
	if d.previewBitmap != nil {
		return
	}
	d.previewPixels = image.NewRGBA(image.Rect(0, 0, previewBitmapSide, previewBitmapSide))
	d.previewBitmap = ui.NewBitmap(d.previewPixels)
}

func (d *Desktop) clearPreviewBitmap() {
	if d.previewBitmap == nil || d.previewPixels == nil {
		return
	}
	clear(d.previewPixels.Pix)
	d.previewBitmap.Update(d.previewPixels)
}

func (d *Desktop) applyPreview(identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
	if state == previewViewReady {
		result.Image = prepareAssetPreview(result.Image)
	}
	d.runOnUI(func() { d.applyPreviewOnUI(identity, result, err, state) })
}

func (d *Desktop) applyPreviewOnUI(identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
	d.stateMu.Lock()
	closed := d.closed
	d.stateMu.Unlock()
	if closed {
		return
	}
	isVideo := d.selectedAssetIsVideo()
	if d.preview != nil {
		d.preview.mu.Lock()
	}
	current := d.preview != nil && d.preview.matchesLocked(identity)
	if d.preview != nil {
		d.preview.mu.Unlock()
	}
	if !current || d.workspace == nil || d.workspace.Repository.Path != identity.repository ||
		d.assetStatusVersion != identity.assetStatusVersion || d.page != assetsPage ||
		d.selectedID != identity.imageID || identity.isVideo != isVideo || identity.tier != previewTierForMedia(isVideo) {
		return
	}
	d.ensurePreviewBitmap()
	d.previewStatus = previewViewState{Kind: state}
	switch state {
	case previewViewReady:
		pixels, ok := result.Image.(*image.RGBA)
		if !ok || pixels == nil || pixels.Bounds() != image.Rect(0, 0, previewBitmapSide, previewBitmapSide) {
			d.previewStatus = previewViewState{Kind: previewViewFailed}
			break
		}
		copy(d.previewPixels.Pix, pixels.Pix)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewMiss:
		d.previewStatus.Text = "No preview is available. Rescan to refresh the source."
		if identity.isVideo {
			d.previewStatus.Text = "Video previews are unavailable."
		}
		clear(d.previewPixels.Pix)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewBusy:
		d.previewStatus.Text = "The preview is busy. Switch assets and return here to retry."
		clear(d.previewPixels.Pix)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewUnsupported:
		d.previewStatus.Text = "Previews are unavailable on this platform."
		clear(d.previewPixels.Pix)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewFailed:
		d.previewStatus.Text = "The preview could not be opened."
		clear(d.previewPixels.Pix)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewIdle:
		d.previewStatus.Text = ""
	}
}

func prepareAssetPreview(src image.Image) image.Image {
	if src == nil || src.Bounds().Empty() {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, previewBitmapSide, previewBitmapSide))
	bounds := src.Bounds()
	scale := math.Min(float64(dst.Bounds().Dx())/float64(bounds.Dx()), float64(dst.Bounds().Dy())/float64(bounds.Dy()))
	w := max(1, int(math.Round(float64(bounds.Dx())*scale)))
	h := max(1, int(math.Round(float64(bounds.Dy())*scale)))
	dx := (dst.Bounds().Dx() - w) / 2
	dy := (dst.Bounds().Dy() - h) / 2
	xdraw.BiLinear.Scale(dst, image.Rect(dx, dy, dx+w, dy+h), src, bounds, draw.Src, nil)
	return dst
}
