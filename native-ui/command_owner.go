package nativeui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"loom/internal/service"
)

type repositoryCommandKind uint8

const (
	setCameraCommand repositoryCommandKind = iota
	placeCommand
	navigateCommand
	closeCommand
)

// repositoryCommand is a value snapshot. Once execution starts, the owner
// never changes its payload. A queued camera may be replaced only by a newer
// adjacent camera for the same session.
type repositoryCommand struct {
	id         uint64
	generation uint64
	ctx        context.Context
	load       desktopLoad
	safeError  bool
	kind       repositoryCommandKind
	session    string
	dependsOn  uint64
	camera     service.Viewport
	imageID    int64
	targetPath string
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
	ID     uint64
	Status commandStatus
	Err    error
}

type currentCommandOutcome struct {
	ID         uint64
	Session    string
	Generation uint64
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
}

// repositoryCommandOwner serializes accepted work for one repository. The
// executor receives no cancellation signal after a command starts: a caller
// can cancel queued work, but cannot imply that an in-flight mutation stopped.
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
	shutdownCameraID      uint64
	currentCamera         currentCommandOutcome
	currentNavigation     currentCommandOutcome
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

func (o *repositoryCommandOwner) setExecutor(execute commandExecution) {
	o.configMu.Lock()
	o.execute = execute
	o.configMu.Unlock()
}

func (o *repositoryCommandOwner) executor() commandExecution {
	o.configMu.RLock()
	defer o.configMu.RUnlock()
	return o.execute
}

func (o *repositoryCommandOwner) setDispatcher(dispatch commandDispatch) {
	o.configMu.Lock()
	o.dispatch = dispatch
	o.configMu.Unlock()
}

func (o *repositoryCommandOwner) dispatcher() commandDispatch {
	o.configMu.RLock()
	defer o.configMu.RUnlock()
	return o.dispatch
}

func newRepositoryCommandOwner(execute commandExecution, dispatch commandDispatch, onOutcome func(commandOutcome)) *repositoryCommandOwner {
	owner := &repositoryCommandOwner{
		byID:               make(map[uint64]*ownedCommand),
		outcomes:           make(map[uint64]commandOutcome),
		dependents:         make(map[uint64]int),
		shutdownRunningSet: make(map[uint64]struct{}),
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
	slot := currentCommandOutcome{ID: item.id, Session: command.session, Generation: command.generation}
	switch command.kind {
	case setCameraCommand:
		o.currentCamera = slot
	case navigateCommand:
		o.currentNavigation = slot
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
		o.shutdownCameraID = o.currentCamera.ID
		o.watchShutdownFailureLocked(o.shutdownCameraID)
		sort.Slice(o.shutdownRunning, func(i, j int) bool { return o.shutdownRunning[i] < o.shutdownRunning[j] })
		for _, id := range watchIDs {
			if id != 0 {
				o.watchShutdownFailureLocked(id)
			}
		}
		o.currentCamera = currentCommandOutcome{}
		o.currentNavigation = currentCommandOutcome{}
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
	return o.shutdownFailureCount, o.shutdownFailureSample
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
	if item := o.byID[outcome.ID]; item != nil && item.command.kind == setCameraCommand && outcome.ID != o.shutdownCameraID {
		return
	}
	if errors.Is(outcome.Err, context.Canceled) {
		if _, wasRunning := o.shutdownRunningSet[outcome.ID]; !wasRunning {
			return
		}
	}
	item := o.byID[outcome.ID]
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
		if status != commandSucceeded && status != commandFailed && status != commandUnknown {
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
	outcome := commandOutcome{ID: item.id, Status: status, Err: err}
	o.outcomes[item.id] = outcome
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
	outcomeSlot := currentCommandOutcome{ID: item.id, Session: item.command.session, Generation: item.command.generation, Terminal: true, Outcome: outcome}
	if item.command.kind == setCameraCommand && o.currentCamera.ID == item.id {
		o.currentCamera = outcomeSlot
	}
	if item.command.kind == navigateCommand && o.currentNavigation.ID == item.id {
		o.currentNavigation = outcomeSlot
	}
	o.pruneHistoryLocked()
}

// enqueueNotificationLocked marks that owner state changed. The wake carries no
// result data, so multiple terminal events can share one pending notification.
func (o *repositoryCommandOwner) enqueueNotificationLocked(_ commandOutcome, closeQueue bool) {
	o.notifyMu.Lock()
	o.notifyPending = true
	if closeQueue {
		o.notifyClosed = true
	}
	o.notifyMu.Unlock()
}

func (o *repositoryCommandOwner) signalNotifications() {
	select {
	case o.notifyWake <- struct{}{}:
	default:
	}
}

// dispatchOutcomes is the only caller of the dispatcher. A blocked or
// reentrant UI dispatcher cannot block command acceptance, cancellation, or
// service execution. Current outcomes remain available in bounded owner slots
// independently of this coalesced wakeup.
func (o *repositoryCommandOwner) dispatchOutcomes() {
	for {
		o.notifyMu.Lock()
		if !o.notifyPending {
			closed := o.notifyClosed
			o.notifyMu.Unlock()
			if closed {
				return
			}
			<-o.notifyWake
			continue
		}
		o.notifyPending = false
		o.notifyMu.Unlock()

		callback := func() {
			defer func() { _ = recover() }()
			o.configMu.RLock()
			onOutcome := o.onOutcome
			o.configMu.RUnlock()
			if onOutcome != nil {
				onOutcome(commandOutcome{})
			}
		}
		func() {
			defer func() { _ = recover() }()
			o.configMu.RLock()
			dispatch := o.dispatch
			o.configMu.RUnlock()
			if dispatch == nil {
				callback()
				return
			}
			dispatch(callback)
		}()
	}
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

func (o *repositoryCommandOwner) pruneHistoryLocked() {
	for len(o.history) > commandHistoryLimit {
		oldest := -1
		for index, id := range o.history {
			isCurrentOutcome := id == o.currentCamera.ID || id == o.currentNavigation.ID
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

func (o *repositoryCommandOwner) signal() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}
