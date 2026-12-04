package nativeui

import (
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

type commandOutcome struct {
	ID     uint64
	Status commandStatus
	Err    error
}

type commandExecution func(repositoryCommand) (commandStatus, error)
type commandDispatch func(func())

type ownedCommand struct {
	id       uint64
	command  repositoryCommand
	status   commandStatus
	done     chan struct{}
	terminal bool
}

// repositoryCommandOwner serializes accepted work for one repository. The
// executor receives no cancellation signal after a command starts: a caller
// can cancel queued work, but cannot imply that an in-flight mutation stopped.
type repositoryCommandOwner struct {
	mu        sync.Mutex
	queue     []*ownedCommand
	byID      map[uint64]*ownedCommand
	outcomes  map[uint64]commandOutcome
	nextID    uint64
	closed    bool
	done      chan struct{}
	wake      chan struct{}
	execute   commandExecution
	dispatch  commandDispatch
	onOutcome func(commandOutcome)
}

func newRepositoryCommandOwner(execute commandExecution, dispatch commandDispatch, onOutcome func(commandOutcome)) *repositoryCommandOwner {
	owner := &repositoryCommandOwner{
		byID:      make(map[uint64]*ownedCommand),
		outcomes:  make(map[uint64]commandOutcome),
		done:      make(chan struct{}),
		wake:      make(chan struct{}, 1),
		execute:   execute,
		dispatch:  dispatch,
		onOutcome: onOutcome,
	}
	go owner.run()
	return owner
}

// Accept must be called from the UI event handler so lock order matches user
// action order. It records the command before returning, and copies its value
// payload so later caller changes cannot alter accepted work.
func (o *repositoryCommandOwner) Accept(command repositoryCommand) (uint64, bool) {
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return 0, false
	}
	o.nextID++
	item := &ownedCommand{id: o.nextID, command: command, status: commandQueued, done: make(chan struct{})}
	o.byID[item.id] = item
	var superseded *ownedCommand
	if command.kind == setCameraCommand && len(o.queue) > 0 {
		last := o.queue[len(o.queue)-1]
		if last.status == commandQueued && last.command.kind == setCameraCommand && last.command.session == command.session {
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
	o.mu.Unlock()
	o.signal()
	if superseded != nil {
		o.notify(commandOutcome{ID: superseded.id, Status: commandSuperseded})
	}
	return item.id, true
}

// Cancel succeeds only while the command is waiting to start.
func (o *repositoryCommandOwner) Cancel(id uint64) bool {
	o.mu.Lock()
	item := o.byID[id]
	if item == nil || item.status != commandQueued {
		o.mu.Unlock()
		return false
	}
	item.status = commandCanceled
	o.recordLocked(item, commandCanceled, nil)
	o.mu.Unlock()
	o.notify(commandOutcome{ID: id, Status: commandCanceled})
	return true
}

// Shutdown stops acceptance and queues a close barrier. It returns at once;
// Done closes after accepted work drains and the close command completes.
func (o *repositoryCommandOwner) Shutdown(session string) <-chan struct{} {
	o.mu.Lock()
	if !o.closed {
		o.closed = true
		o.nextID++
		item := &ownedCommand{id: o.nextID, command: repositoryCommand{kind: closeCommand, session: session}, status: commandQueued, done: make(chan struct{})}
		o.byID[item.id] = item
		o.queue = append(o.queue, item)
	}
	done := o.done
	o.mu.Unlock()
	o.signal()
	return done
}

func (o *repositoryCommandOwner) Outcome(id uint64) (commandOutcome, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	outcome, ok := o.outcomes[id]
	return outcome, ok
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
			if !ok || dependency.Status != commandSucceeded {
				item.status = commandBlocked
				o.recordLocked(item, commandBlocked, dependency.Err)
				o.mu.Unlock()
				o.notify(commandOutcome{ID: item.id, Status: commandBlocked, Err: dependency.Err})
				continue
			}
		}
		item.status = commandRunning
		o.mu.Unlock()

		status, err := o.execute(item.command)
		if status != commandSucceeded && status != commandFailed && status != commandUnknown {
			status = commandUnknown
		}
		outcome := commandOutcome{ID: item.id, Status: status, Err: err}
		o.mu.Lock()
		item.status = status
		o.recordLocked(item, status, err)
		isClose := item.command.kind == closeCommand
		o.mu.Unlock()
		if isClose {
			close(o.done)
		}
		o.notify(outcome)
		if isClose {
			return
		}
	}
}

func (o *repositoryCommandOwner) recordLocked(item *ownedCommand, status commandStatus, err error) {
	o.outcomes[item.id] = commandOutcome{ID: item.id, Status: status, Err: err}
	if !item.terminal {
		item.terminal = true
		close(item.done)
	}
}

func (o *repositoryCommandOwner) notify(outcome commandOutcome) {
	if o.onOutcome == nil {
		return
	}
	callback := func() { o.onOutcome(outcome) }
	if o.dispatch == nil {
		callback()
		return
	}
	o.dispatch(callback)
}

func (o *repositoryCommandOwner) signal() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}
