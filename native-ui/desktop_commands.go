package nativeui

import (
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
		if err := (&service.ImageService{}).SetViewport(command.targetPath, command.camera); err != nil {
			status := commandUnknown
			if !validViewport(command.camera) {
				status = commandFailed
			}
			return status, fmt.Errorf("save canvas camera: %w", err)
		}
		return commandSucceeded, nil
	case closeCommand:
		d.stateMu.Lock()
		d.commandState = nil
		d.stateMu.Unlock()
		return commandSucceeded, nil
	case navigateCommand:
	default:
		return commandFailed, fmt.Errorf("native preview does not execute this repository command")
	}
	if command.load == nil || command.ctx == nil {
		return commandFailed, fmt.Errorf("repository navigation is missing its load operation")
	}
	workspace, recent, err := d.runOperation(command.ctx, command.load)
	result := desktopCommandState{
		generation: command.generation,
		workspace:  workspace,
		recent:     recent,
		err:        err,
		safeError:  command.safeError,
	}
	d.stateMu.Lock()
	if !d.closed && d.generation == command.generation && d.commandState != nil {
		d.commandState[command.id] = result
	}
	d.stateMu.Unlock()
	if err != nil {
		return commandFailed, err
	}
	return commandSucceeded, nil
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
		d.noticeMu.Lock()
		pending := d.pendingNotice
		d.pendingNotice = nil
		d.noticeQueued = false
		d.noticeMu.Unlock()
		if pending != nil {
			pending()
		}
	})
}

// applyCommandOutcome treats bounded notifications as wakeups. The latest
// camera and navigation commands are reconciled from the owner's retained
// terminal outcomes, so a coalesced notice cannot hide either result.
func (d *Desktop) applyCommandOutcome(_ commandOutcome) {
	d.stateMu.Lock()
	if d.closed {
		d.stateMu.Unlock()
		return
	}
	owner, cameraID, navigationID := d.owner, d.cameraCommandID, d.activeID
	d.stateMu.Unlock()
	if owner == nil {
		return
	}
	if cameraID != 0 {
		cameraSlot := owner.CurrentCameraOutcome()
		if cameraSlot.ID == cameraID && cameraSlot.Terminal {
			d.applyCameraOutcome(cameraSlot.Outcome)
		}
	}
	if navigationID == 0 {
		return
	}
	navigationSlot := owner.CurrentNavigationOutcome()
	if navigationSlot.ID == navigationID && navigationSlot.Terminal {
		d.applyNavigationOutcome(navigationSlot.Outcome)
	}
}

func (d *Desktop) applyCameraOutcome(outcome commandOutcome) {
	d.stateMu.Lock()
	if d.closed || outcome.ID != d.cameraCommandID {
		d.stateMu.Unlock()
		return
	}
	if outcome.Status == commandSucceeded {
		d.cameraStatus = "Camera saved."
	} else {
		d.cameraStatus = cameraNotSavedMessage(outcome)
		log.Printf("native camera failure operation=viewport_save status=%s cause_type=%T", outcome.Status, outcome.Err)
	}
	dispatcher := d.dispatcher
	d.stateMu.Unlock()
	if d.owner != nil {
		d.owner.AcknowledgeCameraOutcome(outcome.ID)
	}
	if dispatcher != nil {
		dispatcher.Invalidate()
	}
}

func (d *Desktop) applyNavigationOutcome(outcome commandOutcome) {
	d.stateMu.Lock()
	result, hasResult := d.commandState[outcome.ID]
	if hasResult {
		delete(d.commandState, outcome.ID)
	}
	current := !d.closed && d.activeID == outcome.ID
	generation := d.generation
	if hasResult {
		generation = result.generation
	}
	d.stateMu.Unlock()
	if d.owner != nil {
		d.owner.AcknowledgeNavigationOutcome(outcome.ID)
	}
	if !current {
		return
	}
	if hasResult {
		d.finishLoadWithSafeError(generation, result.workspace, result.recent, result.err, result.safeError)
		return
	}
	if outcome.Status == commandCanceled || outcome.Status == commandSuperseded {
		return
	}
	err := outcome.Err
	if err == nil {
		err = errors.New("repository navigation did not complete")
	}
	d.finishLoadWithSafeError(generation, nil, nil, err, d.activeSafeError(generation))
}

func cameraNotSavedMessage(outcome commandOutcome) string {
	if outcome.Status == commandUnknown {
		return "Camera not saved: save outcome is unknown. Reopen this repository to check the saved view."
	}
	if outcome.Err == nil {
		return fmt.Sprintf("Camera not saved: save ended with status %s.", outcome.Status)
	}
	return "Camera not saved: " + outcome.Err.Error()
}

func (d *Desktop) activeSafeError(generation uint64) bool {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	return d.generation == generation && d.activeSafeErrorFlag
}
