package nativeui

import (
	"cmp"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) canvasHistoryActionOnUI() func(string) {
	if !d.canvasEditReadyOnUI() || !d.repositoryHistoryReadyOnUI() {
		return nil
	}
	return d.runRepositoryHistoryOnUI
}

func (d *Desktop) repositoryHistoryReadyOnUI() bool {
	// A docked Inspector can stay open during replay, but cannot edit concurrently.
	if inspector := d.inspector; inspector != nil &&
		(!inspector.docked || inspector.busy || inspector.confirm || inspector.confirmCompression) {
		return false
	}
	// A running folder load can publish a snapshot captured before replay.
	return d.assetLifecycleReadyOnUI() && !d.cacheInvalidating && !d.promptLibrary.open &&
		d.folderCreate == nil && d.trashConfirmation == nil && d.canvasContextMenu == nil &&
		(d.assetFolder == nil || !d.assetFolder.pending)
}

func (d *Desktop) runRepositoryHistoryOnUI(action string) {
	if d.palette.Open || !d.repositoryHistoryReadyOnUI() {
		return
	}
	d.canvasPointer = canvasPointerGesture{}
	d.queueCanvasEditOnUI(canvasEditRequest{history: action})
}

func (d *Desktop) installRepositoryHistoryShortcuts(c *ui.Context) {
	if d.palette.Open || c.FocusTakesText() || !d.repositoryHistoryReadyOnUI() {
		return
	}
	workspace, generation := d.workspace, d.generation
	run := func(action string) func() {
		return func() {
			d.runOnUI(func() {
				if d.workspace == workspace && d.generation == generation {
					d.runRepositoryHistoryOnUI(action)
				}
			})
		}
	}
	c.OnWindowShortcut(ui.Cmd, ui.KeyZ, run("Undo"))
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyZ, run("Redo"))
	c.OnWindowShortcut(ui.Ctrl, ui.KeyY, run("Redo"))
}

func canvasHistoryControls(c *ui.Context, action func(string)) {
	for _, label := range []string{"Undo", "Redo"} {
		if ui.Button(c, label).Disabled(action == nil).Clicked() && action != nil {
			action(label)
		}
	}
}

// Refresh the existing folder from the registered snapshot, without starting
// a discovery pass or clearing the Assets page when history changes a path.
func (d *Desktop) refreshHistoryFolderOnUI() {
	folder := d.assetFolder
	if folder == nil || folder.pending || folder.failed {
		return
	}
	path := filepath.Join(d.workspace.Repository.Path, folder.path)
	var rows []service.LibraryRow
	for _, catalog := range [][]service.LibraryRow{d.workspace.Assets, d.workspace.ArchivedAssets} {
		for _, row := range catalog {
			if !row.Missing && filepath.Dir(row.FilePath) == path {
				rows = append(rows, row)
			}
		}
	}
	slices.SortFunc(rows, func(a, b service.LibraryRow) int { return cmp.Compare(a.FileName, b.FileName) })
	folder.deck = make([]int64, len(rows))
	for i, row := range rows {
		folder.deck[i] = row.ID
	}
	slices.SortFunc(rows, func(a, b service.LibraryRow) int {
		if date := cmp.Compare(b.CreatedAt, a.CreatedAt); date != 0 {
			return date
		}
		return cmp.Compare(b.ID, a.ID)
	})
	folder.rows = rows
}
