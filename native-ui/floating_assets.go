package nativeui

import (
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"maps"
	"slices"
	"sort"
	"time"
)

const floatingAssetsWidth = 264

// Glyph geometry follows Stitch Floating Assets B Interior 2.
var (
	floatingListIcon       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6h16M4 12h16M4 18h16"/></svg>`))
	floatingGridIcon       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6a2 2 0 012-2h2a2 2 0 012 2v2a2 2 0 01-2 2H6a2 2 0 01-2-2V6zM14 6a2 2 0 012-2h2a2 2 0 012 2v2a2 2 0 01-2 2h-2a2 2 0 01-2-2V6zM4 16a2 2 0 012-2h2a2 2 0 012 2v2a2 2 0 01-2 2H6a2 2 0 01-2-2v-2zM14 16a2 2 0 012-2h2a2 2 0 012 2v2a2 2 0 01-2 2h-2a2 2 0 01-2-2v-2z"/></svg>`))
	floatingFilterIcon     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3 5h18l-7 8v5l-4 2v-7L3 5z"/></svg>`))
	floatingRowActionsIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="#000"><circle cx="5" cy="12" r="1.75"/><circle cx="12" cy="12" r="1.75"/><circle cx="19" cy="12" r="1.75"/></svg>`))
)

func drawFloatingAssetIcon(p *ui.Painter, b ui.Rect, icon *ui.SVG, size float32, ink s.Color) {
	p.Icon(icon, ui.Rect{X: b.X + (b.W-size)/2, Y: b.Y + (b.H-size)/2, W: size, H: size}, ink)
}

type floatingAssetsPathCopy struct {
	generation, revision, sequence uint64
}

type floatingAssetsState struct {
	pathCopy    floatingAssetsPathCopy
	trigger     ui.Element
	peek        bool
	hovered     bool
	assetMenu   *ui.Signal[bool]
	cancelLeave func()
	tags        map[string]bool
	tagRevision uint64
}

func (d *Desktop) closeFloatingAssets() {
	d.runOnUI(func() { d.setCanvasDrawerOpenOnUI(false, false) })
}

func (d *Desktop) updateFloatingAssetsLeave(c *ui.Context) {
	if d.floatingAssetsPathCopyHeld() {
		return
	}
	drawers := &d.canvasDrawers
	f := &drawers.floating
	if f.cancelLeave != nil {
		f.cancelLeave()
		f.cancelLeave = nil
	}
	if !f.peek || f.hovered || f.assetMenu != nil {
		return
	}
	f.cancelLeave = c.After(220*time.Millisecond, func() {
		d.runOnUI(func() {
			f.cancelLeave = nil
			if f.peek && !f.hovered && f.assetMenu == nil {
				drawers.assetsOpen = false
				d.syncCanvasDrawersOnUI()
				f.peek = false
				d.bumpPaletteContextOnUI()
			}
		})
	})
}

func (d *Desktop) floatingAssetsPathCopyScope() floatingAssetsPathCopy {
	return floatingAssetsPathCopy{d.generation, d.assetFileActionRevision, d.clipboardCopySequence}
}

func (d *Desktop) floatingAssetsPathCopyHeld() bool {
	hold := d.canvasDrawers.floating.pathCopy
	return hold.sequence != 0 && hold == d.floatingAssetsPathCopyScope()
}

// Leaving the peek menu while its accepted copy checks the source should
// not dismiss the drawer; explicit closure and newer scopes still win.
func (d *Desktop) holdFloatingAssetsForPathCopy(c *ui.Context, drawer bool) func() {
	f := &d.canvasDrawers.floating
	if !drawer || extendedWorkspace || !f.peek {
		return func() {}
	}
	hold := d.floatingAssetsPathCopyScope()
	f.pathCopy = hold
	if f.cancelLeave != nil {
		f.cancelLeave()
		f.cancelLeave = nil
	}
	return func() {
		if f.pathCopy == hold {
			f.pathCopy = floatingAssetsPathCopy{}
			d.updateFloatingAssetsLeave(c)
		}
	}
}

// An asset menu can extend beyond the drawer. Keep the hovered drawer
// mounted until its menu closes so actions and the focus target survive.
func (d *Desktop) holdFloatingAssetsForMenu(open *ui.Signal[bool]) {
	c := ui.Current()
	f := &d.canvasDrawers.floating
	release := func() {
		if f.assetMenu == open {
			f.assetMenu = nil
			d.updateFloatingAssetsLeave(c)
		}
	}
	ui.Watch(open.Get, func(shown, _ bool) {
		if shown {
			f.assetMenu = open
			d.updateFloatingAssetsLeave(c)
		} else {
			release()
		}
	})
	ui.OnCleanup(release)
}

// Keep a peek independent of explicit opening: moving across the gap or
// entering on the way to a click must not take focus or toggle it shut.
func (d *Desktop) floatingAssetsHover() func(bool) {
	c := ui.Current()
	drawers := &d.canvasDrawers
	f := &drawers.floating
	return func(in bool) {
		f.hovered = in
		d.updateFloatingAssetsLeave(c)
		if in && !drawers.assetsOpen {
			d.runOnUI(func() {
				if d.canSelectActiveSurfaceOnUI() && !d.focusCanvas && d.canvasDrawersAvailableOnUI() {
					drawers.assetsOpen = true
					f.peek = true
					d.bumpPaletteContextOnUI()
				}
			})
		}
	}
}

// Keep the trigger mounted when the panel changes. Remounting under a
// stationary pointer would synthesize a fresh enter and undo click-close.
func (d *Desktop) renderFloatingTrigger(visible func() bool) {
	c := ui.Current()
	drawers := &d.canvasDrawers
	f := &drawers.floating
	ui.ButtonBase().Label("Assets").Children(func() {
		ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(14), s.Height(14)).Draw(func(p *ui.Painter, b ui.Rect) { p.Icon(panelLeftIcon, b, p.Theme().Text) })
			ui.Text("Assets").Style(s.FontSize(12), s.FontWeight(600))
		})
	}).Key("floating-trigger").Role(ui.RoleToggleButton).Checked(visible).Ref(&f.trigger).
		Style(s.Position(s.Absolute), s.Left(16), s.Top(14), s.ZIndex(35), s.Height(32), s.Justify(s.Center), s.Padding(0, 12), s.FontSize(12), s.Radius(16), s.BorderWidth(1), s.BorderColor(func() s.Color { return c.Theme().Border }), s.Background(func() s.Color { return c.Theme().Background }),
			s.Dynamic(func() s.Attr {
				return s.Checked(s.Background(canvasPrimarySoft(c.Theme())), s.TextColor(s.Palette.Accent))
			})).
		OnHover(d.floatingAssetsHover()).OnClick(func() {
		d.runOnUI(func() { d.setCanvasDrawerOpenOnUI(false, !drawers.assetsOpen || f.peek) })
	})
}
func (d *Desktop) renderFloatingAssets(content func()) {
	c := ui.Current()
	drawers := &d.canvasDrawers
	if !drawers.assetsVisible {
		return
	}
	const left, top = 16, 54
	height := func() float32 { return c.Size().Get().Height - top - 16 }
	panel := ui.Column().Key("floating-assets").Style(s.Position(s.Absolute), s.ZIndex(34), s.Left(left), s.Top(top), s.Width(floatingAssetsWidth), s.Height(height), s.Background(func() s.Color { return c.Theme().Background }), s.BorderWidth(1), s.BorderColor(func() s.Color { return c.Theme().Border }), s.Radius(16), s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(0, 0, 0, .16)})).OnHover(d.floatingAssetsHover())
	panel.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(38), s.Padding(0, 12), s.Gap(4), s.Align(s.Center), s.BorderWidth(0, 0, 1), s.BorderColor(func() s.Color { return c.Theme().Border })).Children(func() {
			ui.Text("Assets").Style(s.FontSize(12), s.FontWeight(600))
			ui.Spacer().Style(s.Grow(1))
			ui.Button("×").Label("Close Assets").Style(s.Width(24), s.Height(24), s.Padding(0), s.Radius(6)).OnClick(d.closeFloatingAssets)
		})
		content()
	})
}

func floatingFilterCount(a workspaceActions) int {
	n := len(a.TagFilterCatalog.selected)
	if a.AssetStatus != assetStatusActive {
		n++
	}
	if a.PairingFilter != pairingAll {
		n++
	}
	if a.AvailabilityFilter != availabilityAllActive {
		n++
	}
	return n
}

func (d *Desktop) renderFloatingAssetControls(a workspaceActions, current func() workspaceActions, _ *ui.Theme) {
	open := ui.NewSignal(false)
	tagPage := ui.NewSignal(0)
	read := func() workspaceActions {
		if a.ReadAssetBrowse != nil {
			a.ReadAssetBrowse()
		}
		return current()
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Padding(0, 10), s.Align(s.Center), s.Gap(6), s.BorderWidth(0, 0, 1), s.BorderColor(s.Palette.Border)).Children(func() {
		search := renderAssetSearch(a).Placeholder("Search assets")
		search.Style(s.Height(28), s.Padding(0, 7), s.Radius(8), s.FontSize(12))
		search.OnShortcut(0, ui.KeyEscape, d.closeFloatingAssets)
		filter := ui.ButtonBase().Label("Filter assets").Expanded(open).Style(s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		filter.Description(func() string {
			if n := floatingFilterCount(read()); n > 0 {
				return fmt.Sprintf("Extra filters: %d", n)
			}
			return "Active assets"
		})
		filter.OnClick(func() { open.Set(!open.Get()) })
		filter.Draw(func(p *ui.Painter, b ui.Rect) {
			drawFloatingAssetIcon(p, b, floatingFilterIcon, 14, p.Theme().Text)
		})
		filter.Children(func() {
			ui.Dynamic(func() {
				if n := floatingFilterCount(read()); n > 0 {
					ui.Textf("%d", n).Label("Extra filters").Style(s.Position(s.Absolute), s.Right(-4), s.Top(-4), s.FontSize(10), s.Padding(1, 4), s.Radius(8), s.Background(s.Palette.Accent), s.TextColor(s.Palette.Background)).IgnoreInput(true)
				}
			})
		})
		ui.Popover(filter, open, func(panel ui.Element) {
			panel.Role(ui.RoleDialog).Label("Asset filters").Style(s.Width(264), s.MaxHeight(360), s.Padding(10), s.Radius(14), s.Translate(0, -5))
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(328)).Children(func() {
				ui.Dynamic(func() { d.renderFilterChips(read(), func() { open.Set(false) }, tagPage) })
			})
		}, ui.Placement{Side: ui.SideRight, Offset: 70, EdgeMargin: 8})
		// Keep the buttons mounted as the query, layout and selection change.
		ui.Row().Role(ui.RoleGroup).Label("Asset view").Style(s.Padding(2), s.Radius(7), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			for _, item := range []struct {
				label   string
				icon    *ui.SVG
				gallery bool
			}{{"Asset list view", floatingListIcon, false}, {"Asset gallery view", floatingGridIcon, true}} {
				selected := func() bool { return read().AssetGallery == item.gallery }
				ui.ButtonBase().Role(ui.RoleToggleButton).Label(item.label).Tooltip(item.label).Checked(selected).
					Style(s.Width(20), s.Height(20), s.Align(s.Center), s.Justify(s.Center), s.Radius(5), s.Checked(s.Background(s.Palette.Background)), s.Hover(s.Background(s.Palette.SurfaceHover))).
					Draw(func(p *ui.Painter, b ui.Rect) {
						ink := p.Theme().TextMuted
						if selected() {
							ink = p.Theme().Text
						}
						drawFloatingAssetIcon(p, b, item.icon, 12, ink)
					}).OnClick(func() { a.SetAssetGallery(item.gallery) })
			}
		})
	})
}

func (d *Desktop) renderFilterChips(a workspaceActions, close func(), tagPage *ui.Signal[int]) {
	c := ui.Current()
	soft := func() s.Color { return canvasPrimarySoft(c.Theme()) }
	accent := func() s.Color {
		theme := c.Theme()
		if theme.Dark {
			return theme.AccentHover
		}
		return theme.Accent
	}
	workspace, generation := d.workspace, d.generation
	change := func(tag string, clear bool) {
		d.runOnUI(func() {
			if workspace != d.workspace || generation != d.generation || !d.drawerAssetsVisibleOnUI() || d.loading {
				return
			}
			f := &d.canvasDrawers.floating
			if clear {
				// Clear resets the Filter A groups, not the separate search field.
				f.tags = nil
				d.pairingFilter = pairingAll
				d.availabilityFilter = availabilityAllActive
				d.setAssetStatusOnUI(assetStatusActive)
			} else {
				next := maps.Clone(f.tags)
				if next == nil {
					next = make(map[string]bool)
				}
				if next[tag] {
					delete(next, tag)
				} else {
					next[tag] = true
				}
				f.tags = next
			}
			f.tagRevision++
			d.bumpPaletteContextOnUI()
			d.pruneDrawerAssetSelectionOnUI()
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text("Filters").Style(s.FontSize(12), s.FontWeight(600))
			if count := floatingFilterCount(a); count > 0 {
				ui.Textf("%d active", count).Style(s.FontSize(10), s.FontWeight(600), s.TextColor(accent),
					s.Background(soft), s.Padding(2, 6), s.Radius(99))
			}
			ui.Box().Style(s.Grow(1))
			ui.ButtonBase().Label("Clear filters").Style(s.Height(26), s.Padding(0, 6), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover))).
				OnClick(func() { tagPage.Set(0); change("", true) }).Children(func() {
				ui.Text("Clear filters").Style(s.FontSize(11), s.TextColor(accent))
			})
			ui.ButtonBase().Label("Close filters").Style(s.Width(24), s.Height(24), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover))).
				OnClick(close).Draw(func(p *ui.Painter, b ui.Rect) {
				drawFloatingAssetIcon(p, b, cancelLinkIcon, 14, p.Theme().TextMuted)
			})
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return c.Theme().Border }))
		group := func(name string, items func()) {
			ui.Text(name).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
			ui.Row().Role(ui.RoleGroup).Label(name).Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4)).Children(items)
		}
		chip := func(label string, active bool, run func()) {
			b := ui.Button(label).Role(ui.RoleToggleButton).Checked(active).Style(s.MaxWidth(222), s.Height(26), s.Padding(0, 8), s.FontSize(11), s.Radius(8), s.Background(func() s.Color { return c.Theme().Background }), s.BorderWidth(1), s.BorderColor(func() s.Color { return c.Theme().Border })).OnClick(run)
			if active {
				b.Style(s.Background(soft), s.TextColor(accent))
			}
		}
		group("Asset Status", func() {
			for _, status := range []assetStatusMode{assetStatusActive, assetStatusArchived, assetStatusTrashed} {
				chip(status.label(), a.AssetStatus == status, func() { tagPage.Set(0); a.SetAssetStatus(status) })
			}
		})
		group("Relationships", func() {
			for i, label := range []string{"All", "Paired", "Unpaired"} {
				v := []assetPairingFilter{pairingAll, pairingPaired, pairingUnpaired}[i]
				chip(label, a.PairingFilter == v, func() { a.SetPairingFilter(v) })
			}
		})
		group("Source availability", func() {
			for i, label := range []string{"All", "Has source", "No source"} {
				v := []assetAvailabilityFilter{availabilityAllActive, availabilityPresent, availabilityMissingActive}[i]
				chip(label, a.AvailabilityFilter == v, func() { a.SetAvailabilityFilter(v) })
			}
		})
		const pageSize = assetTagPageSize
		options := a.TagFilterCatalog.options
		pages := max(1, (len(options)+pageSize-1)/pageSize)
		page := min(tagPage.Get(), pages-1)
		if pages > 1 {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button("Previous tags").Label("Previous tags").Disabled(page == 0).OnClick(func() { tagPage.Set(page - 1) })
				ui.Textf("%d / %d", page+1, pages)
				ui.Button("Next tags").Label("Next tags").Disabled(page+1 == pages).OnClick(func() { tagPage.Set(page + 1) })
			})
		}
		group("Tags", func() {
			first, last := page*pageSize, min(len(options), (page+1)*pageSize)
			// Keep active filters removable even if they aren't on this page.
			for _, tag := range slices.Sorted(maps.Keys(a.TagFilterCatalog.selected)) {
				i := sort.Search(len(options), func(i int) bool { return options[i].name >= tag })
				label := assetTagDisplayName(tag)
				if i < len(options) && options[i].name == tag {
					if i >= first && i < last {
						continue
					}
					label = options[i].display
				}
				chip(label, true, func() { change(tag, false) })
			}
			for _, opt := range options[first:last] {
				chip(opt.display, a.TagFilterCatalog.selected[opt.name], func() { change(opt.name, false) })
			}
		})
	})
}
