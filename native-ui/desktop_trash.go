package nativeui

import (
	"fmt"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const (
	trashAssetsAction       = "trash-selection"
	restoreAssetsAction     = "restore-from-trash"
	purgeAssetsAction       = "purge-selection"
	retryTrashCleanupAction = "retry-trash-cleanup"
)

type assetTrashConfirmation struct {
	request                   *assetLifecycleRequest
	generation, statusVersion uint64
	folder                    *assetFolderView
	canvasMenu                *canvasContextMenu
	canvasInspector           *inspectorState
	assetsInspector           *inspectorState
}

func (d *Desktop) trashViewOnUI() bool {
	return d.assetFolder == nil && d.assetStatus == assetStatusTrashed
}

func (d *Desktop) trashTargetsOnUI(action string) []int64 {
	if !d.assetLifecycleReadyOnUI() || d.page != assetsPage || d.assetFolder == nil && d.assetStatus == assetStatusAll || d.hasMultipleAssetListRowsOnUI() ||
		(action == restoreAssetsAction || action == purgeAssetsAction) != d.trashViewOnUI() {
		return nil
	}
	var ids []int64
	for _, id := range append([]int64{d.selectedID}, d.selectedCanvasIDs...) {
		if id > 0 && !slices.Contains(ids, id) && d.lifecycleAssetVisibleOnUI(id) {
			ids = append(ids, id)
		}
	}
	if action == purgeAssetsAction && len(d.confirmedPurgeTargetsOnUI(ids)) != len(ids) {
		return nil
	}
	return ids
}

func (d *Desktop) confirmedPurgeTargetsOnUI(ids []int64) []service.TrashPurgeTarget {
	if !d.trashViewOnUI() {
		return nil
	}
	found := make(map[int64]service.TrashPurgeTarget, len(ids))
	for _, row := range d.workspace.TrashedAssets {
		if row.PurgeTarget != nil && slices.Contains(ids, row.ID) {
			found[row.ID] = *row.PurgeTarget
		}
	}
	var targets []service.TrashPurgeTarget
	for _, id := range ids {
		if target, exists := found[id]; exists {
			targets = append(targets, target)
		}
	}
	return targets
}

func (d *Desktop) competingTrashModalOnUI() bool {
	return d.palette.Open || d.promptLibrary.open || d.inspectorModalOnUI() ||
		d.settingsOpen || d.lightbox != nil || d.folderCreate != nil || d.assetCompression != nil || d.assetFolderRename != nil
}

func (d *Desktop) requestTrashActionOnUI(action string) {
	if d.trashConfirmation != nil || d.competingTrashModalOnUI() {
		return
	}
	ids := d.trashTargetsOnUI(action)
	if len(ids) == 0 {
		return
	}
	request := &assetLifecycleRequest{source: d.workspace, action: action, ids: ids}
	if action == purgeAssetsAction {
		request.purgeTargets = d.confirmedPurgeTargetsOnUI(ids)
	}
	d.startTrashRequestOnUI(request)
}

func (d *Desktop) startTrashRequestOnUI(request *assetLifecycleRequest) {
	if canvas := d.workspace.Canvas; canvas != nil {
		request.knownCanvasIDs = make(map[int64]bool, len(canvas.Images))
		for _, image := range canvas.Images {
			request.knownCanvasIDs[image.ID] = true
		}
	}
	if request.action == restoreAssetsAction {
		d.submitAssetLifecycleOnUI(request)
		return
	}
	d.trashConfirmation = &assetTrashConfirmation{request: request, generation: d.generation, statusVersion: d.assetStatusVersion, folder: d.assetFolder}
}

func (d *Desktop) requestTrashCleanupOnUI() {
	if d.trashConfirmation != nil || d.competingTrashModalOnUI() || !d.assetLifecycleReadyOnUI() || d.page != assetsPage ||
		!d.trashViewOnUI() || len(d.workspace.PendingTrashCleanup) == 0 {
		return
	}
	request := &assetLifecycleRequest{
		source: d.workspace, action: retryTrashCleanupAction, ids: slices.Clone(d.workspace.PendingTrashCleanup),
	}
	d.trashConfirmation = &assetTrashConfirmation{request: request, generation: d.generation, statusVersion: d.assetStatusVersion}
}

func (d *Desktop) trashConfirmationValidOnUI(confirm *assetTrashConfirmation) bool {
	if confirm == nil || confirm != d.trashConfirmation || d.competingTrashModalOnUI() ||
		confirm.request.source != d.workspace || confirm.generation != d.generation ||
		confirm.statusVersion != d.assetStatusVersion || confirm.folder != d.assetFolder {
		return false
	}
	if confirm.request.action == retryTrashCleanupAction {
		return d.assetLifecycleReadyOnUI() && d.page == assetsPage && d.trashViewOnUI() &&
			slices.Equal(confirm.request.ids, d.workspace.PendingTrashCleanup)
	}
	if menu := confirm.canvasMenu; menu != nil {
		target, ok := d.canvasContextTrashTargetOnUI(menu.target.id)
		return ok && d.canvasContextMenuCurrentOnUI(menu) &&
			slices.Equal(confirm.request.batchTargets, []service.TrashBatchTarget{target})
	}
	if inspector := confirm.assetsInspector; inspector != nil {
		request := d.inspectorAssetLifecycleRequestOnUI(inspector, confirm.request.action, confirm)
		return request != nil && request.batchRevision == confirm.request.batchRevision &&
			slices.Equal(confirm.request.batchTargets, request.batchTargets)
	}
	if inspector := confirm.canvasInspector; inspector != nil {
		return slices.Equal(confirm.request.batchTargets, d.canvasInspectorTrashTargetsOnUI(inspector))
	}
	if id := confirm.request.assetMenuID; id != 0 {
		request := d.assetMenuLifecycleRequestOnUI(id, confirm.request.action, confirm.request.menuDrawer)
		return request != nil && request.batchRevision == confirm.request.batchRevision &&
			slices.Equal(request.ids, confirm.request.ids) && slices.Equal(request.batchTargets, confirm.request.batchTargets) &&
			slices.Equal(request.purgeTargets, confirm.request.purgeTargets)
	}
	if confirm.request.batchTargets != nil {
		return confirm.request.batchRevision == d.paletteContextRevision &&
			slices.Equal(confirm.request.batchTargets, d.assetListTrashTargetsOnUI(confirm.request.action))
	}
	if !slices.Equal(confirm.request.ids, d.trashTargetsOnUI(confirm.request.action)) {
		return false
	}
	return confirm.request.action != purgeAssetsAction ||
		slices.Equal(confirm.request.purgeTargets, d.confirmedPurgeTargetsOnUI(confirm.request.ids))
}

func (d *Desktop) renderTrashConfirmation() {
	confirm := d.trashConfirmation
	if confirm == nil {
		return
	}
	if !d.trashConfirmationValidOnUI(confirm) {
		d.trashConfirmation = nil
		return
	}
	verb, suffix, label := "Move", " to trash", "Move to trash"
	description := "You can restore these files from Trash."
	if confirm.request.action == purgeAssetsAction {
		verb, suffix, label = "Permanently delete", "", "Permanently delete"
		description = "Selected items leave Trash without waiting for retention. File cleanup can remain pending. You cannot undo this."
	} else if confirm.request.action == retryTrashCleanupAction {
		verb, suffix, label = "Finish cleanup for", "", "Finish cleanup"
		description = "Retry removal of files from the prior purge. Loom leaves changed files untouched."
	}
	count := len(confirm.request.ids)
	noun := "assets"
	if count == 1 {
		noun = "asset"
	}
	title := fmt.Sprintf("%s %d %s%s?", verb, count, noun, suffix)
	open := ui.NewSignal(true)
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label(title)
		ui.Column().Style(s.Width(330), s.MaxWidth(330), s.Padding(16), s.Gap(12), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text(title).Style(s.FontSize(16), s.FontWeight(650))
			ui.Text(description)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("Cancel").OnClick(func() {
					open.Set(false)
				})
				ui.Button(label).OnClick(func() {
					open.Set(false)
					d.runOnUI(func() {
						if d.trashConfirmationValidOnUI(confirm) {
							d.submitAssetLifecycleOnUI(confirm.request)
						}
					})
				})
			})
		})
	})
	d.watchDialogClose(open, nil, func() {
		if d.trashConfirmation == confirm {
			d.trashConfirmation = nil
			if confirm.request.assetMenuID == 0 {
				d.pageFocus.Focus()
			}
		}
	})
}

type canvasAssetChange struct {
	layout *service.LayoutSnapshot
	images []service.ImageInfo
}

// Read the authoritative layout once without LoadCanvas's discovery or
// retention. Fetch metadata for changed and previously unknown images only.
func readCanvasAssetChange(api *service.ImageService, path string, ids []int64, known map[int64]bool, readLayout func(string) (*service.LayoutSnapshot, error)) (*canvasAssetChange, error) {
	layout, err := readLayout(path)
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
