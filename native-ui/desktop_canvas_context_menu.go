package nativeui

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type canvasContextKind uint8

const (
	canvasContextPane canvasContextKind = iota
	canvasContextCard
	canvasContextSelection
	canvasContextEdge
)

type canvasContextTarget struct {
	kind canvasContextKind
	id   int64
}

type canvasContextMenu struct {
	scope        canvasPointerScope
	target       canvasContextTarget
	point        ui.Point
	revision     uint64
	primary      int64
	cards        []int64
	edges        []int64
	keyboardEdge bool
}

// Wails keeps a transparent group hit area after a marquee gesture.
// Its bounds follow displayed cards, but arbitrary Shift-click sets do not own it.
type canvasMarqueeSelection struct {
	workspace  *WorkspaceData
	mode       string
	generation uint64
	primary    int64
	additional []int64
}

func (d *Desktop) canvasMarqueeCurrentOnUI(scope canvasPointerScope) bool {
	s := d.canvasMarquee
	return s != nil && s.workspace == scope.workspace && s.mode == scope.mode &&
		s.generation == scope.generation && s.primary == d.selectedID &&
		slices.Equal(s.additional, d.selectedCanvasIDs)
}

func (d *Desktop) canvasMarqueeContainsOnUI(scope canvasPointerScope, boxes []displayedCanvasBox, point ui.Point) bool {
	if !d.canvasMarqueeCurrentOnUI(scope) {
		return false
	}
	selection := d.canvasMarquee
	return pointInsideCanvasRect(canvasMarqueeBounds(boxes, selection.primary, selection.additional), point)
}

func canvasMarqueeBounds(boxes []displayedCanvasBox, primary int64, additional []int64) ui.Rect {
	ids := make(map[int64]bool, len(additional)+1)
	ids[primary] = true
	for _, id := range additional {
		ids[id] = true
	}
	var left, top, right, bottom float32
	var count int
	for _, box := range boxes {
		if !ids[box.item.ID] {
			continue
		}
		b := box.bounds
		if count == 0 {
			left, top, right, bottom = b.X, b.Y, b.X+b.W, b.Y+b.H
		} else {
			left, top = min(left, b.X), min(top, b.Y)
			right, bottom = max(right, b.X+b.W), max(bottom, b.Y+b.H)
		}
		count++
	}
	if count < 2 {
		return ui.Rect{}
	}
	return ui.Rect{X: left, Y: top, W: right - left, H: bottom - top}
}

func (d *Desktop) canvasContextTargetOnUI(scope canvasPointerScope, boxes []displayedCanvasBox, viewport service.Viewport, point ui.Point) (canvasContextTarget, bool) {
	canvasOwnsSelection := !d.canvasSelectionUsesAssetsOnUI()
	if id := canvasAssetAt(boxes, point); id != 0 {
		if canvasOwnsSelection && len(d.selectedCanvasIDs) > 0 && (id == d.selectedID || slices.Contains(d.selectedCanvasIDs, id)) {
			return canvasContextTarget{kind: canvasContextSelection, id: id}, true
		}
		return canvasContextTarget{kind: canvasContextCard, id: id}, true
	}
	if canvasOwnsSelection && d.canvasMarqueeContainsOnUI(scope, boxes, point) {
		return canvasContextTarget{kind: canvasContextSelection}, true
	}
	if scope.canvas != nil {
		curves := canvasDrawnCurves(ui.Rect{}, boxes, scope.canvas.Relationships, viewport)
		if id := nearestCanvasEdge(curves, point, viewport.Zoom); id != 0 {
			return canvasContextTarget{kind: canvasContextEdge, id: id}, true
		}
	}
	return canvasContextTarget{kind: canvasContextPane}, true
}

func (d *Desktop) openCanvasContextMenuOnUI(scope canvasPointerScope, target canvasContextTarget, point ui.Point) {
	if scope.workspace == nil || scope != d.canvasPointerScopeOnUI() || d.canvasContextMenu != nil {
		return
	}
	switch target.kind {
	case canvasContextCard:
		d.selectCanvasAssetOnUI(target.id)
	case canvasContextEdge:
		// An explicit edge menu starts a fresh Canvas selection from Assets.
		if d.canvasSelectionUsesAssetsOnUI() {
			d.selectCanvasAssetOnUI(0)
		}
		if !slices.Contains(d.selectedCanvasEdges, target.id) {
			d.selectCanvasEdgeOnUI(target.id, false)
		}
	}
	d.canvasContextMenu = &canvasContextMenu{
		scope: scope, target: target, point: point, revision: d.paletteContextRevision,
		primary: d.selectedID, cards: slices.Clone(d.selectedCanvasIDs), edges: slices.Clone(d.selectedCanvasEdges),
	}
}

