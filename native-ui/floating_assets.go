package nativeui

import (
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"maps"
	"time"
)

const floatingAssetsWidth = 264

type floatingAssetsState struct {
	trigger     ui.Element
	peek        bool
	cancelLeave func()
	position    ui.Point
	tags        map[string]bool
	tagRevision uint64
}

func (d *Desktop) closeFloatingAssets() {
	d.runOnUI(func() { d.setCanvasDrawerOpenOnUI(false, false) })
}

// Keep a peek independent of explicit opening: moving across the gap or
// entering on the way to a click must not take focus or toggle it shut.
func (d *Desktop) floatingAssetsHover() func(bool) {
	c := ui.Current()
	drawers := &d.canvasDrawers
	f := &drawers.floating
	return func(in bool) {
		if f.cancelLeave != nil {
			f.cancelLeave()
			f.cancelLeave = nil
		}
		if in {
			if !drawers.assetsOpen {
				d.runOnUI(func() {
					if d.canSelectActiveSurfaceOnUI() && !d.focusCanvas && d.canvasDrawersAvailableOnUI() {
						drawers.assetsOpen = true
						f.peek = true
						d.bumpPaletteContextOnUI()
					}
				})
			}
		} else if f.peek && !drawers.assetsPinned {
			f.cancelLeave = c.After(220*time.Millisecond, func() {
				d.runOnUI(func() {
					if f.peek && !drawers.assetsPinned {
						drawers.assetsOpen = false
						d.syncCanvasDrawersOnUI()
						f.peek = false
						d.bumpPaletteContextOnUI()
					}
				})
			})
		}
	}
}

