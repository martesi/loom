package nativeui

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"loom/internal/service"
)

type repositoryCommandKind uint8

const (
	setCameraCommand repositoryCommandKind = iota
	placeCommand
	arrangeCommand
	canvasModeCommand
	navigateCommand
	closeCommand
)

// repositoryCommand is a value snapshot. Once execution starts, the owner
// never changes its payload. A queued camera may be replaced only by a newer
// adjacent camera for the same session.
type repositoryCommand struct {
	id              uint64
	generation      uint64
	ctx             context.Context
	load            desktopLoad
	navigation      navigationTransition
	kind            repositoryCommandKind
	session         string
	dependsOn       uint64
	camera          service.Viewport
	cameraIntent    uint64
	fitMode         string
	fitWidth        float64
	fitHeight       float64
	fitLayoutWidth  float64
	fitGroupSpacing float64
	mode            string
	modeSource      string
	modeSourceWidth float64
	modeRetry       bool
	modeReloadOnly  bool
	modeLayoutWidth float64
	modeViewport    service.Viewport
	modeIntent      uint64
	modeWidth       float64
	modeHeight      float64
	imageID         int64
	targetPath      string
	layoutWidth     float64
}

type commandStatus uint8

const (
	commandQueued commandStatus = iota
	commandRunning
	commandSucceeded
	commandFailed
	commandUnknown
	commandCanceled
	commandSuperseded
	commandBlocked
)

func (s commandStatus) String() string {
	switch s {
	case commandQueued:
		return "queued"
	case commandRunning:
		return "running"
	case commandSucceeded:
		return "succeeded"
	case commandFailed:
		return "failed"
	case commandUnknown:
		return "unknown"
	case commandCanceled:
		return "canceled"
	case commandSuperseded:
		return "superseded"
	case commandBlocked:
		return "blocked"
	default:
		return "invalid"
	}
}

type commandOutcome struct {
	ID         uint64
	Status     commandStatus
	Err        error
	Camera     service.Viewport
	Navigation *desktopNavigationPayload
	Arrange    *desktopArrangePayload
	Mode       *desktopModePayload
}

type currentCommandOutcome struct {
	ID         uint64
	Session    string
	Generation uint64
	TargetPath string
	Camera     service.Viewport
	Transition navigationTransition
	Terminal   bool
	Outcome    commandOutcome
}

type commandExecution func(repositoryCommand) (commandStatus, error)

// commandDispatch must enqueue callbacks onto a serialized UI queue and return
// without waiting for those callbacks to run. A blocked enqueue stalls only
// notification delivery; the owner retains current outcomes independently.
type commandDispatch func(func())

const (
	commandHistoryLimit = 256
	commandQueueLimit   = 256
)

type ownedCommand struct {
	id              uint64
	command         repositoryCommand
	status          commandStatus
	done            chan struct{}
	terminal        bool
	shutdownWatched bool
	navigation      *desktopNavigationPayload
	arrange         *desktopArrangePayload
	mode            *desktopModePayload
	cameraResult    *service.Viewport
}

type cameraFailureRecord struct {
	count    int
	outcome  commandOutcome
	sequence uint64
}

// repositoryCommandOwner serializes accepted work for one repository.
// Navigation loaders cooperatively observe their command context; cancellation
// does not roll back effects from earlier non-context stages.
type repositoryCommandOwner struct {
	mu                    sync.Mutex
	configMu              sync.RWMutex
	queue                 []*ownedCommand
	byID                  map[uint64]*ownedCommand
	outcomes              map[uint64]commandOutcome
	history               []uint64
	dependents            map[uint64]int
	nextID                uint64
	shutdownID            uint64
	shutdownRunning       []uint64
	shutdownRunningSet    map[uint64]struct{}
	shutdownFailureCount  int
	shutdownFailureSample commandOutcome
	cameraFailures        map[string]cameraFailureRecord
	cameraFailureSequence uint64
	currentCamera         currentCommandOutcome
	currentNavigation     currentCommandOutcome
	currentArrange        currentCommandOutcome
	currentMode           currentCommandOutcome
	closed                bool
	done                  chan struct{}
	wake                  chan struct{}
	execute               commandExecution
	dispatch              commandDispatch
	onOutcome             func(commandOutcome)
	notifyMu              sync.Mutex
	notifyPending         bool
	notifyWake            chan struct{}
	notifyClosed          bool
}

func newRepositoryCommandOwner(execute commandExecution, dispatch commandDispatch, onOutcome func(commandOutcome)) *repositoryCommandOwner {
	owner := &repositoryCommandOwner{
		byID:               make(map[uint64]*ownedCommand),
		outcomes:           make(map[uint64]commandOutcome),
		dependents:         make(map[uint64]int),
		shutdownRunningSet: make(map[uint64]struct{}),
		cameraFailures:     make(map[string]cameraFailureRecord),
		done:               make(chan struct{}),
		wake:               make(chan struct{}, 1),
		notifyWake:         make(chan struct{}, 1),
		execute:            execute,
		dispatch:           dispatch,
		onOutcome:          onOutcome,
	}
	go owner.run()
	go owner.dispatchOutcomes()
	return owner
}

