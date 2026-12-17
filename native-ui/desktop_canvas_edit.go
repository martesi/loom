package nativeui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

type canvasEditRequest struct {
	revision                string
	expected, before, after []service.GeometryUpdate
	history                 string
	resize                  bool
	movePreview             *canvasPointerGesture
	relationship            canvasRelationshipEdit
	edgeIDs                 []int64
	linkSource, linkTarget  int64
	alignment               string
	arrangeSelection        *canvasSubgraphArrangement
	placement               *canvasShelfPlacement
	repository              repoapp.Repository
	workspace               *WorkspaceData
}

func (r canvasEditRequest) operation() string {
	if r.history != "" {
		return r.history
	}
	if r.relationship != 0 {
		if r.relationship == unlinkCanvasRelationship && len(r.edgeIDs) > 1 {
			return "Unlink relationships"
		}
		return r.relationship.label()
	}
	switch r.alignment {
	case alignCanvasHorizontal:
		return "Align horizontally"
	case alignCanvasVertical:
		return "Align vertically"
	}
	if r.arrangeSelection != nil {
		return "Arrange selection"
	}
	if r.placement != nil {
		return "Place assets on Canvas"
	}
	if r.resize {
		return "Resize image"
	}
	return "Move images"
}

func (d *Desktop) canvasEditReadyOnUI() bool {
	return d.modeCommandID == 0 && d.canvasPointerScopeOnUI().workspace != nil && d.arrangeCommandID == 0 && d.assetLifecycleCommandID == 0 &&
		d.owner != nil && d.dispatcher != nil
}

func (d *Desktop) canvasGeometryReadyOnUI(scope canvasPointerScope) bool {
	return scope.canvas != nil && scope.canvas.Layout != nil &&
		normalizeCanvasMode(scope.mode) == string(workspaceToolbarEdit) && d.canvasEditReadyOnUI()
}

func (d *Desktop) queueCanvasEditOnUI(request canvasEditRequest) {
	if request.history == "" && !d.canvasEditReadyOnUI() ||
		request.history != "" && !d.repositoryHistoryReadyOnUI() {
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
		d.showCanvasOperationFailureOnUI(operation, "The command queue is unavailable. Try again.")
	} else {
		d.arrangeCommandID, d.arrangeCommandPath, d.arrangeCommandGen = id, path, generation
		d.pendingCanvasMove = request.movePreview
		d.arrangeStatus = operation + " pending…"
	}
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) executeCanvasEditCommand(command repositoryCommand) (commandStatus, error) {
	request := command.canvasEdit
	path := command.targetPath
	payload := &desktopArrangePayload{
		Path: path, Generation: command.generation, Operation: request.operation(), SourceWorkspace: request.workspace,
		ShelfPlacement: request.placement,
	}
	var operationErr error
	var replayApplied, replayGeometry bool
	ctx := context.Background()
	reloadRelationship := request.relationship != 0
	images := &service.ImageService{}
	switch request.history {
	case "":
		switch request.relationship {
		case reverseCanvasRelationship:
			if len(request.edgeIDs) != 1 {
				operationErr = errors.New("select one Canvas relationship")
			} else {
				operationErr = images.ReverseRelationshipAtRevision(path, request.edgeIDs[0], request.revision)
			}
		case unlinkCanvasRelationship:
			operationErr = images.UnlinkSourcesAtRevision(path, request.edgeIDs, request.revision)
		case linkCanvasRelationship:
			operationErr = images.LinkSourceAtRevision(path, request.linkSource, request.linkTarget, request.revision)
		default:
			if placement := request.placement; placement != nil {
				operationErr = images.PlaceImagesAtRevision(path, placement.press.ids, placement.x, placement.y, request.revision)
				break
			}
			after := request.after
			if request.arrangeSelection != nil {
				after, operationErr = request.calculateCanvasSubgraph()
			}
			if operationErr == nil {
				operationErr = images.SetGeometryFromDisplayAtRevisionWithSettings(
					path, request.revision, request.expected, request.before, after, nil,
				)
				if operationErr == nil {
					payload.EditedGeometry = after
				}
			}
		}
	case "Undo", "Redo":
		result, err := replayCanvasHistory(ctx, path, request.history == "Redo")
		operationErr = err
		replayApplied = err == nil && result != nil && result.Applied
		if result != nil {
			switch result.Kind {
			case "graph_insert", "graph_reverse", "graph_delete":
				reloadRelationship = true
			case "set_geometry":
				replayGeometry = true
			}
		}
		if err == nil && result != nil && result.Error != "" {
			operationErr = errors.New(result.Error)
		} else if err == nil && !replayApplied {
			payload.Message = "Nothing to " + strings.ToLower(request.history) + "."
		}
	}
	// Reconciliation reads committed state only. Opening a repository can
	// discover unrelated files, recover imports and permanently expire Trash.
	var reloadErr error
	switch {
	case request.history != "" && operationErr == nil && !replayApplied:
		// A no-op history command has no change to reconcile.
	case reloadRelationship:
		payload.RelationshipState, reloadErr = readCanvasRelationshipState(path)
	case operationErr == nil && (request.history == "" || replayGeometry):
		payload.GeometryLayout, reloadErr = service.ReadLayoutSnapshot(path)
		if reloadErr == nil && replayGeometry && replayApplied {
			payload.GeometryProjection, reloadErr = readHistoryProjection(ctx, path)
		}
	default:
		// A stale revision or history action can change which assets exist.
		payload.ReplayedWorkspace, reloadErr = readRegisteredWorkspace(ctx, request.repository)
	}
	if reloadErr != nil {
		payload.ReconciliationRequired = true
		reloadErr = fmt.Errorf("refresh repository state: %w", reloadErr)
	}
	d.owner.setArrangeResult(command.id, payload)
	if err := errors.Join(operationErr, reloadErr); err != nil {
		return commandFailed, err
	}
	return commandSucceeded, nil
}

func replayCanvasHistory(ctx context.Context, path string, redo bool) (*service.UndoResult, error) {
	// An empty history must not open the mutation path, which can recover
	// unrelated pending file operations before it checks the cursor.
	repo, err := store.OpenReadOnly(ctx, path)
	if err != nil {
		return nil, err
	}
	peek := repo.PeekUndo
	if redo {
		peek = repo.PeekRedo
	}
	next, err := peek()
	err = errors.Join(err, repo.Close())
	if err != nil || next == nil {
		return nil, err
	}
	history := &service.UndoService{}
	if redo {
		return history.Redo(path)
	}
	return history.Undo(path)
}

func readHistoryProjection(ctx context.Context, path string) (*workspaceProjection, error) {
	repo, err := store.OpenReadOnly(ctx, path)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	projection, err := loadWorkspaceProjection(ctx, path, func(_, key string) (string, error) {
		return repo.GetSetting(key)
	})
	if err != nil {
		return nil, err
	}
	return &projection, nil
}
