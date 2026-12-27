package nativeui

import (
	"context"
	"encoding/binary"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const windowsDropEffect transfer.Format = "Preferred DropEffect"
const clipboardCopyFailureTitle = "Couldn’t copy files"

var errClipboardCut = errors.New("Cut files cannot be pasted here. Copy the files first.")

type fileClipboard interface {
	ReadFiles() ([]string, error)
	WriteFiles(...string) error
}

type mygoFileClipboard struct{}

func (mygoFileClipboard) ReadFiles() ([]string, error) {
	formats := []transfer.Format{transfer.FileList, transfer.URIList}
	if runtime.GOOS == "windows" {
		// MyGo reads both formats under one native clipboard lock.
		formats = append(formats, windowsDropEffect)
	}
	data, err := mygo.Clipboard.Read(formats...)
	if err != nil {
		return nil, err
	}
	return filesFromClipboard(data)
}

func (mygoFileClipboard) WriteFiles(files ...string) error {
	return mygo.Clipboard.WriteFiles(files...)
}

func filesFromClipboard(data transfer.Data) ([]string, error) {
	if slices.Contains(data.Formats(), windowsDropEffect) {
		effect, err := data.Read(windowsDropEffect)
		// A MOVE bit or a malformed intent is not a safe copy offer.
		if err != nil || len(effect) < 4 || binary.LittleEndian.Uint32(effect)&2 != 0 {
			return nil, errClipboardCut
		}
	}
	return data.Files()
}

type clipboardScope struct {
	path                  string
	generation            uint64
	page                  workspacePage
	mode                  string
	folder                *assetFolderView
	ids                   []int64
	assetMenuID           int64
	inspector             *inspectorState
	drawer, drawerVisible bool
}

type clipboardPastePosition struct {
	place      bool
	x, y       float64
	worldWidth float64
	editStage  *canvasEditPasteStage
}

func (d *Desktop) clipboardBaseScopeOnUI() clipboardScope {
	if d.closed || d.loading || d.dispatcher == nil || d.workspace == nil || d.fileClipboard == nil ||
		d.lightbox != nil || d.inspectorModalOnUI() || d.settingsOpen || d.folderCreate != nil ||
		d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 || d.mediaPickerPending || d.modeReconciliationRequired {
		return clipboardScope{}
	}
	scope := clipboardScope{path: d.workspace.Repository.Path, generation: d.generation, page: d.page, mode: d.currentCanvasMode()}
	if scope.page == assetsPage {
		scope.folder = d.assetFolder
	}
	return scope
}

func (d *Desktop) drawerClipboardVisibleOnUI() bool {
	// Close changes assetsOpen before the next frame updates visibility.
	return d.canvasDrawers.assetsOpen && d.drawerAssetsVisibleOnUI()
}

func (d *Desktop) clipboardAssetsOwnSelectionOnUI() bool {
	return d.drawerOwnsAssetSelectionOnUI() || d.retainedAssetsUseCatalogOnUI() ||
		d.canvasDrawers.inspectorVisible && !d.focusCanvas && d.inspectorUsesAssetsSelectionOnUI()
}

func (d *Desktop) clipboardDrawerTargetOnUI() bool {
	return d.clipboardAssetsOwnSelectionOnUI() ||
		d.drawerAssetsVisibleOnUI() && d.canvasDrawers.assetsHandle.FocusWithin()
}

func (d *Desktop) currentClipboardScopeOnUI(copySelection bool) clipboardScope {
	return d.clipboardScopeOnSurfaceOnUI(copySelection, d.clipboardAssetsOwnSelectionOnUI())
}

func (d *Desktop) clipboardScopeOnSurfaceOnUI(copySelection, drawer bool) clipboardScope {
	scope := d.clipboardBaseScopeOnUI()
	if scope.path == "" {
		return scope
	}
	// Paste advances the repository generation. Let an in-flight folder
	// listing finish first so it cannot be stranded in its loading state.
	if !copySelection && (!d.assetLifecycleReadyOnUI() || d.workspace.Canvas == nil || d.paletteRescanPending ||
		(d.assetFolder != nil && d.assetFolder.pending)) {
		return clipboardScope{}
	}
	if drawer {
		scope.folder, scope.drawer, scope.drawerVisible = d.assetFolder, true, d.drawerClipboardVisibleOnUI()
		if copySelection {
			if scope.drawerVisible || d.retainedAssetsUseCatalogOnUI() {
				scope.ids = d.visibleClipboardIDsOnUI(d.canvasDrawers.assetsSelection)
			} else {
				// In the compact shell, the opposite drawer is closed, but
				// its verified selection stays owned by the docked Inspector.
				current := d.inspectorScopeOnUI()
				inspector := d.inspector
				if inspector == nil || !inspector.docked || !current.drawer || !inspector.scope.matches(current) {
					return clipboardScope{}
				}
				rows := d.assetsForInspectorScopeOnUI(current)
				if len(rows) != len(current.ids) || slices.ContainsFunc(rows, func(row service.LibraryRow) bool {
					return row.Trashed || row.Missing || row.FilePath == ""
				}) {
					return clipboardScope{}
				}
				scope.ids, scope.inspector = current.ids, inspector
			}
			if len(scope.ids) == 0 {
				return clipboardScope{}
			}
		}
		return scope
	}
	if copySelection {
		if d.selectedID <= 0 {
			return clipboardScope{}
		}
		if d.hasMultipleAssetListRowsOnUI() {
			scope.ids = d.assetListClipboardIDsOnUI()
			if len(scope.ids) == 0 {
				return clipboardScope{}
			}
			return scope
		}
		scope.ids = append([]int64{d.selectedID}, d.selectedCanvasIDs...)
		for _, id := range scope.ids {
			if scope.folder != nil {
				if !slices.ContainsFunc(scope.folder.rows, func(row service.LibraryRow) bool { return row.ID == id && !row.Trashed }) {
					return clipboardScope{}
				}
			} else if _, found := lightboxAsset(d.workspace, id); !found {
				return clipboardScope{}
			}
		}
	}
	return scope
}

// A file offer must contain every selected row or none of them.
func (d *Desktop) assetListClipboardIDsOnUI() []int64 {
	return d.visibleClipboardIDsOnUI(append([]int64{d.selectedID}, d.selectedAssetIDs...))
}

func (d *Desktop) visibleClipboardIDsOnUI(ids []int64) []int64 {
	if d.assetFolder != nil && (d.assetFolder.pending || d.assetFolder.failed) {
		return nil
	}
	if len(ids) == 0 {
		return nil
	}
	visible := make(map[int64]bool)
	for _, id := range d.currentVisibleAssetIDsOnUI() {
		visible[id] = true
	}
	if slices.ContainsFunc(ids, func(id int64) bool { return !visible[id] }) {
		return nil
	}
	remaining := make(map[int64]bool, len(ids))
	for _, id := range ids {
		remaining[id] = true
	}
	rows := d.workspace.assetSnapshot(d.assetStatus)
	if d.assetFolder != nil {
		rows = d.assetFolder.rows
	}
	for _, row := range rows {
		if !row.Trashed && !row.Missing && row.FilePath != "" {
			delete(remaining, row.ID)
		}
	}
	if len(remaining) != 0 {
		return nil
	}
	return ids
}

func (d *Desktop) clipboardScopeCurrentOnUI(want clipboardScope) bool {
	var got clipboardScope
	if want.drawer && want.assetMenuID > 0 {
		got = d.assetMenuClipboardForRowsOnUI(want.assetMenuID, d.assetMenuRowsForSurfaceOnUI(want.assetMenuID, true), true)
	} else if want.assetMenuID > 0 {
		got = d.assetMenuClipboardScopeOnUI(want.assetMenuID)
	} else {
		got = d.currentClipboardScopeOnUI(len(want.ids) > 0)
	}
	return want.path != "" && want.path == got.path && want.generation == got.generation &&
		want.page == got.page && (len(want.ids) != 0 || want.mode == got.mode) && want.folder == got.folder && want.drawer == got.drawer &&
		want.drawerVisible == got.drawerVisible && want.inspector == got.inspector && slices.Equal(want.ids, got.ids)
}

func (d *Desktop) registerFileClipboardShortcuts() {
	c := ui.Current()
	ui.Shortcut(ui.Cmd, ui.KeyC, func() {
		d.runOnUI(func() {
			if !c.FocusTakesText() {
				if d.clipboardDrawerTargetOnUI() {
					d.canvasDrawers.assetsActive = true
				}
				d.copyFilesOnUI()
			}
		})
	})
	ui.Shortcut(ui.Cmd, ui.KeyV, func() {
		d.runOnUI(func() {
			if c.FocusTakesText() {
				return
			}
			position, available := d.clipboardPastePositionOnUI()
			if available {
				if d.clipboardDrawerTargetOnUI() {
					d.canvasDrawers.assetsActive = true
				}
				d.pasteFilesOnUI(position)
			}
		})
	})
}

func (scope clipboardScope) placesOnCanvas() bool {
	return scope.page == canvasPage && !scope.drawer && scope.mode == string(workspaceToolbarEdit)
}

func (scope clipboardScope) stagesInEdit() bool {
	return scope.page == canvasPage && scope.drawer && scope.mode == string(workspaceToolbarEdit)
}

func (d *Desktop) clipboardPastePositionOnUI() (clipboardPastePosition, bool) {
	scope := d.clipboardScopeOnSurfaceOnUI(false, d.clipboardDrawerTargetOnUI())
	if scope.path == "" {
		return clipboardPastePosition{}, false
	}
	if scope.placesOnCanvas() {
		return d.canvasMediaCenterOnUI()
	}
	if scope.stagesInEdit() {
		if center, ok := d.canvasMediaCenterOnUI(); ok {
			return clipboardPastePosition{editStage: &canvasEditPasteStage{
				center: chronolayout.Point{X: center.x, Y: center.y}, worldWidth: center.worldWidth,
			}}, true
		}
	}
	return clipboardPastePosition{}, true
}

func (d *Desktop) canvasMediaCenterOnUI() (clipboardPastePosition, bool) {
	if d.workspace == nil || !d.canvasHost.Valid() {
		return clipboardPastePosition{}, false
	}
	view, bounds := d.workspace.Viewport, d.canvasHost.Bounds()
	if !validArrangeBounds(view, bounds) {
		return clipboardPastePosition{}, false
	}
	return clipboardPastePosition{
		place: true, worldWidth: float64(bounds.W) / view.Zoom,
		x: (float64(bounds.W)/2 - view.X) / view.Zoom,
		y: (float64(bounds.H)/2 - view.Y) / view.Zoom,
	}, true
}

func (d *Desktop) copyFilesOnUI() {
	d.copyFilesForScopeOnUI(d.currentClipboardScopeOnUI(true))
}

func (d *Desktop) copyFilesForScopeOnUI(scope clipboardScope) {
	if scope.path == "" || d.clipboardStageDir == "" || d.clipboardCopyPending || d.nativeFileBatch != nil {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	clipboard, dispatcher, staging := d.fileClipboard, d.dispatcher, d.clipboardStageDir
	workspace, revision := d.workspace, d.assetFileActionRevision
	sources := make([]assetFileSource, len(scope.ids))
	for i, id := range scope.ids {
		sources[i] = d.assetFileSourceOnUI(scope.folder, id)
	}
	ctx, job := d.beginNativeFileBatchOnUI("Copying", len(scope.ids))
	d.clipboardCopyPending = true
	d.clipboardCopySequence++
	sequence := d.clipboardCopySequence
	current := func() bool {
		if d.workspace != workspace || d.assetFileActionRevision != revision ||
			d.clipboardCopySequence != sequence || !d.clipboardScopeCurrentOnUI(scope) {
			return false
		}
		for i, id := range scope.ids {
			if sources[i] != d.assetFileSourceOnUI(scope.folder, id) {
				return false
			}
		}
		return true
	}
	d.errorText = ""
	progress := d.fileBatchReporter(job)
	go func() {
		defer done()
		staged, err := service.StageClipboardCopyContext(ctx, scope.path, scope.ids, staging, progress)
		// Queueing a native callback does not guarantee that it runs. Close
		// and the callback compete for the stage under the same state lock.
		d.stateMu.Lock()
		closed := d.closed
		if !closed && d.generation == scope.generation {
			d.clipboardStaged = staged
			staged = service.ClipboardCopy{}
		}
		d.stateMu.Unlock()
		removeUnpublishedClipboard(staged)
		if closed {
			return
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				d.clipboardCopyPending = false
				d.finishNativeFileBatchOnUI(job)
				d.stateMu.Lock()
				staged := d.takeClipboardStageLocked()
				d.stateMu.Unlock()
				if !current() || job.canceling || isOnlyContextCancellation(err) {
					d.deferUIEffect(func() { removeUnpublishedClipboard(staged) })
					return
				}
				if err != nil {
					d.clipboardFailureOnUI("copy", scope, err)
					return
				}
				d.deferUIEffect(func() {
					// Native clipboard ownership can pump platform callbacks.
					// Do not hold the Desktop UI boundary while publishing.
					if !d.isCurrent(scope.generation) {
						removeUnpublishedClipboard(staged)
						return
					}
					// Never send an empty write: the host interprets it as Clear.
					if len(staged.Files) == 0 {
						return
					}
					if err := clipboard.WriteFiles(staged.Files...); err != nil {
						removeUnpublishedClipboard(staged)
						d.runOnUI(func() {
							if current() {
								d.clipboardFailureOnUI("copy", scope, err)
							}
						})
						return
					}
					d.runOnUI(func() {
						if current() {
							d.clearWorkspaceActionFailureOnUI(clipboardCopyFailureTitle, assetFailureScope("copy", scope.ids))
						}
					})
					go func() {
						if err := service.PruneClipboardCopies(staging, time.Now()); err != nil {
							log.Printf("native clipboard operation=prune cause=%T: %v", err, err)
						}
					}()
				})
			})
		})
	}()
}

