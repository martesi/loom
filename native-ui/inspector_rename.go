package nativeui

import (
	"cmp"
	"errors"
	"log"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderInspectorRename(c *ui.Context, s *inspectorState) {
	if len(s.records) != 1 || s.records[0].image.Missing {
		return
	}
	image := s.records[0].image
	disabled := s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI()
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		ui.TextInput(c, &s.draftName).Grow(1).Label("Rename file").Disabled(disabled).Bind(&s.nameField)
		name := strings.TrimSpace(s.draftName)
		if ui.Button(c, "Rename").Disabled(disabled || name == "" || name == image.FileName).Clicked() {
			d.submitInspectorRenameOnUI(s, image, name)
		}
	})
	if !disabled && s.focusTarget == "rename" {
		s.nameField.Focus(c)
		s.focusTarget = ""
	}
}

func (d *Desktop) submitInspectorRenameOnUI(s *inspectorState, image service.ImageInfo, name string) {
	if d.inspector != s || s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI() ||
		!d.inspectorScopeCurrentOnUI(s.scope) || len(s.scope.ids) != 1 || s.scope.ids[0] != image.ID || image.Missing {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	s.busy, s.message = true, ""
	scope := s.scope
	go func() {
		defer done()
		path, err := service.RenameImageFile(scope.path, image.ID, image.FilePath, name)
		var updated *service.ImageInfo
		if path != "" {
			var readErr error
			updated, readErr = (&service.ImageService{}).GetImage(scope.path, image.ID)
			if readErr != nil || updated == nil || updated.FilePath != path || updated.Missing || updated.Trashed {
				updated = nil
				err = errors.Join(err, service.ErrImageRenameUnconfirmed, readErr)
			}
		}
		d.dispatch(scope.generation, func() {
			d.finishInspectorRenameOnUI(s, image.FilePath, updated, err)
		})
	}()
}

func (d *Desktop) finishInspectorRenameOnUI(s *inspectorState, oldPath string, updated *service.ImageInfo, err error) {
	message := "No change to the file name."
	reconcile := errors.Is(err, service.ErrImageRenameUnconfirmed)
	if updated != nil && (err == nil || reconcile) && d.workspace != nil && d.workspace.Repository.Path == s.scope.path {
		d.updateRenamedAssetOnUI(oldPath, *updated)
	}
	switch {
	case err == nil && updated != nil:
		message = "Renamed to " + updated.FileName + "."
	case errors.Is(err, service.ErrInvalidImageName):
		message = "Enter a valid media file name without a folder path."
	case errors.Is(err, service.ErrStaleImagePath):
		message = "The selected file changed or is unavailable. Reopen Inspector."
	case err != nil:
		log.Printf("native inspector operation=rename cause_type=%T: %v", err, err)
		message = "Rename failed. Check the file and try again."
		if reconcile {
			message = "Rename could not be confirmed. Reopen the repository before retrying."
			if updated != nil {
				message = "Rename could not be confirmed. The file location was refreshed."
			}
		}
	}
	if d.inspector != s || !d.inspectorScopeCurrentOnUI(s.scope) {
		return
	}
	s.busy, s.message = false, message
	if updated != nil && (err == nil || reconcile) {
		s.records[0].image = *updated
		s.draftName = updated.FileName
	}
}

func (d *Desktop) updateRenamedAssetOnUI(oldPath string, renamed service.ImageInfo) {
	id := renamed.ID
	update := func(rows []service.LibraryRow) {
		for i := range rows {
			if rows[i].ID == id && rows[i].FilePath == oldPath {
				rows[i].FileName, rows[i].FilePath, rows[i].ThumbURL = renamed.FileName, renamed.FilePath, renamed.ThumbURL
				break
			}
		}
	}
	update(d.workspace.Assets)
	update(d.workspace.ArchivedAssets)
	if row, ok := d.workspace.relations.active[id]; ok && row.FilePath == oldPath {
		row.FileName, row.FilePath, row.ThumbURL = renamed.FileName, renamed.FilePath, renamed.ThumbURL
		d.workspace.relations.active[id] = row
	}
	if canvas := d.workspace.Canvas; canvas != nil {
		for i := range canvas.Images {
			if canvas.Images[i].ID == id && canvas.Images[i].FilePath == oldPath {
				// Canvas poster demand uses the snapshot pointer to reject old
				// cache requests, including renames with an unchanged media kind.
				next := *canvas
				next.Images = slices.Clone(canvas.Images)
				image := &next.Images[i]
				image.FileName, image.FilePath, image.ThumbURL = renamed.FileName, renamed.FilePath, renamed.ThumbURL
				image.PreviewURL, image.FullURL = renamed.PreviewURL, renamed.FullURL
				d.workspace.Canvas = &next
				break
			}
		}
	}
	if folder := d.assetFolder; folder != nil && slices.Contains(folder.deck, id) {
		relative, err := filepath.Rel(filepath.Join(d.workspace.Repository.Path, folder.path), filepath.Dir(renamed.FilePath))
		if err != nil || relative != "." {
			folder.rows = slices.DeleteFunc(folder.rows, func(row service.LibraryRow) bool { return row.ID == id })
			folder.deck = slices.DeleteFunc(folder.deck, func(member int64) bool { return member == id })
			if d.page == assetsPage && d.selectedID == id {
				d.selectAssetOnUI(0)
			}
		} else {
			update(folder.rows)
			paths := make(map[int64]string, len(folder.rows))
			for _, row := range folder.rows {
				paths[row.ID] = row.FilePath
			}
			slices.SortFunc(folder.deck, func(a, b int64) int { return cmp.Compare(paths[a], paths[b]) })
		}
	}
	if d.selectedID == id && d.page == assetsPage && d.preview != nil {
		// The rendition token includes the source path, even at the same tier.
		d.previewStatus = previewViewState{Kind: previewViewLoading}
		d.clearPreviewBitmap()
		d.deferUIEffect(d.preview.cancelSelection())
		d.deferUIEffect(d.preview.setSelectionForSnapshot(id, d.selectedAssetIsVideo(), true, d.assetStatusVersion))
	}
	d.rebuildAssetOrder()
	d.cancelPaletteAssetSearchOnUI(true)
	d.bumpPaletteContextOnUI()
}