// Keep the trigger mounted when the panel changes. Remounting under a
// stationary pointer would synthesize a fresh enter and undo click-close.
func (d *Desktop) renderFloatingTrigger(visible func() bool, theme *ui.Theme) {
	drawers := &d.canvasDrawers
	f := &drawers.floating
	ui.ButtonBase().Label("Assets").Children(func() {
		ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(14), s.Height(14)).Draw(func(p *ui.Painter, b ui.Rect) { p.Icon(panelLeftIcon, b, theme.Text) })
			ui.Text("Assets").Style(s.FontSize(12), s.FontWeight(600))
		})
	}).Key("floating-trigger").Role(ui.RoleToggleButton).Checked(visible).Ref(&f.trigger).
		Style(s.Position(s.Absolute), s.Left(16), s.Top(14), s.ZIndex(35), s.Height(32), s.Justify(s.Center), s.Padding(0, 12), s.FontSize(12), s.Radius(16), s.BorderWidth(1), s.BorderColor(theme.Border), s.Background(theme.Background), s.Checked(s.Background(canvasPrimarySoft(theme)), s.TextColor(theme.Accent))).
		OnHover(d.floatingAssetsHover()).OnClick(func() {
		d.runOnUI(func() { d.setCanvasDrawerOpenOnUI(false, !drawers.assetsOpen || f.peek) })
	})
}
func (d *Desktop) renderFloatingAssets(content func(), theme *ui.Theme) {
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
	panel := ui.Column().Key("floating-assets").Style(s.Position(s.Absolute), s.ZIndex(34), s.Left(func() float32 { return origin().X }), s.Top(func() float32 { return origin().Y }), s.Width(floatingAssetsWidth), s.Height(height), s.Background(theme.Background), s.BorderWidth(1), s.BorderColor(theme.Border), s.Radius(16), s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(0, 0, 0, .16)})).OnHover(d.floatingAssetsHover())
	panel.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(38), s.Padding(0, 12), s.Gap(4), s.Align(s.Center), s.BorderWidth(0, 0, 1), s.BorderColor(theme.Border)).Children(func() {
			handle := ui.Row().Role(ui.RoleGroup).Label("Move Assets").Style(s.Height(s.Fill), s.Grow(1), s.Align(s.Center)).Children(func() {
				if drawers.assetsPinned {
					ui.Text("⠿ ").Style(s.TextColor(theme.TextMuted), s.FontSize(12))
				}
				ui.Text("Assets").Style(s.FontSize(12), s.FontWeight(600))
			})
			pin, label := "Pin", "Pin Assets drawer"
			if drawers.assetsPinned {
				pin, label = "Pinned", "Unpin Assets drawer"
				var start, base ui.Point
				handle.OnPointer(func(e ui.PointerEvent) {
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
			button := ui.Button(pin).Label(label).Checked(drawers.assetsPinned).Style(s.Height(24), s.Padding(0, 8), s.FontSize(11), s.Radius(6)).OnClick(func() { d.runOnUI(func() { d.setCanvasDrawerPinnedOnUI(false, !drawers.assetsPinned) }) })
			if drawers.assetsPinned {
				button.Style(s.Background(canvasPrimarySoft(theme)), s.TextColor(theme.Accent))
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

func (d *Desktop) renderFloatingAssetControls(a workspaceActions, current func() workspaceActions, theme *ui.Theme) {
	open := ui.NewSignal(false)
	read := func() workspaceActions {
		if a.ReadAssetBrowse != nil {
			a.ReadAssetBrowse()
		}
		return current()
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Padding(0, 10), s.Align(s.Center), s.Gap(6), s.BorderWidth(0, 0, 1), s.BorderColor(theme.Border)).Children(func() {
		search := renderAssetSearch(a).Placeholder("Search assets")
		search.Style(s.Height(28), s.Padding(0, 7), s.Radius(8), s.FontSize(12))
		search.OnShortcut(0, ui.KeyEscape, d.closeFloatingAssets)
		filter := ui.ButtonBase().Label("Filter assets").Expanded(open).Style(s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(8), s.BorderWidth(1), s.BorderColor(theme.Border))
		filter.Description(func() string {
			if n := floatingFilterCount(read()); n > 0 {
				return fmt.Sprintf("Extra filters: %d", n)
			}
			return "Active assets"
		})
		filter.OnClick(func() { open.Set(!open.Get()) })
		filter.Draw(func(p *ui.Painter, b ui.Rect) {
			x, y := b.X+b.W/2, b.Y+b.H/2
			var path ui.Path
			path.MoveTo(x-6, y-5)
			path.LineTo(x+6, y-5)
			path.LineTo(x+1, y)
			path.LineTo(x+1, y+4)
			path.LineTo(x-1, y+5)
			path.LineTo(x-1, y)
			path.LineTo(x-6, y-5)
			p.StrokePath(&path, 1.3, theme.Text)
		})
		filter.Children(func() {
			ui.Dynamic(func() {
				if n := floatingFilterCount(read()); n > 0 {
					ui.Textf("%d", n).Label("Extra filters").Style(s.Position(s.Absolute), s.Right(-4), s.Top(-4), s.FontSize(10), s.Padding(1, 4), s.Radius(8), s.Background(theme.Accent), s.TextColor(theme.Background)).IgnoreInput(true)
				}
			})
		})
		ui.Popover(filter, open, func(panel ui.Element) {
			panel.Role(ui.RoleDialog).Label("Asset filters").Style(s.Width(264), s.MaxHeight(360), s.Padding(10), s.Radius(14), s.Translate(0, -5))
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(328)).Children(func() {
				ui.Dynamic(func() { d.renderFilterChips(read(), theme, func() { open.Set(false) }) })
			})
		}, ui.Placement{Side: ui.SideRight, Offset: 70, EdgeMargin: 8})
		// Keep the buttons mounted as the query, layout and selection change.
		ui.Row().Role(ui.RoleGroup).Label("Asset view").Style(s.Padding(2), s.Radius(7), s.Background(theme.Surface), s.BorderWidth(1), s.BorderColor(theme.Border)).Children(func() {
			for _, item := range []struct {
				label, symbol string
				gallery       bool
			}{{"Asset list view", "☷", false}, {"Asset gallery view", "▦", true}} {
				selected := func() bool { return read().AssetGallery == item.gallery }
				ui.ButtonBase().Role(ui.RoleToggleButton).Label(item.label).Tooltip(item.label).Checked(selected).
					Style(s.Width(20), s.Height(20), s.Align(s.Center), s.Justify(s.Center), s.Radius(5), s.Checked(s.Background(theme.Background)), s.Hover(s.Background(theme.SurfaceHover))).
					Children(func() { ui.Text(item.symbol).Style(s.FontSize(12)) }).OnClick(func() { a.SetAssetGallery(item.gallery) })
			}
		})
	})
}

func (d *Desktop) renderFilterChips(a workspaceActions, theme *ui.Theme, close func()) {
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
			ui.Box().Style(s.Grow(1))
			if count := floatingFilterCount(a); count > 0 {
				ui.Textf("%d active", count).Style(s.FontSize(11), s.TextColor(theme.TextMuted))
			}
			ui.ButtonBase().Label("Clear filters").Style(s.Height(26), s.Padding(0, 6), s.Radius(6), s.Hover(s.Background(theme.SurfaceHover))).
				OnClick(func() { change("") }).Children(func() {
				ui.Text("Clear filters").Style(s.FontSize(11), s.TextColor(theme.Accent))
			})
			ui.ButtonBase().Label("Close filters").Style(s.Width(24), s.Height(24), s.Radius(6), s.Hover(s.Background(theme.SurfaceHover))).
				OnClick(close).Children(func() { ui.Text("×").Style(s.FontSize(14)) })
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(theme.Border))
		group := func(name string, items func()) {
			ui.Text(name).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(theme.TextMuted))
			ui.Row().Role(ui.RoleGroup).Label(name).Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4)).Children(items)
		}
		chip := func(label string, active bool, run func()) {
			b := ui.Button(label).Role(ui.RoleToggleButton).Checked(active).Style(s.MaxWidth(222), s.Height(26), s.Padding(0, 8), s.FontSize(11), s.Radius(8), s.Background(theme.Background), s.BorderWidth(1), s.BorderColor(theme.Border)).OnClick(run)
			if active {
				b.Style(s.Background(canvasPrimarySoft(theme)), s.TextColor(theme.Accent))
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
