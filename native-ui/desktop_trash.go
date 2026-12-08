package nativeui

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const (
	trashAssetsAction   = "trash-selection"
	restoreAssetsAction = "restore-from-trash"
)

type assetTrashConfirmation struct {
	request                   *assetLifecycleRequest
	generation, statusVersion uint64
}

func (d *Desktop) trashTargetsOnUI(action string) []int64 {
	if !d.assetLifecycleReadyOnUI() || d.page != assetsPage ||
		(action == restoreAssetsAction) != (d.assetStatus == assetStatusTrashed) {
		return nil
	}
	var ids []int64
	for _, id := range append([]int64{d.selectedID}, d.selectedCanvasIDs...) {
		if id > 0 && !slices.Contains(ids, id) && d.lifecycleAssetVisibleOnUI(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (d *Desktop) requestTrashActionOnUI(action string) {
	if d.trashConfirmation != nil || d.palette.Open || d.promptLibrary.open {
		return
	}
	ids := d.trashTargetsOnUI(action)
	if len(ids) == 0 {
		return
	}
	request := &assetLifecycleRequest{source: d.workspace, action: action, ids: ids}
	if action == restoreAssetsAction {
		d.submitAssetLifecycleOnUI(request)
		return
	}
	d.trashConfirmation = &assetTrashConfirmation{request, d.generation, d.assetStatusVersion}
}

func (d *Desktop) renderTrashConfirmation(c *ui.Context) {
	confirm := d.trashConfirmation
	if confirm == nil {
		return
	}
	valid := confirm.request.source == d.workspace && confirm.generation == d.generation &&
		confirm.statusVersion == d.assetStatusVersion &&
		slices.Equal(confirm.request.ids, d.trashTargetsOnUI(trashAssetsAction))
	if !valid {
		d.trashConfirmation = nil
		return
	}
	title := "Move 1 asset to trash?"
	if count := len(confirm.request.ids); count > 1 {
		title = fmt.Sprintf("Move %d assets to trash?", count)
	}
	open := true
	modal := ui.Modal(c, &open, func() {
		ui.Column(c).Width(330).MaxWidth(330).Padding(16).Gap(12).Background(c.Theme().Surface).Children(func() {
			ui.Text(c, title).FontSize(16).FontWeight(650)
			ui.Text(c, "You can restore these files from Trash.").Wrap()
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Cancel").Clicked() {
					open = false
				}
				if ui.Button(c, "Move to trash").Clicked() {
					open = false
					d.submitAssetLifecycleOnUI(confirm.request)
				}
			})
		})
	})
	modal.Label(title)
	if !open || modal.Dismissed() {
		d.trashConfirmation = nil
		d.pageFocus.Focus(c)
	}
}

type trashCanvasChange struct {
	targets map[int64]bool
	images  []service.ImageInfo
	edges   []service.RelationshipInfo
}

// Obtain the post-command rows and incident edges without LoadCanvas's
// discovery, probing or trash retention. Keep unrelated live geometry intact.
func readTrashCanvasChange(api *service.ImageService, path string, ids []int64) (*trashCanvasChange, error) {
	change := &trashCanvasChange{targets: make(map[int64]bool, len(ids))}
	for _, id := range ids {
		change.targets[id] = true
	}
	snapshot, err := api.GetLayoutSnapshot(path)
	if err != nil {
		return nil, fmt.Errorf("refresh Trash placement: %w", err)
	}
	for _, image := range snapshot.Images {
		if change.targets[image.ID] {
			current, err := api.GetImage(path, image.ID)
			if err != nil {
				return nil, fmt.Errorf("refresh Trash asset %d: %w", image.ID, err)
			}
			if !current.Trashed {
				change.images = append(change.images, *current)
			}
		}
	}
	for _, edge := range snapshot.Relationships {
		if change.targets[edge.SourceImageID] || change.targets[edge.DerivedImageID] {
			change.edges = append(change.edges, edge)
		}
	}
	return change, nil
}

func (d *Desktop) installTrashCanvasOnUI(change *trashCanvasChange) {
	if d.workspace.Canvas == nil {
		return
	}
	canvas := *d.workspace.Canvas
	currentTargets := make(map[int64]service.ImageInfo, len(change.targets))
	canvas.Images = slices.DeleteFunc(slices.Clone(canvas.Images), func(row service.ImageInfo) bool {
		if !change.targets[row.ID] {
			return false
		}
		currentTargets[row.ID] = row
		return true
	})
	for _, row := range change.images {
		if current, found := currentTargets[row.ID]; found {
			// Trash never edits placement. Keep any newer geometry when a
			// failed or no-op command leaves this asset present.
			row.CanvasX, row.CanvasY = current.CanvasX, current.CanvasY
			row.CanvasW, row.CanvasH, row.Placed = current.CanvasW, current.CanvasH, current.Placed
		}
		canvas.Images = append(canvas.Images, row)
	}
	slices.SortFunc(canvas.Images, func(a, b service.ImageInfo) int { return cmp.Compare(a.ID, b.ID) })
	present := make(map[int64]bool, len(canvas.Images))
	for _, row := range canvas.Images {
		present[row.ID] = true
	}
	canvas.Relationships = slices.DeleteFunc(slices.Clone(canvas.Relationships), func(edge service.RelationshipInfo) bool {
		return change.targets[edge.SourceImageID] || change.targets[edge.DerivedImageID]
	})
	for _, edge := range change.edges {
		if present[edge.SourceImageID] && present[edge.DerivedImageID] {
			canvas.Relationships = append(canvas.Relationships, edge)
		}
	}
	slices.SortFunc(canvas.Relationships, func(a, b service.RelationshipInfo) int {
		if order := cmp.Compare(a.PairingOrder, b.PairingOrder); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	d.workspace.Canvas = &canvas
	d.workspace.relations = buildRelationshipIndex(&canvas, d.workspace.Assets)
	if d.page == canvasPage {
		d.reconcileSelectionAfterReload(d.workspace)
	}
}
