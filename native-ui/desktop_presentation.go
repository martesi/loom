package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

type desktopSurface struct {
	workspace *WorkspaceData
	page      workspacePage
}

type desktopLanding struct {
	recent  []repoapp.Repository
	error   string
	loading bool
}

func sameDesktopLanding(a, b desktopLanding) bool {
	return a.error == b.error && a.loading == b.loading && slices.Equal(a.recent, b.recent)
}

// Route changes unmount the old page. Landing updates keep the window and its
// shortcuts mounted. Canvas gestures and viewport changes keep their own host.
type desktopPresentation struct {
	context     *ui.Context
	surface     *ui.Signal[desktopSurface]
	landing     *ui.Signal[desktopLanding]
	lastSurface desktopSurface
	lastLanding desktopLanding
}

func (d *Desktop) desktopLandingOnUI() desktopLanding {
	return desktopLanding{slices.Clone(d.recent), d.displayErrorText(), d.loading}
}

func (d *Desktop) viewPresentation() {
	c := ui.Current()
	var p *desktopPresentation
	d.runOnUI(func() {
		initial := desktopSurface{d.workspace, d.page}
		landing := d.desktopLandingOnUI()
		p = &desktopPresentation{
			context: c, surface: ui.NewSignal(initial), lastSurface: initial,
			landing: ui.NewSignalFunc(landing, sameDesktopLanding), lastLanding: landing,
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
		d.runOnUI(func() { d.viewOnUI(nativeQuestionMark, p.landing) })
	})
}

// Queue only changed projections. Post flushes reactive callbacks after uiMu
// has been released, including when the dispatch began off the window thread.
func (d *Desktop) publishDesktopPresentationOnUI() {
	if len(d.presentations) == 0 {
		return
	}
	surface := desktopSurface{d.workspace, d.page}
	for p := range d.presentations {
		landing := p.lastLanding
		if surface.workspace == nil {
			landing = d.desktopLandingOnUI()
		}
		if surface == p.lastSurface && sameDesktopLanding(landing, p.lastLanding) {
			continue
		}
		p.lastSurface, p.lastLanding = surface, landing
		d.deferUIEffect(func() {
			p.context.Post(func() {
				p.landing.Set(landing)
				p.surface.Set(surface)
			})
		})
	}
}
