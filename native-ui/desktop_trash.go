package nativeui

import (
	"fmt"
	"slices"
	"strconv"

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
	folder                    *assetFolderView
}

func (d *Desktop) trashViewOnUI() bool {
	return d.assetFolder == nil && d.assetStatus == assetStatusTrashed
}

func (d *Desktop) trashTargetsOnUI(action string) []int64 {
	if !d.assetLifecycleReadyOnUI() || d.page != assetsPage ||
		(action == restoreAssetsAction) != d.trashViewOnUI() {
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
	if d.folderCreate != nil || d.trashConfirmation != nil || d.palette.Open || d.promptLibrary.open || d.inspector != nil {
		return
	}
	ids := d.trashTargetsOnUI(action)
	if len(ids) == 0 {
		return
	}
	request := &assetLifecycleRequest{source: d.workspace, action: action, ids: ids}
	if canvas := d.workspace.Canvas; canvas != nil {
		request.knownCanvasIDs = make(map[int64]bool, len(canvas.Images))
		for _, image := range canvas.Images {
			request.knownCanvasIDs[image.ID] = true
		}
	}
	if action == restoreAssetsAction {
		d.submitAssetLifecycleOnUI(request)
		return
	}
	d.trashConfirmation = &assetTrashConfirmation{request, d.generation, d.assetStatusVersion, d.assetFolder}
}

func (d *Desktop) renderTrashConfirmation(c *ui.Context) {
	confirm := d.trashConfirmation
	if confirm == nil {
		return
	}
	valid := confirm.request.source == d.workspace && confirm.generation == d.generation &&
		confirm.statusVersion == d.assetStatusVersion && confirm.folder == d.assetFolder &&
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

type canvasAssetChange struct {
	layout *service.LayoutSnapshot
	images []service.ImageInfo
}

// Read the authoritative layout once without LoadCanvas's discovery or
// retention. Fetch metadata for changed and previously unknown images only.
func readCanvasAssetChange(api *service.ImageService, path string, ids []int64, known map[int64]bool) (*canvasAssetChange, error) {
	layout, err := api.GetLayoutSnapshot(path)
	if err != nil {
		return nil, fmt.Errorf("refresh canvas placement: %w", err)
	}
	change := &canvasAssetChange{layout: layout}
	for _, node := range layout.Images {
		if known[node.ID] && !slices.Contains(ids, node.ID) {
			continue
		}
		current, err := api.GetImage(path, node.ID)
		if err != nil {
			return nil, fmt.Errorf("refresh canvas asset %d: %w", node.ID, err)
		}
		if current.Trashed {
			return nil, fmt.Errorf("Canvas asset %d changed after the layout read", node.ID)
		}
		change.images = append(change.images, *current)
	}
	return change, nil
}

func (d *Desktop) installTrashCanvasOnUI(change *canvasAssetChange) error {
	current := d.workspace.Canvas
	if current == nil {
		return nil
	}
	if current.Layout != nil {
		liveRevision, liveErr := strconv.ParseUint(current.Layout.Revision, 10, 64)
		resultRevision, resultErr := strconv.ParseUint(change.layout.Revision, 10, 64)
		if liveErr == nil && resultErr == nil && liveRevision > resultRevision {
			// A newer edit already installed a complete authoritative view.
			return nil
		}
	}
	next := *current
	next.Images = append(slices.Clone(current.Images), change.images...)
	if err := joinCanvasLayout(&next, change.layout); err != nil {
		return err
	}
	d.workspace.Canvas = &next
	d.workspace.relations = buildRelationshipIndex(&next, d.workspace.Assets)
	d.canvasPointer = canvasPointerGesture{}
	if d.page == canvasPage {
		d.reconcileSelectionAfterReload(d.workspace)
	}
	return nil
}

// Folder browsing only shows non-trashed rows. Remove confirmed Trash items
// without discovering anything else or replacing the current folder request.
func (d *Desktop) removeTrashedFolderRowsOnUI(rows []service.LibraryRow) {
	folder := d.assetFolder
	if folder == nil || len(rows) == 0 {
		return
	}
	trashed := make(map[int64]bool, len(rows))
	for _, row := range rows {
		trashed[row.ID] = true
	}
	folder.rows = slices.DeleteFunc(slices.Clone(folder.rows), func(row service.LibraryRow) bool { return trashed[row.ID] })
	folder.deck = slices.DeleteFunc(slices.Clone(folder.deck), func(id int64) bool { return trashed[id] })
}
