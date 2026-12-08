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

func (d *Desktop) inspectorRenameReadyOnUI() bool {
	return !d.paletteRescanPending && d.archiveCommandID == 0 && d.arrangeCommandID == 0
}

func (d *Desktop) renderInspectorRename(c *ui.Context, s *inspectorState) {
	if len(s.records) != 1 || s.records[0].image.Missing {
		return
	}
	image := s.records[0].image
	disabled := s.busy || s.confirm || !d.inspectorRenameReadyOnUI()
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
	if d.inspector != s || s.busy || s.confirm || !d.inspectorRenameReadyOnUI() ||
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
		d.dispatch(scope.generation, func() {
			d.finishInspectorRenameOnUI(s, image, path, err)
		})
	}()
}

func (d *Desktop) finishInspectorRenameOnUI(s *inspectorState, image service.ImageInfo, path string, err error) {
	message := "No change to the file name."
	if path != "" && d.workspace != nil && d.workspace.Repository.Path == s.scope.path {
		d.updateRenamedAssetOnUI(image.ID, image.FilePath, path)
		message = "Renamed to " + filepath.Base(path) + "."
	}
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidImageName):
			message = "Enter a valid media file name without a folder path."
		case errors.Is(err, service.ErrStaleImagePath):
			message = "The selected file changed or is unavailable. Reopen Inspector."
		default:
			log.Printf("native inspector operation=rename cause_type=%T: %v", err, err)
			message = "Rename failed. Check the file and try again."
			if path != "" {
				message = "File renamed. Undo history could not be saved."
			}
		}
	}
	if d.inspector != s || !d.inspectorScopeCurrentOnUI(s.scope) {
		return
	}
	s.busy, s.message = false, message
	if path != "" {
		s.records[0].image.FileName, s.records[0].image.FilePath = filepath.Base(path), path
		s.draftName = s.records[0].image.FileName
	}
}

func (d *Desktop) updateRenamedAssetOnUI(id int64, oldPath, newPath string) {
	name := filepath.Base(newPath)
	update := func(rows []service.LibraryRow) {
		for i := range rows {
			if rows[i].ID == id && rows[i].FilePath == oldPath {
				rows[i].FileName, rows[i].FilePath = name, newPath
				break
			}
		}
	}
	update(d.workspace.Assets)
	update(d.workspace.ArchivedAssets)
	if row, ok := d.workspace.relations.active[id]; ok && row.FilePath == oldPath {
		row.FileName, row.FilePath = name, newPath
		d.workspace.relations.active[id] = row
	}
	if canvas := d.workspace.Canvas; canvas != nil {
		for i := range canvas.Images {
			if canvas.Images[i].ID == id && canvas.Images[i].FilePath == oldPath {
				canvas.Images[i].FileName, canvas.Images[i].FilePath = name, newPath
				break
			}
		}
	}
	if folder := d.assetFolder; folder != nil && slices.Contains(folder.deck, id) {
		update(folder.rows)
		paths := make(map[int64]string, len(folder.rows))
		for _, row := range folder.rows {
			paths[row.ID] = row.FilePath
		}
		slices.SortFunc(folder.deck, func(a, b int64) int { return cmp.Compare(paths[a], paths[b]) })
	}
	d.rebuildAssetOrder()
	d.cancelPaletteAssetSearchOnUI(true)
	d.bumpPaletteContextOnUI()
}
