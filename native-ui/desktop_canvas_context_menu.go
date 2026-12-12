package nativeui

import (
	"slices"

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
	ids := make(map[int64]bool, len(selection.additional)+1)
	ids[selection.primary] = true
	for _, id := range selection.additional {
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
	return count > 1 && pointInsideCanvasRect(ui.Rect{X: left, Y: top, W: right - left, H: bottom - top}, point)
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

func (d *Desktop) dismissStaleCanvasContextMenuOnUI(c *ui.Context) {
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
		d.canvasHost.Focus(c)
	}
}

func (d *Desktop) renderCanvasContextMenu(c *ui.Context) {
	d.dismissStaleCanvasContextMenuOnUI(c)
	menu := d.canvasContextMenu
	if menu == nil {
		return
	}
	anchor := ui.Box(c.Key(menu.point)).Absolute().Left(menu.point.X).Top(menu.point.Y).Size(1, 1)
	open := true
	popup := ui.ContextMenuBase(c, anchor, &open)
	catalog := nativePaletteCatalog(d, c)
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
			labelWidth, _ := c.MeasureText(0, ui.Span{Text: catalog[i].Label, Size: fontSize})
			width = max(width, labelWidth+2*(panelPadding+itemPaddingX+borderWidth))
		}
	}
	popup.Popup(func(panel ui.Element) {
		theme := c.Theme()
		panel.Label("Canvas context menu").Width(width).Padding(panelPadding).Gap(2).
			Background(canvasShellCard(theme)).Border(borderWidth, theme.Border).Radius(8).Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, .16))
		for _, id := range d.canvasContextActionIDsOnUI(menu.target) {
			i := slices.IndexFunc(catalog, func(action CommandAction) bool { return action.ID == id })
			if i < 0 {
				continue
			}
			action := catalog[i]
			if id == trashAssetsAction {
				action.Label = "Move to trash"
				_, action.Enabled = d.canvasContextTrashTargetOnUI(menu.target.id)
				ui.Divider(c).FillWidth().Margin(4, 0).Role(ui.RoleSeparator)
			}
			item := popup.Item().Label(action.Label).Disabled(!action.Enabled).FillWidth().Padding(8, itemPaddingX).Radius(6)
			removeRelationships := id == removeRelationshipsID
			textColor := theme.Text
			if !action.Enabled {
				textColor = theme.TextMuted
			} else if removeRelationships {
				textColor = theme.Danger
				if item.Highlighted() {
					// An outline keeps destructive text on the contrast-safe menu background.
					item.DrawOver(func(p *ui.Painter, bounds ui.Rect) { p.Stroke(bounds, theme.Danger, 6, 1) })
				}
			} else if id == trashAssetsAction {
				textColor = theme.Danger
				if item.Highlighted() {
					item.Background(ui.RGBA(220, 38, 38, .10))
				}
			} else if item.Highlighted() {
				item.Background(theme.SurfaceHover)
			}
			item.Children(func() {
				label := ui.Text(c, action.Label).FontSize(fontSize).TextColor(textColor)
				if removeRelationships {
					label.FillWidth().SingleLine().Ellipsis("…")
				}
			})
			if item.Clicked() && action.Enabled && d.canvasContextMenu == menu && d.canvasContextMenuCurrentOnUI(menu) {
				d.canvasContextMenu = nil
				d.restoreCanvasContextMenuFocusOnUI(c, menu)
				switch id {
				case trashAssetsAction:
					d.requestCanvasContextTrashOnUI(menu)
				case "show-commands":
					// Open after this click's frame so the new dialog cannot dismiss itself.
					d.deferUIEffect(func() {
						d.runOnUI(func() {
							if d.canvasContextMenuCurrentOnUI(menu) {
								d.openCommandPaletteOnUI()
								d.deferUIEffect(c.Invalidate)
							}
						})
					})
				default:
					d.runPaletteActionOnUI(id, c)
				}
			}
		}
	})
	if !open && d.canvasContextMenu == menu {
		d.canvasContextMenu = nil
		d.restoreCanvasContextMenuFocusOnUI(c, menu)
	}
}

func (d *Desktop) restoreCanvasContextMenuFocusOnUI(c *ui.Context, menu *canvasContextMenu) {
	if menu.keyboardEdge {
		d.canvasEdgeFocus.request(menu.scope, menu.target.id)
		return
	}
	d.canvasHost.Focus(c)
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

func (d *Desktop) selectAllCanvasAssetsOnUI(c *ui.Context) {
	data := d.workspace
	boxes := displayedCanvasBoxesForMode(data.Canvas.Images, data.Canvas.Relationships, data.Mode,
		data.Viewport, workspaceCanvasLayoutWidth(data, 0), workspaceCanvasGroupSpacing(data))
	ids := make([]int64, len(boxes))
	for i, box := range boxes {
		ids[i] = box.item.ID
	}
	d.setCanvasSelectionOnUI(ids)
	d.canvasHost.Focus(c)
}