func (d *Desktop) canvasContextMenuCurrentOnUI(menu *canvasContextMenu) bool {
	return menu != nil && menu.scope == d.canvasWorkspaceScopeOnUI() && !d.competingTrashModalOnUI() &&
		menu.revision == d.paletteContextRevision && menu.primary == d.selectedID &&
		slices.Equal(menu.cards, d.selectedCanvasIDs) && slices.Equal(menu.edges, d.selectedCanvasEdges)
}

func (d *Desktop) canvasContextActionIDsOnUI(target canvasContextTarget) []string {
	switch target.kind {
	case canvasContextCard:
		archive := "archive-selection"
		if archived, _ := d.paletteFindAsset(target.id); archived {
			archive = "unarchive-selection"
		}
		return []string{"find-in-assets", archive, trashAssetsAction, "show-commands"}
	case canvasContextSelection:
		if target.id == 0 {
			return []string{"auto-arrange-selection", "show-commands"}
		}
		return []string{"auto-arrange-selection", trashAssetsAction, "show-commands"}
	case canvasContextEdge:
		return []string{"reverse-relationship", "remove-selected-relationships", "show-commands"}
	case canvasContextPane:
		return []string{"select-all-canvas", "auto-arrange-active", "show-commands"}
	default:
		return nil
	}
}

func (d *Desktop) dismissStaleCanvasContextMenuOnUI() {
	menu := d.canvasContextMenu
	if menu == nil || d.canvasContextMenuCurrentOnUI(menu) && d.trashConfirmation == nil {
		return
	}
	d.canvasContextMenu = nil
	if !menu.keyboardEdge {
		return
	}
	// Reconciliation can remove the target while the popup owns focus.
	// A different page, mode, repository or modal must keep its own focus.
	scope := d.canvasPointerScopeOnUI()
	if scope.workspace == nil || scope.workspace != menu.scope.workspace ||
		scope.generation != menu.scope.generation || scope.mode != menu.scope.mode {
		return
	}
	if _, present := canvasRelationship(scope.canvas, menu.target.id); !present {
		d.canvasHost.Focus()
	}
}

