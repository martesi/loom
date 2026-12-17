package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"

	"loom/internal/service"
)

func (d *Desktop) executeRepositoryCommand(command repositoryCommand) (commandStatus, error) {
	switch command.kind {
	case setCameraCommand:
		if command.targetPath == "" {
			return commandFailed, fmt.Errorf("camera save is missing its repository identity")
		}
		viewport := command.camera
		if command.fitMode != "" {
			var err error
			viewport, err = d.fitCameraForCommand(command)
			if err != nil {
				return commandFailed, fmt.Errorf("fit canvas camera: %w", err)
			}
		}
		if err := (&service.ImageService{}).SetViewport(command.targetPath, viewport); err != nil {
			status := commandUnknown
			if !validViewport(viewport) {
				status = commandFailed
			}
			return status, fmt.Errorf("save canvas camera: %w", err)
		}
		if command.fitMode != "" && d.owner != nil {
			d.owner.setCameraResult(command.id, viewport)
		}
		return commandSucceeded, nil
	case arrangeCommand:
		if command.canvasEdit != nil {
			return d.executeCanvasEditCommand(command)
		}
		return d.executeArrangeCommand(command)
	case canvasModeCommand:
		return d.executeCanvasModeCommand(command)
	case rescanCommand:
		if command.lifecycle != nil {
			return d.executeAssetLifecycleCommand(command)
		}
		return d.executePaletteRescanCommand(command)
	case closeCommand:
		return commandSucceeded, nil
	case navigateCommand:
	default:
		return commandFailed, fmt.Errorf("native preview does not execute this repository command")
	}
	if command.load == nil || command.ctx == nil {
		return commandFailed, fmt.Errorf("repository navigation is missing its load operation")
	}
	workspace, recent, err := d.runOperation(command.ctx, command.load)
	result := &desktopNavigationPayload{
		workspace: workspace,
		recent:    recent,
		err:       err,
	}
	d.owner.setNavigationResult(command.id, result)
	if command.navigation.kind == navigationBackToRecent && recent != nil {
		return commandSucceeded, nil
	}
	if err != nil {
		if command.ctx.Err() != nil && isOnlyContextCancellation(err) {
			return commandCanceled, err
		}
		return commandFailed, err
	}
	return commandSucceeded, nil
}

func isOnlyContextCancellation(err error) bool {
	if err == context.Canceled {
		return true
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		causes := joined.Unwrap()
		if len(causes) == 0 {
			return false
		}
		for _, cause := range causes {
			if !isOnlyContextCancellation(cause) {
				return false
			}
		}
		return true
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		return isOnlyContextCancellation(wrapped.Unwrap())
	}
	return false
}

// dispatchCommandNotice keeps at most one MyGo main-loop callback queued.
// Window.Update itself appends to an unbounded application queue, so sending
// every best-effort owner notice directly would bypass the owner's bound.
func (d *Desktop) dispatchCommandNotice(notice func()) {
	d.stateMu.Lock()
	closed := d.closed
	d.stateMu.Unlock()
	if closed {
		return
	}
	d.noticeMu.Lock()
	d.pendingNotice = notice
	if d.noticeQueued {
		d.noticeMu.Unlock()
		return
	}
	d.noticeQueued = true
	d.noticeMu.Unlock()

	d.dispatcher.Dispatch(func() {
		d.runOnUI(func() {
			d.noticeMu.Lock()
			pending := d.pendingNotice
			d.pendingNotice = nil
			d.noticeQueued = false
			d.noticeMu.Unlock()
			if pending != nil {
				pending()
			}
		})
	})
}

// applyCommandOutcome treats bounded notifications as wakeups. The latest
// camera and navigation commands are reconciled from the owner's retained
// terminal outcomes, so a coalesced notice cannot hide either result.
func (d *Desktop) applyCommandOutcomeOnUI(_ commandOutcome) {
	d.stateMu.Lock()
	closed, navigationID := d.closed, d.activeID
	d.stateMu.Unlock()
	owner, cameraID := d.owner, d.cameraCommandID
	if closed {
		return
	}
	if owner == nil {
		return
	}
	if cameraID != 0 {
		cameraSlot := owner.CurrentCameraOutcome()
		if cameraSlot.ID == cameraID && cameraSlot.Terminal {
			d.applyCameraOutcomeOnUI(cameraSlot.Outcome)
		}
	}
	modeID := d.modeCommandID
	if modeID != 0 {
		modeSlot := owner.CurrentModeOutcome()
		if modeSlot.ID == modeID && modeSlot.Terminal {
			d.applyModeOutcomeOnUI(modeSlot)
		}
	}
	if navigationID == 0 {
		arrangeID := d.arrangeCommandID
		if arrangeID != 0 {
			arrangeSlot := owner.CurrentArrangeOutcome()
			if arrangeSlot.ID == arrangeID && arrangeSlot.Terminal {
				d.applyArrangeOutcomeOnUI(arrangeSlot)
			}
		}
		d.applyCurrentRescanOutcomeOnUI(owner)
		return
	}
	navigationSlot := owner.CurrentNavigationOutcome()
	if navigationSlot.ID == navigationID && navigationSlot.Terminal {
		d.applyNavigationOutcomeOnUI(navigationSlot)
	}
	arrangeID := d.arrangeCommandID
	if arrangeID != 0 {
		arrangeSlot := owner.CurrentArrangeOutcome()
		if arrangeSlot.ID == arrangeID && arrangeSlot.Terminal {
			d.applyArrangeOutcomeOnUI(arrangeSlot)
		}
	}
	d.applyCurrentRescanOutcomeOnUI(owner)
}

