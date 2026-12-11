package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

// Folder moves use a private, same-window value, separate from the Canvas
// placement and external file transfer types.
type assetFolderDrag struct {
	workspace            *WorkspaceData
	folder               *assetFolderView
	generation, revision uint64
	id                   int64
}

type assetFolderMoveState struct {
	generation uint64
	pending    bool
	notice     string
}

func (d *Desktop) assetFolderMovePendingOnUI() bool {
	s := d.assetFolderMove
	return s != nil && s.generation == d.generation && s.pending
}

func (d *Desktop) assetFolderMoveNoticeOnUI() string {
	if s := d.assetFolderMove; s != nil && s.generation == d.generation {
		return s.notice
	}
	return ""
}

func (d *Desktop) assetFolderDropReadyOnUI() bool {
	return service.InspectorMoveSupported() && d.assetFolderMutationReadyOnUI() && d.folderCreate == nil
}

func (d *Desktop) bindAssetFolderDragOnUI(row ui.Element, asset service.LibraryRow) {
	if !d.assetFolderDropReadyOnUI() || asset.ID <= 0 || asset.Trashed || asset.Missing {
		return
	}
	row.Drag(assetFolderDrag{
		workspace: d.workspace, folder: d.assetFolder, generation: d.generation,
		revision: d.paletteContextRevision, id: asset.ID,
	})
}

func (d *Desktop) assetFolderDragCurrentOnUI(source assetFolderDrag) bool {
	return d.assetFolderDropReadyOnUI() && source.id > 0 && source.workspace == d.workspace &&
		source.folder == d.assetFolder && source.generation == d.generation && source.revision == d.paletteContextRevision
}

func (d *Desktop) assetFolderDropActionOnUI(theme *ui.Theme) func(ui.Element, string) {
	if !d.assetFolderDropReadyOnUI() {
		return nil
	}
	return func(button ui.Element, destination string) {
		if source, ok := ui.DragOver[assetFolderDrag](button); ok && d.assetFolderDragCurrentOnUI(source) {
			button.Background(theme.Selection)
		}
		if source, ok := ui.Drop[assetFolderDrag](button); ok {
			d.startAssetFolderMoveOnUI(source, destination)
		}
	}
}

type assetFolderMoveFile struct {
	id      int64
	oldPath string
	newPath string
}

type assetFolderMoveResult struct {
	oldPath string
	image   *service.ImageInfo
	err     error
}

func (d *Desktop) startAssetFolderMoveOnUI(source assetFolderDrag, destination string) {
	if !d.assetFolderDragCurrentOnUI(source) {
		return
	}
	visible := d.currentVisibleAssetIDsOnUI()
	if !slices.Contains(visible, source.id) {
		return
	}
	ids := d.visibleAssetListSelectionOnUI(visible)
	if !slices.Contains(ids, source.id) {
		ids = []int64{source.id}
	}
	files := make([]assetFolderMoveFile, 0, len(ids))
	for _, row := range source.folder.rows {
		if slices.Contains(ids, row.ID) {
			files = append(files, assetFolderMoveFile{
				id: row.ID, oldPath: row.FilePath, newPath: filepath.Join(destination, row.FileName),
			})
		}
	}
	if len(files) != len(ids) || len(files) == 0 {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	generation, repo := source.generation, d.workspace.Repository.Path
	state := &assetFolderMoveState{generation: generation, pending: true, notice: "Moving assets…"}
	d.assetFolderMove = state
	go func() {
		defer done()
		results := make([]assetFolderMoveResult, 0, len(files))
		for _, file := range files {
			if !d.isCurrent(generation) {
				return
			}
			results = append(results, moveAssetToFolder(repo, file))
		}
		d.dispatch(generation, func() {
			if d.assetFolderMove != state || d.workspace == nil || d.workspace.Repository.Path != repo {
				return
			}
			d.finishAssetFolderMoveOnUI(state, results)
		})
	}()
}

func moveAssetToFolder(repo string, file assetFolderMoveFile) assetFolderMoveResult {
	result := assetFolderMoveResult{oldPath: file.oldPath}
	identity := store.MoveFileIdentity(repo, file.oldPath)
	move, err := service.PrepareInspectorMove(context.Background(), repo, file.id, file.oldPath, identity, file.newPath)
	if err == nil {
		path, moveErr := move.Apply()
		move.Close()
		err = moveErr
		if err == nil {
			image, lookupErr := (&service.ImageService{}).GetImage(repo, file.id)
			if lookupErr != nil || image == nil || image.FilePath != path || image.Trashed || image.Missing ||
				store.MoveFileIdentity(repo, path) != identity {
				err = errors.Join(store.ErrMoveUnconfirmed, lookupErr)
			} else {
				result.image = image
			}
		}
	}
	if err != nil {
		log.Printf("native folder operation=move asset_id=%d cause_type=%T", file.id, err)
	}
	result.err = err
	return result
}

func (d *Desktop) finishAssetFolderMoveOnUI(state *assetFolderMoveState, results []assetFolderMoveResult) {
	moved, collisions, uncertain := 0, 0, 0
	for _, result := range results {
		switch {
		case result.image != nil:
			d.updateRenamedAssetOnUI(result.oldPath, *result.image)
			moved++
		case errors.Is(result.err, store.ErrMoveCollision):
			collisions++
		case errors.Is(result.err, store.ErrMoveUnconfirmed):
			uncertain++
		}
	}
	state.pending = false
	state.notice = fmt.Sprintf("%d of %d assets moved.", moved, len(results))
	if collisions > 0 {
		state.notice += " The destination already contains a file with the same name."
	}
	if uncertain > 0 {
		state.notice += " A move could not be confirmed. Reopen the repository before retrying."
	} else if moved+collisions < len(results) {
		state.notice += " Check the source files and folder permissions before trying again."
	}
	d.deferUIEffect(d.dispatcher.Invalidate)
}
