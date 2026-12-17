package nativeui

import (
	"fmt"
	"reflect"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

// Keep search and filter updates out of the results tree's structural key.
// The existing GridView and the List's keyed rows reuse surviving assets.
func (d *Desktop) renderRetainedFloatingAssetResults(data *WorkspaceData, actions workspaceActions, current func() workspaceActions, theme *ui.Theme) {
	rows := ui.NewMemoFunc(func() []service.LibraryRow {
		actions.ReadAssetBrowse()
		assets, indices, _ := assetNavigatorRows(data, current())
		var visible []service.LibraryRow
		for i := range indices {
			visible = append(visible, assets[i])
		}
		return visible
	}, func(a, b []service.LibraryRow) bool { return reflect.DeepEqual(a, b) })

	renderEmpty := func(gallery bool) {
		type emptyState struct {
			empty, hasAssets, search bool
			status                   assetStatusMode
			availability             assetAvailabilityFilter
			pairing                  assetPairingFilter
			tag                      int
		}
		ui.DynamicOn(func() emptyState {
			if len(rows.Get()) != 0 {
				return emptyState{}
			}
			browse := actions.ReadAssetBrowse()
			return emptyState{true, len(data.assetSnapshot(browse.status)) != 0, browse.search != "",
				browse.status, browse.availability, browse.pairing, browse.tag}
		}, func(state emptyState) {
			if state.empty {
				count := 0
				if state.hasAssets {
					count = 1
				}
				content := func() { renderAssetEmptyStatus(ui.Untrack(current), s.Palette.TextMuted, count, 0) }
				if gallery {
					ui.Column().Style(s.Width(s.Fill), s.Padding(10)).Children(content)
				} else {
					content()
				}
			}
		})
	}

	type layout struct {
		gallery bool
		options assetGalleryOptions
		reveal  uint64
	}
	listScroll, gridScroll := ui.NewScrollState(), ui.NewScrollState()
	var lastReveal int64
	var revealSequence uint64
	ui.DynamicOn(func() layout {
		browse := actions.ReadAssetBrowse()
		if browse.drawerRevealID > 0 && browse.drawerRevealID != lastReveal {
			revealSequence++
		}
		lastReveal = browse.drawerRevealID
		return layout{browse.gallery, browse.options, revealSequence}
	}, func(shape layout) {
		view := d.drawerAssetBrowseActions(ui.Untrack(current), theme)
		// A locate/import/rename may ask for explicit focus. Treat that as
		// one structural event, not an ordinary filter or poster refresh.
		view.GalleryOptions = shape.options
		// Retained rows outlive the palette context revision. Take a fresh
		// fenced demand action when the still-mounted surface paints.
		workspace, generation := d.workspace, d.generation
		view.SetAssetsPosters = func(keys []canvasPosterKey) {
			if d.workspace == workspace && d.generation == generation && d.drawerAssetsVisibleOnUI() &&
				d.assetGallery == shape.gallery && (!shape.gallery || d.galleryOptions == shape.options) {
				if demand := d.drawerPosterDemandActionOnUI(); demand != nil {
					demand(keys)
				}
			}
		}
		if shape.gallery {
			renderEmpty(true)
			renderAssetGalleryItems(rows.Get, 0, view, theme, previewPane{}, gridScroll)
			return
		}
		paint := &assetPosterPaint{}
		list := ui.ScrollView().Key("drawer-assets").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).
			Focusable().Role(ui.RoleRegion).Label("Asset list")
		observeAssetPostersWithScroll(list, view, paint, listScroll)
		list.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(6)).Children(func() {
				renderEmpty(false)
				ui.For(rows.Get, func(row service.LibraryRow) int64 { return row.ID }, func(row service.LibraryRow) {
					renderAssetListRow(row, false, false, view, theme, previewPane{}, paint)
				})
			})
		})
	})

	// Match the panel's inside corners without clipping its popovers.
	c := ui.Current()
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5), s.Align(s.Center), s.Padding(7, 12),
		s.MinHeight(33), s.NoShrink(true), s.Radius(0, 0, 15, 15),
		s.Background(func() s.Color { return c.Theme().Surface.Alpha(.9) }), s.BorderWidth(1, 0, 0),
		s.BorderColor(func() s.Color { return c.Theme().Border })).Children(func() {
		ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				n := len(rows.Get())
				if n == 1 {
					return "1 asset"
				}
				return fmt.Sprintf("%d assets", n)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Text("·").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted)).AccessHidden(true)
			ui.Text(func() string { return fmt.Sprintf("%d selected", len(actions.ReadDrawerSelection())) }).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		ui.Show(func() bool { return len(rows.Get()) != 0 }, func() {
			ui.Box().Style(s.Grow(1))
			ui.ButtonBase().Label("Select all results").Style(s.Padding(2, 0), s.Hover(s.TextColor(s.Palette.Accent))).Children(func() {
				ui.Text("Select all results").Style(s.FontSize(11), s.FontWeight(500), s.Underline(true))
			}).OnClick(func() { d.runOnUI(func() { d.selectAllDrawerAssetsOnUI() }) })
		})
	})
}
