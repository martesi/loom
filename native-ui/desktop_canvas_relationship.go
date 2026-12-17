package nativeui

import (
	"context"
	"fmt"
	"slices"

	"loom/internal/service"
)

type canvasRelationshipEdit uint8

const (
	reverseCanvasRelationship canvasRelationshipEdit = iota + 1
	unlinkCanvasRelationship
	linkCanvasRelationship
)

func (op canvasRelationshipEdit) label() string {
	switch op {
	case reverseCanvasRelationship:
		return "Reverse relationship"
	case unlinkCanvasRelationship:
		return "Unlink relationship"
	default:
		return "Link relationship"
	}
}

func (d *Desktop) canEditCanvasRelationshipsOnUI(scope canvasPointerScope) bool {
	return d.modeCommandID == 0 && scope.canvas != nil && scope.canvas.Layout != nil &&
		normalizeCanvasMode(scope.mode) == string(workspaceToolbarEdit) &&
		d.arrangeCommandID == 0 && d.paletteRescanCommandID == 0 && d.assetLifecycleCommandID == 0 && d.owner != nil && d.dispatcher != nil
}

func (d *Desktop) selectedCanvasRelationshipOnUI(scope canvasPointerScope) (service.RelationshipInfo, bool) {
	if !d.canEditCanvasRelationshipsOnUI(scope) {
		return service.RelationshipInfo{}, false
	}
	return canvasRelationship(scope.canvas, d.singleCanvasEdgeIDOnUI())
}

func (d *Desktop) canvasEdgeEditActionOnUI() func(canvasRelationshipEdit) {
	scope := d.canvasPointerScopeOnUI()
	edge, ready := d.selectedCanvasRelationshipOnUI(scope)
	if !ready {
		return nil
	}
	return func(operation canvasRelationshipEdit) {
		if scope != d.canvasPointerScopeOnUI() || d.singleCanvasEdgeIDOnUI() != edge.ID ||
			(operation != reverseCanvasRelationship && operation != unlinkCanvasRelationship) {
			return
		}
		d.canvasPointer = canvasPointerGesture{}
		d.queueCanvasEditOnUI(canvasEditRequest{
			relationship: operation, edgeIDs: []int64{edge.ID}, revision: scope.canvas.Layout.Revision,
		})
	}
}

func (d *Desktop) canUnlinkSelectedCanvasEdgesOnUI(scope canvasPointerScope) bool {
	ids := d.selectedCanvasEdges
	return !d.canvasSelectionUsesAssetsOnUI() && d.canEditCanvasRelationshipsOnUI(scope) &&
		d.trashConfirmation == nil && d.canvasPointer.scope.workspace == nil &&
		len(ids) > 0 && len(selectedCanvasRelationships(scope.canvas, ids)) == len(ids)
}

func (d *Desktop) unlinkSelectedCanvasEdgesOnUI() bool {
	scope := d.canvasPointerScopeOnUI()
	if !d.canUnlinkSelectedCanvasEdgesOnUI(scope) {
		return false
	}
	d.queueCanvasEditOnUI(canvasEditRequest{
		relationship: unlinkCanvasRelationship, edgeIDs: slices.Clone(d.selectedCanvasEdges), revision: scope.canvas.Layout.Revision,
	})
	return true
}

type canvasRelationshipState struct {
	layout *service.LayoutSnapshot
	paired map[int64]bool
}

func readCanvasRelationshipState(path string) (*canvasRelationshipState, error) {
	// Edit and history refreshes only read persisted state. Discovery could
	// register an unrelated file or purge retained trash.
	layout, err := service.ReadLayoutSnapshot(path)
	if err != nil {
		return nil, fmt.Errorf("read relationship layout: %w", err)
	}
	rows, err := service.ReadLibraryImagesContext(context.Background(), path, service.LibraryQuery{Status: "all"})
	if err != nil {
		return nil, fmt.Errorf("refresh relationship filters: %w", err)
	}
	paired := make(map[int64]bool, len(rows))
	for _, row := range rows {
		paired[row.ID] = row.Paired
	}
	return &canvasRelationshipState{layout: layout, paired: paired}, nil
}

func (d *Desktop) installCanvasRelationshipStateOnUI(state *canvasRelationshipState) error {
	if d.workspace.Canvas == nil {
		return fmt.Errorf("canvas is unavailable; reload canvas")
	}
	// The revision guards geometry, not file names. Join the fresh layout
	// to current UI metadata, not to paths captured before a rename.
	next := *d.workspace.Canvas
	if err := joinCanvasLayout(&next, state.layout); err != nil {
		return err
	}
	d.workspace.Canvas = &next
	update := func(rows []service.LibraryRow) {
		for i := range rows {
			if value, found := state.paired[rows[i].ID]; found {
				rows[i].Paired = value
			}
		}
	}
	update(d.workspace.Assets)
	update(d.workspace.ArchivedAssets)
	if d.assetFolder != nil {
		update(d.assetFolder.rows)
	}
	d.selectedCanvasEdges = slices.DeleteFunc(slices.Clone(d.selectedCanvasEdges), func(id int64) bool {
		_, exists := canvasRelationship(&next, id)
		return !exists
	})
	d.workspace.relations = buildRelationshipIndex(&next, d.workspace.Assets)
	d.bumpPaletteContextOnUI()
	return nil
}
