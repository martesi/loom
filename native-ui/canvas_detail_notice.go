package nativeui

import (
	"image"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const canvasDetailNoticeTitle = "Couldn’t show more image detail"
const canvasDetailNoticeReason = "Showing the available preview. Open the file to inspect the original."

type canvasDetailCompletion uint8

const (
	canvasDetailNone canvasDetailCompletion = iota
	canvasDetailReady
	canvasDetailFailed
)

type canvasDetailZoom struct {
	workspace *WorkspaceData
	viewport  service.Viewport
	notified  bool
}

func canvasPromotionDetailCompletion(work canvasPosterWork, result service.PreviewResult, pixels *image.RGBA, tiled, cropRejected bool) canvasDetailCompletion {
	if work.promotion == 0 || work.tier <= canvasPosterTier || work.compact || result.CleanupFailed ||
		result.Outcome == service.PreviewBusy || result.Outcome == service.PreviewCanceled {
		return canvasDetailNone
	}
	if tiled {
		return canvasDetailReady
	}
	if pixels == nil {
		if cropRejected || result.Outcome == service.PreviewFailed || result.Outcome == service.PreviewMiss {
			return canvasDetailFailed
		}
		return canvasDetailNone
	}
	if cropRejected {
		// A different verified rendition can still meet the physical
		// sampling request. Do not flag that as lower detail.
		crop, size := work.crop, pixels.Bounds().Size()
		rect := crop.pixels.Size()
		if rect.X == 0 || rect.Y == 0 ||
			int64(size.X)*int64(rect.X) < int64(min(rect.X, crop.output.X))*int64(crop.source.X) ||
			int64(size.Y)*int64(rect.Y) < int64(min(rect.Y, crop.output.Y))*int64(crop.source.Y) {
			return canvasDetailFailed
		}
	} else if result.Diagnostic.Present() && max(pixels.Bounds().Dx(), pixels.Bounds().Dy()) < work.tier {
		return canvasDetailFailed
	}
	return canvasDetailReady
}

func (d *Desktop) resetCanvasDetailNoticeOnUI() {
	d.canvasDetailZoom = canvasDetailZoom{}
	d.canvasDetailNotice = canvasPosterProjection{}
}

// Only Draw can accept the completion: it is the first place where the
// active DPR, geometry, viewport and retained bitmap all agree.
func (d *Desktop) applyPaintedCanvasDetailOnUI(projection canvasPosterProjection, detail canvasDetailCompletion) {
	zoom := &d.canvasDetailZoom
	if detail == canvasDetailNone || zoom.workspace == nil || zoom.workspace != d.workspace || zoom.viewport != projection.viewport {
		return
	}
	if detail == canvasDetailReady {
		if d.canvasDetailNotice == projection {
			d.canvasDetailNotice = canvasPosterProjection{}
		}
	} else if !zoom.notified {
		zoom.notified = true
		d.canvasDetailNotice = projection
	}
}

func (d *Desktop) visibleCanvasDetailNoticeOnUI() errorNoticeContent {
	n := d.canvasDetailNotice
	zoom := d.canvasDetailZoom
	if n.key.id == 0 || d.page != canvasPage || d.lightbox != nil || d.settingsOpen ||
		zoom.workspace == nil || zoom.workspace != d.workspace || !d.canvasPosterPromotionCurrentOnUI(n) {
		return errorNoticeContent{}
	}
	upgrade := d.canvasPosterPromotions[n.key]
	if upgrade == nil || upgrade.projection != n || d.canvasPosterBitmaps[n.key] == nil {
		return errorNoticeContent{}
	}
	return errorNoticeContent{title: canvasDetailNoticeTitle, reason: canvasDetailNoticeReason}
}

func (d *Desktop) dismissWorkspaceActionNoticeOnUI(restore bool) bool {
	if d.dismissWorkspaceRevealOnUI(restore) {
		return true
	}
	if d.visibleCanvasDetailNoticeOnUI().reason == "" {
		return false
	}
	d.canvasDetailNotice = canvasPosterProjection{}
	if restore {
		d.canvasHost.Focus(ui.FocusOptions{PreventScroll: true})
	}
	return true
}
