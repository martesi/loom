package nativeui

import (
	"errors"
	"log"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func (d *Desktop) renderInspectorMove(c *ui.Context, s *inspectorState) {
	if len(s.records) != 1 || s.records[0].moveIdentity == "" {
		return
	}
	disabled := s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI()
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		ui.TextInput(c, &s.draftMove).Grow(1).Label("Destination path").
			Placeholder("folder/file.png").Disabled(disabled).Bind(&s.moveField)
		path := strings.TrimSpace(s.draftMove)
		if ui.Button(c, "Move file").Disabled(disabled || path == "").Clicked() {
			d.submitInspectorMoveOnUI(s, path)
		}
	})
	if !disabled && s.focusTarget == "move" {
		s.moveField.Focus(c)
		s.focusTarget = ""
	}
}

func (d *Desktop) submitInspectorMoveOnUI(s *inspectorState, destination string) {
	if d.inspector != s || s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI() ||
		!d.inspectorScopeCurrentOnUI(s.scope) || len(s.records) != 1 || len(s.scope.ids) != 1 {
		return
	}
	record := s.records[0]
	if record.moveIdentity == "" || record.image.ID != s.scope.ids[0] {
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
		path, err := service.MoveInspectorFile(scope.path, record.image.ID, record.image.FilePath, record.moveIdentity, destination)
		var updated *service.ImageInfo
		if path != "" {
			var readErr error
			updated, readErr = (&service.ImageService{}).GetImage(scope.path, record.image.ID)
			if readErr != nil || updated == nil || updated.FilePath != path || updated.Missing || updated.Trashed ||
				store.MoveFileIdentity(scope.path, path) != record.moveIdentity {
				updated = nil
				err = errors.Join(err, store.ErrMoveUnconfirmed, readErr)
			}
		}
		d.dispatch(scope.generation, func() {
			d.finishInspectorMoveOnUI(s, record.image.FilePath, updated, err)
		})
	}()
}

func (d *Desktop) finishInspectorMoveOnUI(s *inspectorState, oldPath string, updated *service.ImageInfo, err error) {
	message := "No change to the file path."
	switch {
	case errors.Is(err, store.ErrMoveUnconfirmed):
		message = "Move could not be confirmed. Reopen the repository before retrying."
		if updated != nil {
			message = "Move could not be confirmed. The file location was refreshed."
		}
	case errors.Is(err, store.ErrInvalidMovePath):
		message = "Enter a repository-relative media path in an existing folder."
	case errors.Is(err, store.ErrMoveCollision):
		message = "That destination is already in use. Choose another path."
	case errors.Is(err, store.ErrMoveSourceChanged):
		message = "The selected file changed or is unavailable. Reopen Inspector."
	case err != nil:
		message = "Move failed. Check the file and try again."
	case updated != nil:
		message = "Moved to " + updated.FileName + "."
	}
	if err != nil {
		log.Printf("native inspector operation=move cause_type=%T: %v", err, err)
	}
	current := d.inspector == s && d.inspectorScopeCurrentOnUI(s.scope)
	if updated != nil && d.workspace != nil && d.workspace.Repository.Path == s.scope.path {
		d.updateRenamedAssetOnUI(oldPath, *updated)
	}
	if !current || d.inspector != s || !d.inspectorScopeCurrentOnUI(s.scope) {
		if current && errors.Is(err, store.ErrMoveUnconfirmed) {
			d.errorText = message
		}
		return
	}
	s.busy, s.message = false, message
	if updated != nil {
		s.records[0].image = *updated
		s.draftName, s.draftMove = updated.FileName, ""
	}
}
