package nativeui

import "fmt"

func (o *repositoryCommandOwner) run() {
	for {
		o.mu.Lock()
		if len(o.queue) == 0 {
			o.mu.Unlock()
			<-o.wake
			continue
		}
		item := o.queue[0]
		o.queue = o.queue[1:]
		if item.status != commandQueued {
			o.mu.Unlock()
			continue
		}
		if item.command.dependsOn != 0 {
			dependency, ok := o.outcomes[item.command.dependsOn]
			if !ok && o.currentCamera.ID == item.command.dependsOn && o.currentCamera.Terminal {
				dependency, ok = o.currentCamera.Outcome, true
			}
			if !ok || dependency.Status != commandSucceeded {
				item.status = commandBlocked
				o.recordLocked(item, commandBlocked, dependency.Err)
				o.enqueueNotificationLocked(commandOutcome{ID: item.id, Status: commandBlocked, Err: dependency.Err}, false)
				o.mu.Unlock()
				o.signalNotifications()
				continue
			}
		}
		item.status = commandRunning
		o.mu.Unlock()

		status, err := o.executeCommand(item.command)
		if status != commandSucceeded && status != commandFailed && status != commandUnknown && status != commandCanceled {
			status = commandUnknown
		}
		outcome := commandOutcome{ID: item.id, Status: status, Err: err}
		o.mu.Lock()
		item.status = status
		o.recordLocked(item, status, err)
		isClose := item.command.kind == closeCommand
		o.enqueueNotificationLocked(outcome, isClose)
		if isClose {
			close(o.done)
		}
		o.mu.Unlock()
		o.signalNotifications()
		if isClose {
			return
		}
		if item.installDone != nil {
			<-item.installDone
		}
	}
}

func (o *repositoryCommandOwner) recordLocked(item *ownedCommand, status commandStatus, err error) {
	rescan := item.rescan
	if item.command.kind == rescanCommand && rescan == nil {
		rescan = &desktopRescanPayload{
			requestID: item.command.rescanRequestID,
			actionID:  item.command.rescanActionID,
			err:       err,
		}
	}
	outcome := commandOutcome{
		ID: item.id, Status: status, Err: err,
		Navigation: item.navigation, Arrange: item.arrange, Mode: item.mode,
		Rescan: rescan,
	}
	if item.cameraResult != nil {
		outcome.Camera = *item.cameraResult
	} else {
		outcome.Camera = item.command.camera
	}
	o.outcomes[item.id] = outcome
	if item.command.kind == setCameraCommand {
		switch status {
		case commandSucceeded:
			delete(o.cameraFailures, item.command.targetPath)
		case commandFailed, commandUnknown:
			o.recordCameraFailureLocked(item.command.targetPath, outcome)
		}
	}
	o.retainShutdownFailureLocked(outcome)
	if item.command.dependsOn != 0 {
		o.dependents[item.command.dependsOn]--
		if o.dependents[item.command.dependsOn] == 0 {
			delete(o.dependents, item.command.dependsOn)
		}
	}
	if !item.terminal {
		item.terminal = true
		o.history = append(o.history, item.id)
		close(item.done)
	}
	outcomeSlot := currentCommandOutcome{
		ID: item.id, Session: item.command.session, Generation: item.command.generation,
		TargetPath: item.command.targetPath, Camera: item.command.camera,
		Transition: item.command.navigation,
		Terminal:   true, Outcome: outcome,
	}
	if item.cameraResult != nil {
		outcomeSlot.Camera = *item.cameraResult
	}
	if item.command.kind == setCameraCommand && o.currentCamera.ID == item.id {
		o.currentCamera = outcomeSlot
	}
	if item.command.kind == navigateCommand && o.currentNavigation.ID == item.id {
		o.currentNavigation = outcomeSlot
	}
	if item.command.kind == rescanCommand && o.currentRescan.ID == item.id {
		o.currentRescan = outcomeSlot
	}
	if item.command.kind == arrangeCommand && o.currentArrange.ID == item.id {
		o.currentArrange = outcomeSlot
	}
	if item.command.kind == canvasModeCommand && o.currentMode.ID == item.id {
		o.currentMode = outcomeSlot
	}
	o.pruneHistoryLocked()
}

func (o *repositoryCommandOwner) executeCommand(command repositoryCommand) (status commandStatus, err error) {
	o.configMu.RLock()
	execute := o.execute
	o.configMu.RUnlock()
	if execute == nil {
		// No operation started, so this is a known failure rather than unknown.
		return commandFailed, fmt.Errorf("repository command executor is unavailable")
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			status = commandUnknown
			err = fmt.Errorf("repository command executor panicked: %v", recovered)
		}
	}()
	return execute(command)
}

func (o *repositoryCommandOwner) signal() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}
