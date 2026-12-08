package nativeui

import (
	"errors"
	"fmt"
	"strings"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type canvasEditRequest struct {
	revision                string
	expected, before, after []service.GeometryUpdate
	history                 string
	resize                  bool
	repository              repoapp.Repository
	workspace               *WorkspaceData
}

func (r canvasEditRequest) operation() string {
	if r.history != "" {
		return r.history
	}
	if r.resize {
		return "Resize image"
	}
	return "Move images"
}

func (d *Desktop) canvasEditReadyOnUI() bool {
	return d.canvasPointerScopeOnUI().workspace != nil && d.arrangeCommandID == 0 && d.assetLifecycleCommandID == 0 &&
		d.owner != nil && d.dispatcher != nil
}

func (d *Desktop) canvasGeometryReadyOnUI(scope canvasPointerScope) bool {
	return scope.canvas != nil && scope.canvas.Layout != nil &&
		normalizeCanvasMode(scope.mode) == string(workspaceToolbarEdit) && d.canvasEditReadyOnUI()
}

func (d *Desktop) queueCanvasEditOnUI(request canvasEditRequest) {
	if !d.canvasEditReadyOnUI() {
		return
	}
	request.workspace = d.workspace
	request.repository = d.workspace.Repository
	path, generation := request.repository.Path, d.generation
	id, ok := d.owner.Accept(repositoryCommand{
		kind: arrangeCommand, generation: generation, session: fmt.Sprintf("%s#%d", path, generation),
		targetPath: path, canvasEdit: &request,
	})
	operation := request.operation()
	if !ok {
		d.arrangeStatus = operation + " failed: command queue is unavailable."
	} else {
		d.arrangeCommandID, d.arrangeCommandPath, d.arrangeCommandGen = id, path, generation
		d.arrangeStatus = operation + " pending…"
	}
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) executeCanvasEditCommand(command repositoryCommand) (commandStatus, error) {
	request := command.canvasEdit
	path := command.targetPath
	payload := &desktopArrangePayload{
		Path: path, Generation: command.generation, Operation: request.operation(), SourceWorkspace: request.workspace,
	}
	var operationErr error
	var replayApplied bool
	switch request.history {
	case "":
		operationErr = (&service.ImageService{}).SetGeometryFromDisplayAtRevisionWithSettings(
			path, request.revision, request.expected, request.before, request.after, nil,
		)
	case "Undo", "Redo":
		history := &service.UndoService{}
		replay := history.Undo
		if request.history == "Redo" {
			replay = history.Redo
		}
		result, err := replay(path)
		operationErr = err
		replayApplied = err == nil && result != nil && result.Applied
		if err == nil && result != nil && result.Error != "" {
			operationErr = errors.New(result.Error)
		} else if err == nil && !replayApplied {
			payload.Message = "Nothing to " + strings.ToLower(request.history) + "."
		}
	}
	// Refresh even on conflict: a stale snapshot must never remain editable.
	var reloadErr error
	if replayApplied {
		// History can restore assets and projection settings as well as boxes.
		// The UI retains the live camera instead of applying the loaded one.
		payload.ReplayedWorkspace, reloadErr = LoadWorkspace(request.repository)
	} else {
		payload.Canvas, reloadErr = loadCanvasWithLayout(path)
	}
	if reloadErr != nil {
		payload.ReconciliationRequired = true
		reloadErr = fmt.Errorf("reload canvas: %w", reloadErr)
	}
	d.owner.setArrangeResult(command.id, payload)
	if err := errors.Join(operationErr, reloadErr); err != nil {
		return commandFailed, err
	}
	return commandSucceeded, nil
}
