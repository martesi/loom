package nativeui

import (
	"context"
	"errors"
)

func (o *repositoryCommandOwner) shutdownOutcome() (commandOutcome, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.shutdownID == 0 {
		return commandOutcome{}, false
	}
	outcome, ok := o.outcomes[o.shutdownID]
	return outcome, ok
}

func (o *repositoryCommandOwner) shutdownFailureSummary() (int, commandOutcome) {
	o.mu.Lock()
	defer o.mu.Unlock()
	count, sample := o.shutdownFailureCount, o.shutdownFailureSample
	useCameraSample := sample.ID == 0
	latestSequence := uint64(0)
	for _, failure := range o.cameraFailures {
		count += failure.count
		if failure.sequence > latestSequence {
			latestSequence = failure.sequence
			if useCameraSample {
				sample = failure.outcome
			}
		}
	}
	if count > commandHistoryLimit {
		count = commandHistoryLimit
	}
	return count, sample
}

func (o *repositoryCommandOwner) recordCameraFailureLocked(path string, outcome commandOutcome) {
	failure, exists := o.cameraFailures[path]
	if !exists && len(o.cameraFailures) == commandHistoryLimit {
		oldestPath := ""
		oldestSequence := ^uint64(0)
		for candidate, record := range o.cameraFailures {
			if record.sequence < oldestSequence {
				oldestPath, oldestSequence = candidate, record.sequence
			}
		}
		delete(o.cameraFailures, oldestPath)
	}
	o.cameraFailureSequence++
	if failure.count < commandHistoryLimit {
		failure.count++
	}
	failure.outcome = outcome
	failure.sequence = o.cameraFailureSequence
	o.cameraFailures[path] = failure
}

func (o *repositoryCommandOwner) watchShutdownFailureLocked(id uint64) {
	if id == 0 {
		return
	}
	item := o.byID[id]
	if item == nil || item.shutdownWatched {
		return
	}
	item.shutdownWatched = true
	if outcome, ok := o.outcomes[id]; ok {
		o.retainShutdownFailureLocked(outcome)
	}
}

func (o *repositoryCommandOwner) retainShutdownFailureLocked(outcome commandOutcome) {
	if outcome.Status != commandFailed && outcome.Status != commandUnknown {
		return
	}
	item := o.byID[outcome.ID]
	if item != nil && item.command.kind == setCameraCommand {
		return
	}
	if errors.Is(outcome.Err, context.Canceled) {
		if _, wasRunning := o.shutdownRunningSet[outcome.ID]; !wasRunning {
			return
		}
	}
	if item != nil && item.shutdownWatched {
		o.shutdownFailureCount++
		if o.shutdownFailureCount == 1 {
			o.shutdownFailureSample = outcome
		}
	}
}

func (o *repositoryCommandOwner) Outcome(id uint64) (commandOutcome, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	outcome, ok := o.outcomes[id]
	return outcome, ok
}

func (o *repositoryCommandOwner) CurrentCameraOutcome() currentCommandOutcome {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.currentCamera
}

func (o *repositoryCommandOwner) CurrentNavigationOutcome() currentCommandOutcome {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.currentNavigation
}

func (o *repositoryCommandOwner) CurrentRescanOutcome() currentCommandOutcome {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.currentRescan
}

func (o *repositoryCommandOwner) CurrentArrangeOutcome() currentCommandOutcome {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.currentArrange
}

func (o *repositoryCommandOwner) CurrentModeOutcome() currentCommandOutcome {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.currentMode
}

func (o *repositoryCommandOwner) AcknowledgeCameraOutcome(id uint64) {
	o.mu.Lock()
	if o.currentCamera.ID == id {
		o.currentCamera = currentCommandOutcome{}
		o.pruneHistoryLocked()
	}
	o.mu.Unlock()
}

func (o *repositoryCommandOwner) AcknowledgeNavigationOutcome(id uint64) {
	o.mu.Lock()
	if o.currentNavigation.ID == id {
		o.currentNavigation = currentCommandOutcome{}
		o.pruneHistoryLocked()
	}
	o.mu.Unlock()
}

func (o *repositoryCommandOwner) AcknowledgeRescanOutcome(id uint64) {
	o.mu.Lock()
	if item := o.byID[id]; item != nil && item.installDone != nil {
		item.installOnce.Do(func() { close(item.installDone) })
	}
	if o.currentRescan.ID == id {
		o.currentRescan = currentCommandOutcome{}
		o.pruneHistoryLocked()
	}
	o.mu.Unlock()
}

func (o *repositoryCommandOwner) AcknowledgeArrangeOutcome(id uint64) {
	o.mu.Lock()
	if o.currentArrange.ID == id {
		o.currentArrange = currentCommandOutcome{}
		o.pruneHistoryLocked()
	}
	o.mu.Unlock()
}

func (o *repositoryCommandOwner) AcknowledgeModeOutcome(id uint64) {
	o.mu.Lock()
	if o.currentMode.ID == id {
		o.currentMode = currentCommandOutcome{}
		o.pruneHistoryLocked()
	}
	o.mu.Unlock()
}

func (o *repositoryCommandOwner) pruneHistoryLocked() {
	for len(o.history) > commandHistoryLimit {
		oldest := -1
		for index, id := range o.history {
			isCurrentOutcome := id == o.currentCamera.ID || id == o.currentNavigation.ID ||
				id == o.currentRescan.ID || id == o.currentArrange.ID || id == o.currentMode.ID
			if o.dependents[id] == 0 && !isCurrentOutcome {
				oldest = index
				break
			}
		}
		if oldest < 0 {
			return
		}
		id := o.history[oldest]
		o.history = append(o.history[:oldest], o.history[oldest+1:]...)
		delete(o.outcomes, id)
		delete(o.byID, id)
	}
}