func (d *Desktop) applyCurrentRescanOutcomeOnUI(owner *repositoryCommandOwner) {
	if d.assetLifecycleCommandID == 0 && d.paletteRescanCommandID == 0 {
		return
	}
	slot := owner.CurrentRescanOutcome()
	if slot.Terminal && slot.ID == d.assetLifecycleCommandID {
		d.applyAssetLifecycleOutcomeOnUI(slot)
	} else if slot.Terminal && slot.ID == d.paletteRescanCommandID {
		d.applyRescanOutcomeOnUI(slot)
	}
}

func (d *Desktop) applyCameraOutcomeOnUI(outcome commandOutcome) {
	d.stateMu.Lock()
	closed := d.closed
	d.stateMu.Unlock()
	if closed || outcome.ID != d.cameraCommandID || d.workspace == nil ||
		d.cameraCommandPath == "" || d.cameraCommandPath != d.workspace.Repository.Path {
		return
	}
	d.completePaletteCommandOnUI(outcome.ID, outcome.Status)
	if outcome.Status == commandSucceeded {
		if validViewport(outcome.Camera) {
			d.workspace.Viewport = outcome.Camera
			d.workspace.ViewportSaved = true
		}
		d.cameraStatus = "Camera saved."
		d.clearCameraFailureOnUI()
	} else {
		d.reportCameraOutcomeFailureOnUI(outcome)
		log.Printf("native camera failure operation=viewport_save status=%s cause=%v", outcome.Status, outcome.Err)
	}
	if d.owner != nil {
		d.owner.AcknowledgeCameraOutcome(outcome.ID)
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) applyNavigationOutcomeOnUI(slot currentCommandOutcome) {
	outcome := slot.Outcome
	result := outcome.Navigation
	d.stateMu.Lock()
	closed, activeID := d.closed, d.activeID
	d.stateMu.Unlock()
	current := !closed && activeID == outcome.ID
	if d.owner != nil {
		d.owner.AcknowledgeNavigationOutcome(outcome.ID)
	}
	if !current {
		return
	}
	if result != nil {
		d.finishNavigationOnUI(&desktopNavigationResult{
			transition: slot.Transition,
			generation: slot.Generation,
			payload:    *result,
		})
		return
	}
	if outcome.Status == commandCanceled || outcome.Status == commandSuperseded {
		return
	}
	err := outcome.Err
	if err == nil {
		err = errors.New("repository navigation did not complete")
	}
	d.finishNavigationOnUI(&desktopNavigationResult{
		transition: slot.Transition,
		generation: slot.Generation,
		payload:    desktopNavigationPayload{err: err},
	})
}

func (d *Desktop) reportCameraOutcomeFailureOnUI(outcome commandOutcome) {
	d.cameraStatus = cameraNotSavedMessage(outcome)
	reason := "Try moving the camera again."
	switch outcome.Status {
	case commandCanceled, commandSuperseded:
		return
	case commandBlocked:
		reason = "A previous Canvas operation failed. Try again."
	case commandUnknown:
		reason = "The save outcome is unknown. Retry a camera save before navigating."
	}
	d.showWorkspaceActionFailureOnUI(cameraFailureTitle, reason)
}

func cameraNotSavedMessage(outcome commandOutcome) string {
	if outcome.Status == commandBlocked {
		return "Camera not saved: a previous Canvas operation failed."
	}
	if outcome.Status == commandUnknown {
		return "Camera not saved: save outcome is unknown. Retry a camera save before navigating."
	}
	if outcome.Err == nil {
		return fmt.Sprintf("Camera not saved: save ended with status %s.", outcome.Status)
	}
	return "Camera not saved: " + outcome.Err.Error()
}
