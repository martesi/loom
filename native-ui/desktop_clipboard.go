package nativeui

import (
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
)

const windowsDropEffect transfer.Format = "Preferred DropEffect"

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
	path       string
	generation uint64
	page       workspacePage
	mode       string
	folder     *assetFolderView
	ids        []int64
}

type clipboardPastePosition struct {
	place bool
	x, y  float64
}

func (d *Desktop) currentClipboardScopeOnUI(copySelection bool) clipboardScope {
	if d.closed || d.loading || d.dispatcher == nil || d.workspace == nil || d.fileClipboard == nil ||
		d.lightbox != nil || d.inspectorModalOnUI() || d.promptLibrary.open || d.settingsOpen || d.folderCreate != nil ||
		d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 || d.mediaPickerPending || d.modeReconciliationRequired {
		return clipboardScope{}
	}
	scope := clipboardScope{path: d.workspace.Repository.Path, generation: d.generation, page: d.page, mode: d.currentCanvasMode()}
	// Paste advances the repository generation. Let an in-flight folder
	// listing finish first so it cannot be stranded in its loading state.
	if !copySelection && (!d.assetLifecycleReadyOnUI() || d.workspace.Canvas == nil || d.paletteRescanPending ||
		(d.assetFolder != nil && d.assetFolder.pending)) {
		return clipboardScope{}
	}
	if scope.page == assetsPage {
		scope.folder = d.assetFolder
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
	if d.assetFolder != nil && (d.assetFolder.pending || d.assetFolder.failed) {
		return nil
	}
	ids := d.visibleAssetListSelectionOnUI(d.currentVisibleAssetIDsOnUI())
	if len(ids) != 1+len(d.selectedAssetIDs) {
		return nil
	}
	remaining := make(map[int64]bool, len(ids))
	for _, id := range ids {
		remaining[id] = true
	}
	for _, row := range d.assetSelectionRowsOnUI() {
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
	got := d.currentClipboardScopeOnUI(len(want.ids) > 0)
	return want.path != "" && want.path == got.path && want.generation == got.generation &&
		want.page == got.page && want.mode == got.mode && want.folder == got.folder && slices.Equal(want.ids, got.ids)
}

func (d *Desktop) registerFileClipboardShortcuts(c *ui.Context) {
	scope := d.currentClipboardScopeOnUI(false)
	position, available := d.clipboardPastePositionOnUI(c)
	c.OnWindowShortcut(ui.Cmd, ui.KeyC, func() {
		d.runOnUI(func() {
			if !d.palette.Open {
				d.copyFilesOnUI()
			}
		})
	})
	if available {
		c.OnWindowShortcut(ui.Cmd, ui.KeyV, func() {
			d.runOnUI(func() {
				if !d.palette.Open && d.clipboardScopeCurrentOnUI(scope) {
					d.pasteFilesOnUI(position)
				}
			})
		})
	}
}

func (d *Desktop) paletteActionAllowedOnUI(id string) bool {
	return id == "paste-media" && d.page == assetsPage || paletteActionAllowedInMode(id, d.currentCanvasMode())
}

func (d *Desktop) clipboardPastePositionOnUI(c *ui.Context) (clipboardPastePosition, bool) {
	if d.currentClipboardScopeOnUI(false).path == "" {
		return clipboardPastePosition{}, false
	}
	if d.page == assetsPage {
		return clipboardPastePosition{}, true
	}
	if !paletteActionAllowedInMode("paste-media", d.currentCanvasMode()) {
		return clipboardPastePosition{}, false
	}
	return d.canvasMediaCenterOnUI(c)
}

func (d *Desktop) canvasMediaCenterOnUI(c *ui.Context) (clipboardPastePosition, bool) {
	if c == nil {
		return clipboardPastePosition{}, false
	}
	view, bounds := d.workspace.Viewport, d.canvasHost.Bounds(c)
	if !validArrangeBounds(view, bounds) {
		return clipboardPastePosition{}, false
	}
	return clipboardPastePosition{
		place: true,
		x:     (float64(bounds.W)/2 - view.X) / view.Zoom,
		y:     (float64(bounds.H)/2 - view.Y) / view.Zoom,
	}, true
}

func (d *Desktop) copyFilesOnUI() {
	scope := d.currentClipboardScopeOnUI(true)
	if scope.path == "" || d.clipboardStageDir == "" || d.clipboardCopyPending {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	clipboard, dispatcher, staging := d.fileClipboard, d.dispatcher, d.clipboardStageDir
	d.clipboardCopyPending = true
	d.errorText = ""
	go func() {
		defer done()
		staged, err := service.StageClipboardCopy(scope.path, scope.ids, staging)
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
				d.stateMu.Lock()
				staged := d.takeClipboardStageLocked()
				d.stateMu.Unlock()
				if !d.clipboardScopeCurrentOnUI(scope) {
					d.deferUIEffect(func() { removeUnpublishedClipboard(staged) })
					return
				}
				if err != nil {
					d.clipboardFailureOnUI("copy", err)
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
							if d.clipboardScopeCurrentOnUI(scope) {
								d.clipboardFailureOnUI("copy", err)
							}
						})
						return
					}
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
	if scope.path == "" || position.place != (scope.page == canvasPage) {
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
				d.clipboardFailureOnUI("paste", err)
				return
			}
			if len(paths) == 0 {
				d.clipboardFailureOnUI("paste", transfer.ErrFormat)
				return
			}
			selected := slices.Clone(paths)
			d.startNativeMediaImportOnUI(repository, position.place, func() ([]int64, error) {
				return service.ImportClipboardFiles(scope.path, selected, position.place, position.x, position.y)
			})
		})
	})
}

func (d *Desktop) clipboardFailureOnUI(action string, err error) {
	log.Printf("native clipboard operation=%s cause=%T: %v", action, err, err)
	switch {
	case errors.Is(err, errClipboardCut):
		d.errorText = errClipboardCut.Error()
	case errors.Is(err, transfer.ErrFormat):
		d.errorText = "The clipboard contains no media files."
	case action == "copy":
		d.errorText = "Could not copy the selected files."
	default:
		d.errorText = "Could not read files from the clipboard."
	}
}

func clipboardStageDirectory() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "loom", "native-clipboard")
}