func (d *Desktop) renderCanvasContextMenu() {
	c := ui.Current()
	d.dismissStaleCanvasContextMenuOnUI()
	menu := d.canvasContextMenu
	if menu == nil {
		return
	}
	anchor := ui.Box().Key(menu.point).Style(style.Position(style.Absolute),
		style.Left(menu.point.X), style.Top(menu.point.Y), style.Width(1), style.Height(1)).IgnoreInput(true).AccessHidden(true)
	open := ui.NewSignal(true)
	popup := anchor.MenuBase(open)
	catalog := nativePaletteCatalog(d)
	const (
		removeRelationshipsID = "remove-selected-relationships"
		fontSize              = 12.5
		panelPadding          = 6
		itemPaddingX          = 12
		borderWidth           = 1
	)
	width := float32(224)
	if menu.target.kind == canvasContextEdge {
		if i := slices.IndexFunc(catalog, func(action CommandAction) bool { return action.ID == removeRelationshipsID }); i >= 0 {
			label := ui.ShapeText(catalog[i].Label, style.FontSize(fontSize), 0)
			width = max(width, label.Width+2*(panelPadding+itemPaddingX+borderWidth))
		}
	}
	popup.Popup(func(panel ui.Element) {
		panel.Label("Canvas context menu").Style(style.Width(width), style.Padding(panelPadding), style.Gap(2),
			style.Background(func() style.Color { return canvasShellCard(c.Theme()) }),
			style.BorderWidth(borderWidth), style.BorderColor(style.Palette.Border), style.Radius(8),
			style.Shadow(style.BoxShadow{Y: 4, Blur: 12, Color: style.RGBA(0, 0, 0, .16)}))
		for _, id := range d.canvasContextActionIDsOnUI(menu.target) {
			i := slices.IndexFunc(catalog, func(action CommandAction) bool { return action.ID == id })
			if i < 0 {
				continue
			}
			action := catalog[i]
			if id == trashAssetsAction {
				action.Label = "Move to trash"
				_, action.Enabled = d.canvasContextTrashTargetOnUI(menu.target.id)
				ui.Divider().Style(style.Width(style.Fill), style.Margin(4, 0)).Role(ui.RoleSeparator)
			}
			item := popup.Item().Label(action.Label).Disabled(!action.Enabled).
				Style(style.Width(style.Fill), style.Padding(8, itemPaddingX), style.Radius(6))
			textColor := style.Palette.Text
			removeRelationships := id == removeRelationshipsID
			switch {
			case !action.Enabled:
				textColor = style.Palette.TextMuted
			case removeRelationships:
				// Keep destructive text on the background instead of painting the highlight under it.
				textColor = style.Palette.Danger
				item.Style(style.Focused(style.BorderWidth(1), style.BorderColor(style.Palette.Danger)))
			case id == trashAssetsAction:
				textColor = style.Palette.Danger
				item.Style(style.Focused(style.Background(style.RGBA(220, 38, 38, .10))))
			default:
				item.Style(style.Focused(style.Background(style.Palette.SurfaceHover)))
			}
			item.Children(func() {
				label := ui.Text(action.Label).Style(style.FontSize(fontSize), style.TextColor(textColor))
				if removeRelationships {
					label.Style(style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"))
				}
			})
			item.OnClick(func() {
				d.runOnUI(func() {
					if !action.Enabled || d.canvasContextMenu != menu || !d.canvasContextMenuCurrentOnUI(menu) {
						return
					}
					d.canvasContextMenu = nil
					d.restoreCanvasContextMenuFocusOnUI(menu)
					switch id {
					case trashAssetsAction:
						d.requestCanvasContextTrashOnUI(menu)
					case "show-commands":
						// Open after the current input finishes.
						c.Post(func() {
							d.runOnUI(func() {
								if d.canvasContextMenuCurrentOnUI(menu) {
									d.openCommandPaletteOnUI()
									d.deferUIEffect(d.dispatcher.Invalidate)
								}
							})
						})
					default:
						d.runPaletteActionOnUI(id)
					}
				})
			})
		}
	}, ui.Placement{Side: ui.SideBottom, Align: style.Start})
	ui.Watch(open.Get, func(show, _ bool) {
		if !show {
			c.Post(func() {
				d.runOnUI(func() {
					if d.canvasContextMenu == menu {
						d.canvasContextMenu = nil
						d.restoreCanvasContextMenuFocusOnUI(menu)
					}
				})
			})
		}
	})
}

func (d *Desktop) restoreCanvasContextMenuFocusOnUI(menu *canvasContextMenu) {
	if menu.keyboardEdge {
		d.canvasEdgeFocus.request(d.canvasHost, menu.target.id)
		return
	}
	d.canvasHost.Focus()
}

func (d *Desktop) canvasContextTrashTargetOnUI(id int64) (service.TrashBatchTarget, bool) {
	if !d.assetLifecycleReadyOnUI() || d.canvasWorkspaceScopeOnUI().workspace == nil ||
		!modeCanvasContains(d.workspace.Canvas, d.workspace.Mode, id) {
		return service.TrashBatchTarget{}, false
	}
	row, ok := lightboxAsset(d.workspace, id)
	if !ok || row.FilePath == "" || row.Missing {
		return service.TrashBatchTarget{}, false
	}
	return service.TrashBatchTarget{ID: id, Path: row.FilePath, TrashedAt: row.TrashedAt,
		Archived: row.Archived, SourceRevision: row.SourceRevision}, true
}

func (d *Desktop) requestCanvasContextTrashOnUI(menu *canvasContextMenu) {
	if d.trashConfirmation != nil || !d.canvasContextMenuCurrentOnUI(menu) {
		return
	}
	if target, ok := d.canvasContextTrashTargetOnUI(menu.target.id); ok {
		d.startTrashRequestOnUI(&assetLifecycleRequest{
			source: d.workspace, action: trashAssetsAction, ids: []int64{target.ID},
			batchTargets: []service.TrashBatchTarget{target},
		})
		d.trashConfirmation.canvasMenu = menu
	}
}

func (d *Desktop) selectAllCanvasAssetsOnUI() {
	data := d.workspace
	boxes := displayedCanvasBoxesForMode(data.Canvas.Images, data.Canvas.Relationships, data.Mode,
		data.Viewport, workspaceCanvasLayoutWidth(data, 0), workspaceCanvasGroupSpacing(data))
	ids := make([]int64, len(boxes))
	for i, box := range boxes {
		ids[i] = box.item.ID
	}
	d.setCanvasSelectionOnUI(ids)
	d.canvasHost.Focus()
}
