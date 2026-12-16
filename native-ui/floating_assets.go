package nativeui

import (
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"maps"
	"time"
)

const floatingAssetsWidth = 264

// Glyph geometry follows Stitch Floating Assets B Interior 2.
var (
	floatingGripIcon       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" fill="#000"><circle cx="5" cy="4" r="1.2"/><circle cx="11" cy="4" r="1.2"/><circle cx="5" cy="8" r="1.2"/><circle cx="11" cy="8" r="1.2"/><circle cx="5" cy="12" r="1.2"/><circle cx="11" cy="12" r="1.2"/></svg>`))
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
	position    ui.Point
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
	if !f.peek || f.hovered || f.assetMenu != nil || drawers.assetsPinned {
		return
	}
	f.cancelLeave = c.After(220*time.Millisecond, func() {
		d.runOnUI(func() {
			f.cancelLeave = nil
			if f.peek && !f.hovered && f.assetMenu == nil && !drawers.assetsPinned {
				drawers.assetsOpen = false
				d.syncCanvasDrawersOnUI()
				f.peek = false
				d.bumpPaletteContextOnUI()
			}
		})
	})
}

func (d *Desktop) floatingAssetsPathCopyScope() floatingAssetsPathCopy {
	return floatingAssetsPathCopy{d.generation, d.paletteContextRevision, d.clipboardCopySequence}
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
	f := &drawers.floating
	if !drawers.assetsVisible {
		return
	}
	if f.position.X == 0 {
		f.position = ui.Point{X: 16, Y: 54}
	}
	pos := ui.NewSignal(f.position)
	clamp := func(p ui.Point) ui.Point {
		size := c.Size().Get()
		return ui.Point{X: max(8, min(size.Width-floatingAssetsWidth-8, p.X)), Y: max(48, min(size.Height-240, p.Y))}
	}
	origin := func() ui.Point { return clamp(pos.Get()) }
	height := func() float32 {
		h := c.Size().Get().Height - origin().Y - 16
		if pos.Get().Y != 54 || pos.Get().X != 16 {
			return min(536, h)
		}
		return h
	}
	panel := ui.Column().Key("floating-assets").Style(s.Position(s.Absolute), s.ZIndex(34), s.Left(func() float32 { return origin().X }), s.Top(func() float32 { return origin().Y }), s.Width(floatingAssetsWidth), s.Height(height), s.Background(func() s.Color { return c.Theme().Background }), s.BorderWidth(1), s.BorderColor(func() s.Color { return c.Theme().Border }), s.Radius(16), s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(0, 0, 0, .16)})).OnHover(d.floatingAssetsHover())
	panel.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(38), s.Padding(0, 12), s.Gap(4), s.Align(s.Center), s.BorderWidth(0, 0, 1), s.BorderColor(func() s.Color { return c.Theme().Border })).Children(func() {
			handle := ui.Row().Style(s.Height(s.Fill), s.Grow(1), s.Gap(6), s.Align(s.Center)).Children(func() {
				if drawers.assetsPinned {
					ui.Box().Role(ui.RoleNone).Style(s.Width(14), s.Height(14)).Draw(func(p *ui.Painter, b ui.Rect) {
						p.Icon(floatingGripIcon, b, p.Theme().TextMuted)
					})
				}
				ui.Text("Assets").Style(s.FontSize(12), s.FontWeight(600))
			})
			pin, label, description := "Pin", "Pin Assets drawer", "Keep Assets open and allow dragging"
			if drawers.assetsPinned {
				pin, label, description = "Pinned", "Unpin Assets drawer", "Unpin Assets to turn off dragging"
				var start, base ui.Point
				handle.Role(ui.RoleGroup).Label("Move Assets").Style(s.Cursor(s.CursorGrab), s.Pressed(s.Cursor(s.CursorGrabbing))).OnPointer(func(e ui.PointerEvent) {
					if e.Button != 0 {
						return
					}
					switch e.Kind {
					case ui.PointerPress:
						start, base = e.Window, origin()
					case ui.PointerMove:
						f.position = clamp(ui.Point{X: base.X + e.Window.X - start.X, Y: base.Y + e.Window.Y - start.Y})
						pos.Set(f.position)
					}
				})
			}
			button := ui.Button(pin).Label(label).Description(description).Checked(drawers.assetsPinned).Style(s.Height(24), s.Padding(0, 8), s.FontSize(11), s.Radius(6)).OnClick(func() { d.runOnUI(func() { d.setCanvasDrawerPinnedOnUI(false, !drawers.assetsPinned) }) })
			if drawers.assetsPinned {
				button.Style(s.Background(func() s.Color { return canvasPrimarySoft(c.Theme()) }), s.TextColor(s.Palette.Accent))
			}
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
				ui.Dynamic(func() { d.renderFilterChips(read(), func() { open.Set(false) }) })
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

func (d *Desktop) renderFilterChips(a workspaceActions, close func()) {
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
	change := func(tag string) {
		d.runOnUI(func() {
			if workspace != d.workspace || generation != d.generation || !d.drawerAssetsVisibleOnUI() || d.loading {
				return
			}
			f := &d.canvasDrawers.floating
			if tag == "" {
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
				OnClick(func() { change("") }).Children(func() {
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
				chip(status.label(), a.AssetStatus == status, func() { a.SetAssetStatus(status) })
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
		group("Tags", func() {
			seen := map[string]bool{}
			for _, opt := range a.TagFilterCatalog.options {
				seen[opt.name] = true
				chip(opt.name, a.TagFilterCatalog.selected[opt.name], func() { change(opt.name) })
			}
			for tag := range a.TagFilterCatalog.selected {
				if !seen[tag] {
					chip(tag, true, func() { change(tag) })
				}
			}
		})
	})
}