// Accept must be called from the UI event handler so lock order matches user
// action order. It records the command before returning, and copies its value
// payload so later caller changes cannot alter accepted work.
func (o *repositoryCommandOwner) Accept(command repositoryCommand) (uint64, bool) {
	o.mu.Lock()
	if o.closed || command.kind == closeCommand || len(o.queue) >= commandQueueLimit {
		o.mu.Unlock()
		return 0, false
	}
	if command.dependsOn != 0 {
		dependency := o.byID[command.dependsOn]
		if dependency == nil && !(o.currentCamera.ID == command.dependsOn && o.currentCamera.Terminal) {
			o.mu.Unlock()
			return 0, false
		}
		if dependency != nil && dependency.status == commandSuperseded {
			o.mu.Unlock()
			return 0, false
		}
		if dependency != nil && dependency.terminal && dependency.status != commandSucceeded {
			o.mu.Unlock()
			return 0, false
		}
		if dependency == nil && o.currentCamera.Outcome.Status != commandSucceeded {
			o.mu.Unlock()
			return 0, false
		}
	}
	o.nextID++
	item := &ownedCommand{id: o.nextID, command: command, status: commandQueued, done: make(chan struct{})}
	item.command.id = item.id
	o.byID[item.id] = item
	// Pin before any coalesced terminal record can trigger history pruning.
	if command.dependsOn != 0 {
		if o.byID[command.dependsOn] != nil {
			o.dependents[command.dependsOn]++
		}
	}
	var superseded *ownedCommand
	if command.kind == setCameraCommand && len(o.queue) > 0 {
		last := o.queue[len(o.queue)-1]
		if last.status == commandQueued && last.command.kind == setCameraCommand && last.command.session == command.session &&
			last.id != command.dependsOn && o.dependents[last.id] == 0 {
			last.status = commandSuperseded
			o.recordLocked(last, commandSuperseded, nil)
			superseded = last
			o.queue[len(o.queue)-1] = item
		} else {
			o.queue = append(o.queue, item)
		}
	} else {
		o.queue = append(o.queue, item)
	}
	if superseded != nil {
		o.enqueueNotificationLocked(commandOutcome{ID: superseded.id, Status: commandSuperseded}, false)
	}
	slot := currentCommandOutcome{
		ID: item.id, Session: command.session, Generation: command.generation,
		TargetPath: command.targetPath, Camera: command.camera,
		Transition: command.navigation,
	}
	switch command.kind {
	case setCameraCommand:
		o.currentCamera = slot
	case navigateCommand:
		o.currentNavigation = slot
	case arrangeCommand:
		o.currentArrange = slot
	case canvasModeCommand:
		o.currentMode = slot
	}
	o.mu.Unlock()
	o.signal()
	if superseded != nil {
		o.signalNotifications()
	}
	return item.id, true
}

// Cancel succeeds only while the command is waiting to start.
func (o *repositoryCommandOwner) Cancel(id uint64) bool {
	o.mu.Lock()
	item := o.byID[id]
	if item == nil || item.status != commandQueued || item.command.kind == closeCommand {
		o.mu.Unlock()
		return false
	}
	item.status = commandCanceled
	o.recordLocked(item, commandCanceled, nil)
	if o.currentCamera.ID == id {
		o.currentCamera = currentCommandOutcome{}
	}
	if o.currentNavigation.ID == id {
		o.currentNavigation = currentCommandOutcome{}
	}
	if o.currentArrange.ID == id {
		o.currentArrange = currentCommandOutcome{}
	}
	if o.currentMode.ID == id {
		o.currentMode = currentCommandOutcome{}
	}
	o.pruneHistoryLocked()
	o.enqueueNotificationLocked(commandOutcome{ID: id, Status: commandCanceled}, false)
	o.mu.Unlock()
	o.signalNotifications()
	return true
}

// Shutdown stops acceptance and queues a close barrier. It returns at once;
// Done closes after accepted work drains and close reaches a terminal outcome.
// Outcome data is already recorded then; the bounded UI wake may still be
// queued and it never blocks shutdown completion.
func (o *repositoryCommandOwner) Shutdown(session string, watchIDs ...uint64) <-chan struct{} {
	o.mu.Lock()
	if !o.closed {
		o.closed = true
		for id, item := range o.byID {
			if item.status == commandRunning && item.command.kind != closeCommand {
				o.shutdownRunning = append(o.shutdownRunning, id)
				o.shutdownRunningSet[id] = struct{}{}
				o.watchShutdownFailureLocked(id)
			}
		}
		sort.Slice(o.shutdownRunning, func(i, j int) bool { return o.shutdownRunning[i] < o.shutdownRunning[j] })
		for _, id := range watchIDs {
			if id != 0 {
				o.watchShutdownFailureLocked(id)
			}
		}
		o.currentCamera = currentCommandOutcome{}
		o.currentNavigation = currentCommandOutcome{}
		o.currentArrange = currentCommandOutcome{}
		o.currentMode = currentCommandOutcome{}
		o.nextID++
		item := &ownedCommand{id: o.nextID, command: repositoryCommand{kind: closeCommand, session: session}, status: commandQueued, done: make(chan struct{})}
		o.shutdownID = item.id
		o.byID[item.id] = item
		o.queue = append(o.queue, item)
	}
	done := o.done
	o.mu.Unlock()
	o.signal()
	return done
}

func (o *repositoryCommandOwner) completion(id uint64) <-chan struct{} {
	o.mu.Lock()
	defer o.mu.Unlock()
	if item := o.byID[id]; item != nil {
		return item.done
	}
	return nil
}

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
	}
}

func (o *repositoryCommandOwner) recordLocked(item *ownedCommand, status commandStatus, err error) {
	outcome := commandOutcome{
		ID: item.id, Status: status, Err: err,
		Navigation: item.navigation, Arrange: item.arrange, Mode: item.mode,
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
