package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"

	"github.com/egoist/mygo"

	"loom/internal/repoapp"
	"loom/internal/service"
)

var (
	errNativeImportRefresh = errors.New("files were imported, but the workspace could not refresh")
	errNativeImportStage   = errors.New("files were imported, but could not be staged on Canvas")
)

type mediaPicker func(title string) ([]string, error)

func windowMediaPicker(window *mygo.Window) mediaPicker {
	return func(title string) ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: window, Title: title, ButtonLabel: "Import", Multiple: true,
		})
	}
}

type nativeMediaImportResult struct {
	ids       []int64
	place     bool
	editStage *canvasEditPasteStage
}

func (d *Desktop) mediaPickerReadyOnUI() bool {
	return d.assetLifecycleReadyOnUI() && d.mediaPicker != nil && d.workspace.Canvas != nil &&
		!d.inspectorModalOnUI() && d.trashConfirmation == nil && d.folderCreate == nil &&
		!d.paletteRescanPending && (d.assetFolder == nil || !d.assetFolder.pending)
}

func (d *Desktop) importMediaOnUI() {
	if d.mediaPickerPending || !d.mediaPickerReadyOnUI() {
		return
	}
	repo, generation, page, folder := d.workspace.Repository, d.generation, d.page, d.assetFolder
	pick := d.mediaPicker
	current := func() bool {
		return d.mediaPickerReadyOnUI() && d.generation == generation &&
			d.workspace.Repository.Path == repo.Path && d.page == page && d.assetFolder == folder
	}
	d.mediaPickerPending = true
	d.deferUIEffect(func() {
		// The native dialog can pump events while it is open. Do not hold the
		// UI lock or trust the remembered destination when it returns.
		var ready bool
		d.runOnUI(func() {
			ready = current()
			if !ready {
				d.mediaPickerPending = false
			}
		})
		if !ready {
			return
		}
		paths, err := pick("Import media to " + repo.Name)
		d.runOnUI(func() {
			d.mediaPickerPending = false
			if !current() {
				return
			}
			if err != nil {
				log.Printf("native media failure operation=picker cause=%T: %v", err, err)
				d.showWorkspaceActionFailureOnUI("Couldn’t open the file picker", "Try Import media again.")
				d.deferUIEffect(d.dispatcher.Invalidate)
				return
			}
			if len(paths) == 0 {
				return
			}
			selected := slices.Clone(paths)
			d.startFileBatchImportOnUI(repo, nativeMediaImportResult{}, len(selected), func(ctx context.Context, progress func(service.FileBatchProgress)) ([]int64, error) {
				return service.ImportPickedMediaContext(ctx, repo.Path, selected, progress)
			})
		})
	})
}

func (d *Desktop) startNativeMediaImportOnUI(repository repoapp.Repository, place bool, run func() ([]int64, error)) {
	d.startNativeMediaImportWithContextOnUI(repository, place, func(context.Context) ([]int64, error) { return run() })
}

func (d *Desktop) startNativeMediaImportWithContextOnUI(repository repoapp.Repository, place bool, run func(context.Context) ([]int64, error)) {
	d.startNativeMediaImportToOnUI(repository, nativeMediaImportResult{place: place}, run)
}

func (d *Desktop) startNativeMediaImportToOnUI(repository repoapp.Repository, result nativeMediaImportResult, run func(context.Context) ([]int64, error)) {
	if d.modeCommandID != 0 {
		return
	}
	canvas := *d.workspace.Canvas
	canvas.Images = slices.Clone(canvas.Images)
	d.startNavigationOnUI(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		ids, err := run(ctx)
		if err != nil {
			return nil, nil, err
		}
		workspace, err := loadWorkspaceAfterMediaImport(ctx, repository, canvas, ids)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", errNativeImportRefresh, err)
		}
		result.ids = ids
		workspace.nativeMediaImport = &result
		return workspace, nil, nil
	}, navigationTransition{kind: navigationNativeMediaImport})
}

func (d *Desktop) reportNativeMediaImportFailureOnUI(err error) {
	if isOnlyContextCancellation(err) {
		return
	}
	log.Printf("native media failure operation=import cause=%T: %v", err, err)
	title, reason := "Couldn’t import media", "Check the selected files and try again."
	switch {
	case errors.Is(err, errNativeImportStage):
		title, reason = "Couldn’t place imported files", "Files were imported but not placed on Canvas. Find them in Assets."
	case errors.Is(err, errNativeImportRefresh):
		title, reason = "Couldn’t refresh imported media", "Files were imported. Rescan the repository before trying again."
	case errors.Is(err, service.ErrNativeImportMoveUnsupported):
		reason = "Choose Copy or Link in Settings, then try again."
	case errors.Is(err, service.ErrNativeImportDropNotLocal):
		reason = "The drop contains a path that is not a local media file."
	case errors.Is(err, errRepositoryNavigationQueueUnavailable):
		reason = "The repository queue is unavailable. Try again."
	}
	d.showWorkspaceActionFailureOnUI(title, reason)
}

func (d *Desktop) installNativeMediaImportOnUI(result *nativeMediaImportResult) {
	if result == nil || len(result.ids) == 0 {
		return
	}
	if result.place {
		d.changePageOnUI(canvasPage)
		d.setCanvasSelectionOnUI(result.ids)
		return
	}
	if d.page == canvasPage {
		if d.preparePaletteAssetRevealOnUI(result.ids[0]) {
			drawers := &d.canvasDrawers
			drawers.assetsWorkspace = d.workspace
			drawers.assetsSelection = slices.Clone(result.ids)
			drawers.assetsAnchor, drawers.assetsActive, drawers.assetsRevealID = result.ids[0], true, result.ids[0]
		}
		return
	}
	d.revealPaletteAssetOnUI(result.ids[0])
	d.selectedCanvasIDs = slices.Clone(result.ids[1:])
}
