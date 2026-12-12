package nativeui

import (
	"context"
	"errors"
	"log"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

type inspectorMoveRequest struct {
	cancel      context.CancelFunc
	confirm     chan struct{}
	destination string
	ready       bool
}

func (d *Desktop) closeInspectorOnUI() {
	if s := d.inspector; s != nil && s.move != nil {
		s.move.cancel()
		s.move = nil
	}
	d.inspector = nil
}

func (d *Desktop) renderInspectorMove(s *inspectorState) {
	if !service.InspectorMoveSupported() || len(s.records) != 1 || s.records[0].moveIdentity == "" {
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if request := s.move; request != nil {
		if request.ready {
			ui.Text("Move this file to " + request.destination + "?")
			ui.Row().Style(style.Gap(6)).Children(func() {
				// TODO(mygo 1.0): this handler changes request.ready, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button("Confirm Move").Disabled(!d.inspectorFileSelectionReadyOnUI()).OnClick(func() {
					d.runOnUI(func() {
						if d.inspector == s && s.move == request && request.ready &&
							d.inspectorFileSelectionReadyOnUI() && d.inspectorScopeCurrentOnUI(s.scope) {
							request.ready = false
							close(request.confirm)
						}
					})
				})
				// TODO(mygo 1.0): this handler changes s.move, s.busy, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button("Cancel Move").OnClick(func() {
					d.runOnUI(func() {
						if d.inspector == s && s.move == request && request.ready {
							request.cancel()
							s.move, s.busy = nil, false
						}
					})
				})
			})
		}
		return
	}
	disabled := s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI()
	ui.Row().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		draft := ui.NewSignal(s.draftMove)
		field := ui.TextInput(draft).Placeholder("folder/file.png")
		field.OnChange(func() { d.runOnUI(func() { s.draftMove = draft.Peek() }) })
		enabled := func() bool {
			value := strings.TrimSpace(draft.Get())
			return !disabled && value != ""
		}
		submit := func() {
			d.runOnUI(func() {
				if enabled() {
					d.prepareInspectorMoveOnUI(s, strings.TrimSpace(draft.Peek()))
				}
			})
		}
		field.OnSubmit(submit).Style(style.Grow(1)).Label("Destination path").Disabled(disabled).Ref(&s.moveField)
		ui.Button("Move file").Disabled(func() bool { return !enabled() }).OnClick(submit)
	})
	if !disabled && s.focusTarget == "move" {
		s.moveField.Focus()
		s.focusTarget = ""
	}
}

func (d *Desktop) prepareInspectorMoveOnUI(s *inspectorState, destination string) {
	if !service.InspectorMoveSupported() || d.inspector != s || s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI() ||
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
	ctx, cancel := context.WithCancel(context.Background())
	request := &inspectorMoveRequest{cancel: cancel, confirm: make(chan struct{}), destination: destination}
	s.move, s.busy, s.message = request, true, ""
	scope := s.scope
	go func() {
		defer done()
		defer cancel()
		move, err := service.PrepareInspectorMove(ctx, scope.path, record.image.ID, record.image.FilePath, record.moveIdentity, destination)
		if err != nil {
			d.dispatch(scope.generation, func() {
				if d.inspector == s && s.move == request {
					s.move = nil
					d.finishInspectorMoveOnUI(s, record.image.FilePath, nil, err)
				}
			})
			return
		}
		defer move.Close()
		d.dispatch(scope.generation, func() {
			if d.inspector != s || s.move != request || !d.inspectorScopeCurrentOnUI(scope) {
				cancel()
				return
			}
			request.ready = true
		})
		select {
		case <-ctx.Done():
			return
		case <-request.confirm:
			if ctx.Err() != nil {
				return
			}
		}
		path, err := move.Apply()
		move.Close()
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
			if d.inspector == s && s.move == request {
				s.move = nil
			}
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
		if updated != nil && d.inspector == s {
			// Remove the old modal before Assets builds the next folder controls.
			d.closeInspectorOnUI()
		}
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
