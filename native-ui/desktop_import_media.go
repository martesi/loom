package nativeui

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo"

	"loom/internal/repoapp"
	"loom/internal/service"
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
	return d.assetLifecycleReadyOnUI() && d.mediaPicker != nil && !d.lightboxSavePending && d.workspace.Canvas != nil &&
		!d.inspectorModalOnUI() && !d.promptLibrary.open && d.trashConfirmation == nil && d.folderCreate == nil &&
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
				d.errorText = "Could not open the file picker."
				d.deferUIEffect(d.dispatcher.Invalidate)
				return
			}
			if len(paths) == 0 {
				return
			}
			selected := slices.Clone(paths)
			d.startNativeMediaImportOnUI(repo, false, func() ([]int64, error) {
				return service.ImportPickedMedia(repo.Path, selected)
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
			return nil, nil, fmt.Errorf("files were imported, but the workspace could not refresh: %w", err)
		}
		result.ids = ids
		workspace.nativeMediaImport = &result
		return workspace, nil, nil
	}, navigationTransition{kind: navigationNativeMediaImport})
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
