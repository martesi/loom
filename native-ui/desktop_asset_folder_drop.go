package nativeui

import loomStyle "github.com/egoist/mygo/style"

import (
	"cmp"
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
	drawer               bool
	selectionRevision    *uint64
}

type assetFolderMoveState struct {
	generation uint64
	pending    bool
	failed     bool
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

func (d *Desktop) assetFolderDropReadyOnUI(drawer bool) bool {
	return service.InspectorMoveSupported() && d.assetFolderMutationReadyForSurfaceOnUI(drawer) && d.folderCreate == nil
}

func (d *Desktop) assetFolderDragSourceOnUI(asset service.LibraryRow, drawer bool) assetFolderDrag {
	if !d.assetFolderDropReadyOnUI(drawer) || asset.ID <= 0 || asset.Trashed || asset.Missing {
		return assetFolderDrag{}
	}
	return assetFolderDrag{
		workspace: d.workspace, folder: d.assetFolder, generation: d.generation,
		revision: d.paletteContextRevision, id: asset.ID, drawer: drawer,
	}
}

func (d *Desktop) bindAssetFolderDragOnUI(row ui.Element, asset service.LibraryRow) {
	if source := d.assetFolderDragSourceOnUI(asset, false); source.id != 0 {
		row.Drag(source)
	}
}

func (d *Desktop) assetFolderDragCurrentOnUI(source assetFolderDrag) bool {
	revision := source.revision
	if source.selectionRevision != nil && *source.selectionRevision != 0 {
		revision = *source.selectionRevision
	}
	return d.assetFolderDropReadyOnUI(source.drawer) && source.id > 0 && source.workspace == d.workspace &&
		source.folder == d.assetFolder && source.generation == d.generation && revision == d.paletteContextRevision
}

func (d *Desktop) assetFolderDropActionOnUI() func(ui.Element, string) {
	if !d.assetFolderDropReadyOnUI(false) {
		return nil
	}
	return func(button ui.Element, destination string) {
		c := ui.Current()
		hover := ui.NewSignal(false)
		button.Style(loomStyle.Dynamic(func() loomStyle.Attr {
			if hover.Get() {
				return loomStyle.Background(c.Theme().Selection)
			}
			return loomStyle.Background(loomStyle.Transparent)
		})).OnDragOver(func(source assetFolderDrag, over bool) {
			d.runOnUI(func() { hover.Set(over && d.assetFolderDragCurrentOnUI(source)) })
		}).OnDrop(func(source assetFolderDrag, _ ui.Point) {
			d.runOnUI(func() {
				if d.assetFolderDragCurrentOnUI(source) {
					d.startAssetFolderMoveOnUI(source, destination)
				}
			})
		})
	}
}

func (d *Desktop) drawerFolderDropActionOnUI(theme *ui.Theme) func(ui.Element, string) {
	if !d.assetFolderDropReadyOnUI(true) {
		return nil
	}
	return func(button ui.Element, destination string) {
		hover := ui.NewSignal(false)
		button.Style(loomStyle.Dynamic(func() loomStyle.Attr {
			if hover.Get() {
				return loomStyle.Background(theme.Selection)
			}
			return loomStyle.Background(loomStyle.Transparent)
		})).OnDragOver(func(source canvasShelfAssetSource, over bool) {
			d.runOnUI(func() { hover.Set(over && d.assetFolderDragCurrentOnUI(source.folderMove)) })
		}).OnDrop(func(source canvasShelfAssetSource, _ ui.Point) {
			d.runOnUI(func() {
				if d.assetFolderDragCurrentOnUI(source.folderMove) && source.folderMove.drawer {
					d.startAssetFolderMoveOnUI(source.folderMove, destination)
				}
			})
		})
	}
}

type assetFolderMoveFile struct {
	row     service.LibraryRow
	newPath string
}

type assetFolderMoveResult struct {
	before service.LibraryRow
	image  *service.ImageInfo
	err    error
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
	if source.drawer {
		ids = slices.DeleteFunc(slices.Clone(d.canvasDrawers.assetsSelection), func(id int64) bool {
			return !slices.Contains(visible, id)
		})
	}
	if !slices.Contains(ids, source.id) {
		ids = []int64{source.id}
	}
	files := make([]assetFolderMoveFile, 0, len(ids))
	for _, row := range source.folder.rows {
		if slices.Contains(ids, row.ID) {
			files = append(files, assetFolderMoveFile{
				row: row, newPath: filepath.Join(destination, row.FileName),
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
	d.cancelAssetFolderRevealOnUI()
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
	result := assetFolderMoveResult{before: file.row}
	identity := store.MoveFileIdentity(repo, file.row.FilePath)
	move, err := service.PrepareInspectorMove(context.Background(), repo, file.row.ID, file.row.FilePath, identity, file.newPath)
	if err == nil {
		path, moveErr := move.Apply()
		move.Close()
		err = moveErr
		if err == nil {
			image, lookupErr := (&service.ImageService{}).GetImage(repo, file.row.ID)
			if lookupErr != nil || image == nil || image.FilePath != path || image.Trashed || image.Missing ||
				store.MoveFileIdentity(repo, path) != identity {
				err = errors.Join(store.ErrMoveUnconfirmed, lookupErr)
			} else {
				result.image = image
			}
		}
	}
	if err != nil {
		log.Printf("native folder operation=move asset_id=%d cause_type=%T", file.row.ID, err)
	}
	result.err = err
	return result
}

func (d *Desktop) finishAssetFolderMoveOnUI(state *assetFolderMoveState, results []assetFolderMoveResult) {
	moved, collisions, uncertain := 0, 0, 0
	for _, result := range results {
		switch {
		case result.image != nil:
			d.updateRenamedAssetOnUI(result.before.FilePath, *result.image)
			if folder := d.assetFolder; folder != nil && !folder.failed {
				after := result.before
				after.FileName, after.FilePath, after.ThumbURL = result.image.FileName, result.image.FilePath, result.image.ThumbURL
				change := assetFolderPathChange{result.before.FilePath, after}
				repo := d.workspace.Repository.Path
				if folder.containsPath(repo, change.before) || folder.containsPath(repo, change.after.FilePath) {
					if folder.pending {
						folder.pendingMoves = append(folder.pendingMoves, change)
					} else {
						folder.applyPathChange(repo, change)
					}
				}
			}
			moved++
		case errors.Is(result.err, store.ErrMoveCollision):
			collisions++
		case errors.Is(result.err, store.ErrMoveUnconfirmed):
			uncertain++
		}
	}
	d.pruneDrawerAssetSelectionOnUI()
	state.pending, state.failed = false, moved != len(results)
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

// Replay only proven moves into a listing that may have been read before
// those moves committed. Applying an arrival is safe if the listing already
// contains its new path; leave the listing's newer metadata intact.
type assetFolderPathChange struct {
	before string
	after  service.LibraryRow
}

func (folder *assetFolderView) containsPath(repo, path string) bool {
	rel, err := filepath.Rel(filepath.Join(repo, folder.path), filepath.Dir(path))
	return err == nil && rel == "."
}

func (folder *assetFolderView) applyPathChange(repo string, change assetFolderPathChange) {
	id := change.after.ID
	index := slices.IndexFunc(folder.rows, func(row service.LibraryRow) bool { return row.ID == id })
	if folder.containsPath(repo, change.after.FilePath) {
		if index >= 0 {
			return
		}
		folder.rows = append(folder.rows, change.after)
		slices.SortFunc(folder.rows, func(a, b service.LibraryRow) int {
			if date := cmp.Compare(b.CreatedAt, a.CreatedAt); date != 0 {
				return date
			}
			return cmp.Compare(b.ID, a.ID)
		})
		paths := make(map[int64]string, len(folder.rows))
		for _, row := range folder.rows {
			paths[row.ID] = row.FilePath
		}
		folder.deck = append(folder.deck, id)
		slices.SortFunc(folder.deck, func(a, b int64) int { return cmp.Compare(paths[a], paths[b]) })
	} else if index >= 0 && folder.rows[index].FilePath == change.before {
		folder.rows = slices.Delete(folder.rows, index, index+1)
		folder.deck = slices.DeleteFunc(folder.deck, func(member int64) bool { return member == id })
	}
}
