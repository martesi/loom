package nativeui

import (
	"maps"
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

type desktopSurface struct {
	workspace   *WorkspaceData
	page        workspacePage
	loading     bool
	mode        string
	modeCommand uint64
	reconcile   bool
}

type desktopLanding struct {
	recent  []repoapp.Repository
	error   string
	loading bool
}

func sameDesktopLanding(a, b desktopLanding) bool {
	return a.error == b.error && a.loading == b.loading && slices.Equal(a.recent, b.recent)
}

type desktopPosters struct {
	revision uint64
	bitmaps  map[canvasPosterKey]*ui.Bitmap
}

type desktopPaletteSnapshot struct {
	open, loading      bool
	owner, request     uint64
	resultCount        int
	assetError, notice string
}

func (d *Desktop) desktopPaletteSnapshotOnUI() desktopPaletteSnapshot {
	if !d.palette.Open {
		return desktopPaletteSnapshot{}
	}
	search := &d.paletteAssetSearch
	return desktopPaletteSnapshot{open: true, loading: search.loading, owner: d.paletteContextRevision,
		request: search.requestID, resultCount: search.total, assetError: search.errorText, notice: d.paletteNotice()}
}

// Route changes unmount the old page. Landing updates keep the window and its
// shortcuts mounted. Canvas gestures and viewport changes keep their own host.
type desktopPresentation struct {
	context      *ui.Context
	surface      *ui.Signal[desktopSurface]
	landing      *ui.Signal[desktopLanding]
	lastSurface  desktopSurface
	lastLanding  desktopLanding
	posters      *ui.Signal[desktopPosters]
	lastPosters  uint64
	canvas       *ui.Signal[canvasFrameState]
	lastCanvas   canvasFrameState
	lightbox     *ui.Signal[*lightboxState]
	lastLightbox *lightboxState
	drawers      *ui.Signal[canvasDrawerView]
	lastDrawers  canvasDrawerView
	palette      *ui.Signal[desktopPaletteSnapshot]
	lastPalette  desktopPaletteSnapshot
}

func (d *Desktop) desktopLandingOnUI() desktopLanding {
	return desktopLanding{slices.Clone(d.recent), d.displayErrorText(), d.loading}
}

func (d *Desktop) viewPresentation() {
	c := ui.Current()
	var p *desktopPresentation
	d.runOnUI(func() {
		initial := d.desktopSurfaceOnUI()
		landing := d.desktopLandingOnUI()
		canvas := d.canvasFrameOnUI()
		drawers := d.canvasDrawerViewOnUI()
		palette := d.desktopPaletteSnapshotOnUI()
		p = &desktopPresentation{
			context: c, surface: ui.NewSignal(initial), lastSurface: initial,
			landing: ui.NewSignalFunc(landing, sameDesktopLanding), lastLanding: landing,
			posters: ui.NewSignalFunc(desktopPosters{d.canvasPosterRevision, maps.Clone(d.canvasPosterBitmaps)},
				func(a, b desktopPosters) bool { return a.revision == b.revision }),
			lastPosters: d.canvasPosterRevision,
			canvas:      ui.NewSignalFunc(canvas, func(a, b canvasFrameState) bool { return reflect.DeepEqual(a, b) }), lastCanvas: canvas,
			lightbox: ui.NewSignal(d.lightbox), lastLightbox: d.lightbox,
			drawers: ui.NewSignal(drawers), lastDrawers: drawers,
			palette: ui.NewSignal(palette), lastPalette: palette,
		}
		if d.presentations == nil {
			d.presentations = make(map[*desktopPresentation]struct{})
		}
		d.presentations[p] = struct{}{}
		if d.assetDetailsScroll == nil {
			d.assetDetailsScroll, d.canvasRelScroll = ui.NewScrollState(), ui.NewScrollState()
		}
	})
	ui.OnCleanup(func() {
		d.runOnUI(func() { delete(d.presentations, p) })
	})
	ui.DynamicOn(p.surface.Get, func(surface desktopSurface) {
		d.runOnUI(func() { d.viewOnUI(nativeQuestionMark, p) })
	})
	ui.DynamicOn(p.lightbox.Get, func(lightbox *lightboxState) {
		if lightbox != nil {
			d.runOnUI(d.renderLightbox)
		}
	})
	ui.DynamicOn(func() bool { return p.palette.Get().open }, func(open bool) {
		if open {
			commandPalette(&d.palette, func(query string) (CommandPaletteData, CommandPaletteActions) {
				p.palette.Get()
				var data CommandPaletteData
				var actions CommandPaletteActions
				d.runOnUI(func() { data, actions = d.commandPaletteSourceOnUI(query) })
				return data, actions
			}, d.runOnUI)
		}
	})
}

func (d *Desktop) desktopSurfaceOnUI() desktopSurface {
	surface := desktopSurface{workspace: d.workspace, page: d.page, loading: d.loading,
		modeCommand: d.modeCommandID, reconcile: d.modeReconciliationRequired}
	if d.workspace != nil {
		surface.mode = d.workspace.Mode
	}
	return surface
}

// Queue only changed projections. Post flushes reactive callbacks after uiMu
// has been released, including when the dispatch began off the window thread.
func (d *Desktop) publishDesktopPresentationOnUI() {
	if len(d.presentations) == 0 {
		return
	}
	surface := d.desktopSurfaceOnUI()
	canvas := d.canvasFrameOnUI()
	drawers := d.canvasDrawerViewOnUI()
	palette := d.desktopPaletteSnapshotOnUI()
	for p := range d.presentations {
		landing := p.lastLanding
		if surface.workspace == nil {
			landing = d.desktopLandingOnUI()
		}
		postersChanged := p.lastPosters != d.canvasPosterRevision
		if surface == p.lastSurface && sameDesktopLanding(landing, p.lastLanding) && !postersChanged && reflect.DeepEqual(canvas, p.lastCanvas) && d.lightbox == p.lastLightbox && drawers == p.lastDrawers && palette == p.lastPalette {
			continue
		}
		p.lastSurface, p.lastLanding, p.lastCanvas = surface, landing, canvas
		p.lastLightbox = d.lightbox
		p.lastDrawers = drawers
		p.lastPalette = palette
		lightbox := p.lastLightbox
		var posters desktopPosters
		if postersChanged {
			p.lastPosters = d.canvasPosterRevision
			posters = desktopPosters{d.canvasPosterRevision, maps.Clone(d.canvasPosterBitmaps)}
		}
		d.deferUIEffect(func() {
			p.context.Post(func() {
				if postersChanged {
					p.posters.Set(posters)
				}
				p.canvas.Set(canvas)
				p.landing.Set(landing)
				p.surface.Set(surface)
				p.lightbox.Set(lightbox)
				p.drawers.Set(drawers)
				p.palette.Set(palette)
			})
		})
	}
}