func (d *Desktop) takeClipboardStageLocked() service.ClipboardCopy {
	stage := d.clipboardStaged
	d.clipboardStaged = service.ClipboardCopy{}
	return stage
}

func removeUnpublishedClipboard(staged service.ClipboardCopy) {
	if staged.Directory != "" {
		if err := os.RemoveAll(staged.Directory); err != nil {
			log.Printf("native clipboard operation=cleanup cause=%T: %v", err, err)
		}
	}
}

func (d *Desktop) pasteFilesOnUI(position clipboardPastePosition) {
	scope := d.currentClipboardScopeOnUI(false)
	if scope.path == "" || position.place != scope.placesOnCanvas() || position.editStage != nil && !scope.stagesInEdit() {
		return
	}
	clipboard, repository := d.fileClipboard, d.workspace.Repository
	d.deferUIEffect(func() {
		paths, err := clipboard.ReadFiles()
		d.runOnUI(func() {
			if !d.clipboardScopeCurrentOnUI(scope) {
				return
			}
			if err != nil {
				d.clipboardFailureOnUI("paste", scope, err)
				return
			}
			if len(paths) == 0 {
				d.clipboardFailureOnUI("paste", scope, transfer.ErrFormat)
				return
			}
			selected := slices.Clone(paths)
			result := nativeMediaImportResult{place: position.place, editStage: position.editStage}
			d.startFileBatchImportOnUI(repository, result, len(selected), func(ctx context.Context, progress func(service.FileBatchProgress)) ([]int64, error) {
				return service.ImportClipboardFilesContext(ctx, scope.path, selected, position.place, position.x, position.y, progress)
			})
		})
	})
}

func (d *Desktop) clipboardFailureOnUI(action string, scope clipboardScope, err error) {
	log.Printf("native clipboard operation=%s cause=%T: %v", action, err, err)
	title := "Couldn’t paste files"
	if action == "copy" {
		title = clipboardCopyFailureTitle
	}
	var reason string
	switch {
	case errors.Is(err, errClipboardCut):
		reason = errClipboardCut.Error()
	case errors.Is(err, transfer.ErrFormat):
		reason = "The clipboard contains no media files."
	case action == "copy":
		reason = "Could not copy the selected files."
	default:
		reason = "Could not read files from the clipboard."
	}
	d.showScopedWorkspaceActionFailureOnUI(title, reason, assetFailureScope(action, scope.ids))
}

func clipboardStageDirectory() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "loom", "native-clipboard")
}
