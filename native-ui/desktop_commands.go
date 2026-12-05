package nativeui

import (
	"errors"
	"fmt"
)

func (d *Desktop) executeRepositoryCommand(command repositoryCommand) (commandStatus, error) {
	switch command.kind {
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

func (d *Desktop) applyCommandOutcome(outcome commandOutcome) {
	d.stateMu.Lock()
	result, hasResult := d.commandState[outcome.ID]
	delete(d.commandState, outcome.ID)
	current := !d.closed && d.activeID == outcome.ID
	generation := d.generation
	if hasResult {
		generation = result.generation
	}
	d.stateMu.Unlock()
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

func (d *Desktop) activeSafeError(generation uint64) bool {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	return d.generation == generation && d.activeSafeErrorFlag
}
