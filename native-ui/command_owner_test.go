package nativeui

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"loom/internal/service"
)

func TestRepositoryCommandOwnerPreservesCameraPlaceCameraBarriers(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	var order []repositoryCommand
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		mu.Lock()
		order = append(order, command)
		first := len(order) == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		return commandSucceeded, nil
	}, nil, nil)

	_, _ = owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo/session-1"})
	awaitSignal(t, started, "initial navigation start")
	cameraA, ok := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo/session-1", camera: service.Viewport{X: 10, Zoom: 1}})
	if !ok {
		t.Fatal("camera A rejected")
	}
	place, ok := owner.Accept(repositoryCommand{kind: placeCommand, session: "repo/session-1", imageID: 42, dependsOn: cameraA})
	if !ok {
		t.Fatal("place rejected")
	}
	cameraB, ok := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo/session-1", camera: service.Viewport{X: 20, Zoom: 1}})
	if !ok {
		t.Fatal("camera B rejected")
	}
	close(release)
	awaitCommand(t, owner, cameraB)
	mu.Lock()
	got := append([]repositoryCommand(nil), order...)
	mu.Unlock()
	want := []repositoryCommand{
		{id: 1, kind: navigateCommand, session: "repo/session-1"},
		{id: 2, kind: setCameraCommand, session: "repo/session-1", camera: service.Viewport{X: 10, Zoom: 1}},
		{id: 3, kind: placeCommand, session: "repo/session-1", imageID: 42, dependsOn: cameraA},
		{id: 4, kind: setCameraCommand, session: "repo/session-1", camera: service.Viewport{X: 20, Zoom: 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("execution order = %#v, want %#v", got, want)
	}
	if outcome, ok := owner.Outcome(place); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("place outcome = %#v, %v", outcome, ok)
	}
	awaitShutdown(t, owner, "repo/session-1")
}

func TestRepositoryCommandOwnerCoalescesOnlyAdjacentQueuedCameras(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	var order []repositoryCommand
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		mu.Lock()
		order = append(order, command)
		first := len(order) == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		return commandSucceeded, nil
	}, nil, nil)
	_, _ = owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo"})
	awaitSignal(t, started, "initial navigation start")
	oldCamera, _ := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo", camera: service.Viewport{X: 1, Zoom: 1}})
	_, _ = owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo", camera: service.Viewport{X: 2, Zoom: 1}})
	barrier, _ := owner.Accept(repositoryCommand{kind: placeCommand, session: "repo", imageID: 7})
	otherSessionCamera, _ := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo/session-2", camera: service.Viewport{X: 3, Zoom: 1}})
	close(release)
	awaitCommand(t, owner, otherSessionCamera)
	if outcome, ok := owner.Outcome(oldCamera); !ok || outcome.Status != commandSuperseded {
		t.Fatalf("coalesced camera outcome = %#v, %v", outcome, ok)
	}
	mu.Lock()
	got := append([]repositoryCommand(nil), order...)
	mu.Unlock()
	if len(got) != 4 || got[1].camera.X != 2 || got[2].kind != placeCommand || got[3].session != "repo/session-2" {
		t.Fatalf("coalescing crossed a barrier or session: %#v", got)
	}
	if outcome, ok := owner.Outcome(barrier); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("barrier outcome = %#v, %v", outcome, ok)
	}
	awaitShutdown(t, owner, "repo")
}

func TestRepositoryCommandOwnerDoesNotCoalesceReferencedCamera(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	var cameras []repositoryCommand
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == navigateCommand {
			close(started)
			<-release
		}
		if command.kind == setCameraCommand {
			mu.Lock()
			cameras = append(cameras, command)
			mu.Unlock()
		}
		return commandSucceeded, nil
	}, nil, nil)
	_, _ = owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo"})
	awaitSignal(t, started, "navigation start")
	cameraA, _ := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo", camera: service.Viewport{X: 1, Zoom: 1}})
	cameraB, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo", camera: service.Viewport{X: 2, Zoom: 1}, dependsOn: cameraA})
	if !accepted {
		t.Fatal("dependent camera rejected")
	}
	close(release)
	awaitCommand(t, owner, cameraB)
	mu.Lock()
	got := append([]repositoryCommand(nil), cameras...)
	mu.Unlock()
	if len(got) != 2 || got[0].camera.X != 1 || got[1].camera.X != 2 {
		t.Fatalf("referenced camera was coalesced: %#v", got)
	}
	awaitShutdown(t, owner, "repo")
}

func TestRepositoryCommandOwnerRejectsDependencyOnSupersededCamera(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == navigateCommand {
			close(started)
			<-release
		}
		return commandSucceeded, nil
	}, nil, nil)
	_, _ = owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo"})
	awaitSignal(t, started, "navigation start")
	oldCamera, _ := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo", camera: service.Viewport{X: 1, Zoom: 1}})
	_, _ = owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo", camera: service.Viewport{X: 2, Zoom: 1}})
	if _, accepted := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "/next", dependsOn: oldCamera}); accepted {
		t.Fatal("accepted a command depending on a superseded camera")
	}
	close(release)
	awaitCommand(t, owner, oldCamera)
	awaitShutdown(t, owner, "repo")
}

func TestRepositoryCommandOwnerFailureBlocksDependentNavigation(t *testing.T) {
	failure := errors.New("fixture service failure")
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == placeCommand {
			return commandFailed, failure
		}
		return commandSucceeded, nil
	}, nil, nil)
	place, _ := owner.Accept(repositoryCommand{kind: placeCommand, session: "repo/session-1"})
	navigate, _ := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo/session-1", targetPath: "/other", dependsOn: place})
	awaitCommand(t, owner, navigate)
	if outcome, _ := owner.Outcome(place); outcome.Status != commandFailed || !errors.Is(outcome.Err, failure) {
		t.Fatalf("failed service outcome = %#v", outcome)
	}
	if outcome, _ := owner.Outcome(navigate); outcome.Status != commandBlocked {
		t.Fatalf("dependent navigation outcome = %#v, want blocked", outcome)
	}
	awaitShutdown(t, owner, "repo/session-1")
}

func TestRepositoryCommandOwnerKeepsOutcomeAcrossDelayedNavigationCallback(t *testing.T) {
	callbacks := make(chan func(), 8)
	delivered := make(chan commandOutcome, 8)
	owner := newRepositoryCommandOwner(func(repositoryCommand) (commandStatus, error) {
		return commandSucceeded, nil
	}, func(callback func()) { callbacks <- callback }, func(outcome commandOutcome) { delivered <- outcome })
	first, _ := owner.Accept(repositoryCommand{kind: placeCommand, session: "repo/session-1"})
	awaitCommand(t, owner, first)
	firstCallback := awaitCallback(t, callbacks)
	navigate, _ := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo/session-1", targetPath: "/next"})
	awaitCommand(t, owner, navigate)
	if outcome, ok := owner.Outcome(first); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("earlier terminal result lost during navigation: %#v, %v", outcome, ok)
	}
	firstCallback()
	secondCallback := awaitCallback(t, callbacks)
	secondCallback()
	firstNotification := awaitNotification(t, delivered)
	secondNotification := awaitNotification(t, delivered)
	if firstNotification.ID != 0 || secondNotification.ID != 0 {
		t.Fatalf("wake notifications carried stale command results: %#v, %#v", firstNotification, secondNotification)
	}
	if slot := owner.CurrentNavigationOutcome(); slot.ID != navigate || !slot.Terminal || slot.Outcome.Status != commandSucceeded {
		t.Fatalf("navigation result was not retained independently of wakeups: %#v", slot)
	}
	if outcome, ok := owner.Outcome(first); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("delayed callback erased terminal result: %#v, %v", outcome, ok)
	}
	awaitShutdown(t, owner, "repo/session-1")
}

func TestRepositoryCommandOwnerCancellationOnlyBeforeStart(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == placeCommand {
			close(started)
			<-release
		}
		return commandSucceeded, nil
	}, nil, nil)
	running, _ := owner.Accept(repositoryCommand{kind: placeCommand, session: "repo"})
	awaitSignal(t, started, "service operation start")
	queued, _ := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "/queued"})
	if !owner.Cancel(queued) {
		t.Fatal("queued command was not canceled")
	}
	if owner.Cancel(running) {
		t.Fatal("started service operation was reported canceled")
	}
	close(release)
	awaitCommand(t, owner, running)
	if outcome, ok := owner.Outcome(queued); !ok || outcome.Status != commandCanceled {
		t.Fatalf("queued cancellation outcome = %#v, %v", outcome, ok)
	}
	awaitShutdown(t, owner, "repo")
}

func TestRepositoryCommandOwnerUnknownOutcomeIsTerminalAndBlocksRetry(t *testing.T) {
	calls := 0
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		calls++
		if command.kind == placeCommand {
			return commandUnknown, errors.New("service returned without commit status")
		}
		return commandSucceeded, nil
	}, nil, nil)
	place, _ := owner.Accept(repositoryCommand{kind: placeCommand, session: "repo"})
	navigate, _ := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", dependsOn: place})
	awaitCommand(t, owner, navigate)
	if calls != 1 {
		t.Fatalf("unknown operation was retried; executor calls = %d", calls)
	}
	if outcome, _ := owner.Outcome(place); outcome.Status != commandUnknown {
		t.Fatalf("unknown outcome = %#v", outcome)
	}
	awaitShutdown(t, owner, "repo")
}

func TestRepositoryCommandOwnerConcurrentAcceptsExecuteInAssignedOrder(t *testing.T) {
	const count = 32
	var mu sync.Mutex
	var executed []int
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		var value int
		_, _ = fmt.Sscan(command.targetPath, &value)
		mu.Lock()
		executed = append(executed, value)
		mu.Unlock()
		return commandSucceeded, nil
	}, nil, nil)
	type accepted struct {
		id    uint64
		value int
	}
	acceptedCommands := make([]accepted, count)
	var wait sync.WaitGroup
	for i := 0; i < count; i++ {
		wait.Add(1)
		go func(value int) {
			defer wait.Done()
			id, ok := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: fmt.Sprint(value)})
			if !ok {
				t.Errorf("concurrent command %d rejected", value)
				return
			}
			acceptedCommands[value] = accepted{id: id, value: value}
		}(i)
	}
	acceptedDone := make(chan struct{})
	go func() {
		wait.Wait()
		close(acceptedDone)
	}()
	select {
	case <-acceptedDone:
	case <-time.After(2 * time.Second):
		t.Fatal("concurrent command acceptance blocked")
	}
	var last uint64
	for _, command := range acceptedCommands {
		last = max(last, command.id)
	}
	awaitCommand(t, owner, last)
	sort.Slice(acceptedCommands, func(i, j int) bool { return acceptedCommands[i].id < acceptedCommands[j].id })
	mu.Lock()
	got := append([]int(nil), executed...)
	mu.Unlock()
	for index, command := range acceptedCommands {
		if got[index] != command.value {
			t.Fatalf("execution order = %v; accepted order = %#v", got, acceptedCommands)
		}
	}
	awaitShutdown(t, owner, "repo")
}

func TestRepositoryCommandOwnerDispatcherCannotBlockOwnerAndCanReenter(t *testing.T) {
	dispatchStarted, releaseDispatch := make(chan struct{}), make(chan struct{})
	firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
	secondStarted, releaseSecond := make(chan struct{}), make(chan struct{})
	var dispatchReleaseOnce, firstReleaseOnce, secondReleaseOnce sync.Once
	releaseDispatcher := func() { dispatchReleaseOnce.Do(func() { close(releaseDispatch) }) }
	releaseFirstCommand := func() { firstReleaseOnce.Do(func() { close(releaseFirst) }) }
	releaseSecondCommand := func() { secondReleaseOnce.Do(func() { close(releaseSecond) }) }
	var callWG sync.WaitGroup
	var firstID atomic.Uint64
	var owner *repositoryCommandOwner
	var calls int
	var callsMu sync.Mutex
	var reenterOnce sync.Once
	reentrantID := make(chan uint64, 1)
	owner = newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.targetPath == "first" {
			close(firstStarted)
			<-releaseFirst
			return commandSucceeded, nil
		}
		if command.targetPath == "second" {
			close(secondStarted)
			<-releaseSecond
		}
		return commandSucceeded, nil
	}, func(callback func()) {
		callsMu.Lock()
		calls++
		firstDispatch := calls == 1
		callsMu.Unlock()
		if firstDispatch {
			close(dispatchStarted)
			<-releaseDispatch
		}
		callback()
	}, func(outcome commandOutcome) {
		if outcome.ID != 0 {
			t.Errorf("coalesced dispatcher wake carried outcome payload: %#v", outcome)
			return
		}
		id := firstID.Load()
		retained, ok := owner.Outcome(id)
		if id != 0 && ok && retained.Status == commandSucceeded {
			reenterOnce.Do(func() {
				reentrantCommandID, accepted := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "reentrant"})
				if !accepted {
					t.Error("reentrant command was rejected")
					return
				}
				reentrantID <- reentrantCommandID
			})
		}
	})
	defer awaitShutdown(t, owner, "repo")
	defer func() {
		releaseFirstCommand()
		releaseDispatcher()
		releaseSecondCommand()
		callsDone := make(chan struct{})
		go func() { callWG.Wait(); close(callsDone) }()
		select {
		case <-callsDone:
		case <-time.After(2 * time.Second):
			t.Error("owner calls did not exit after releasing dispatcher gates")
		}
	}()
	firstCommandID, accepted := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "first"})
	if !accepted {
		t.Fatal("first command was rejected")
	}
	firstID.Store(firstCommandID)
	awaitSignal(t, firstStarted, "first command start")
	releaseFirstCommand()
	awaitSignal(t, dispatchStarted, "first UI dispatch")
	type acceptResult struct {
		id       uint64
		accepted bool
	}
	acceptedSecond := make(chan acceptResult, 1)
	callWG.Add(1)
	go func() {
		defer callWG.Done()
		id, accepted := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "second"})
		acceptedSecond <- acceptResult{id: id, accepted: accepted}
	}()
	var second acceptResult
	select {
	case second = <-acceptedSecond:
	case <-time.After(2 * time.Second):
		releaseDispatcher()
		t.Fatal("accept blocked while dispatcher was blocked")
	}
	secondID := second.id
	accepted = second.accepted
	if !accepted {
		t.Fatal("accept blocked or rejected while dispatcher was blocked")
	}
	awaitSignal(t, secondStarted, "second command start")
	queuedResult := make(chan acceptResult, 1)
	callWG.Add(1)
	go func() {
		defer callWG.Done()
		id, accepted := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "queued"})
		queuedResult <- acceptResult{id: id, accepted: accepted}
	}()
	var queued acceptResult
	select {
	case queued = <-queuedResult:
	case <-time.After(2 * time.Second):
		releaseDispatcher()
		t.Fatal("queued accept blocked while dispatcher was blocked")
	}
	if !queued.accepted {
		t.Fatal("queued command was rejected while dispatcher was blocked")
	}
	canceledResult := make(chan bool, 1)
	callWG.Add(1)
	go func() {
		defer callWG.Done()
		canceledResult <- owner.Cancel(queued.id)
	}()
	select {
	case accepted = <-canceledResult:
	case <-time.After(2 * time.Second):
		releaseDispatcher()
		t.Fatal("cancel blocked while dispatcher was blocked")
	}
	if !accepted {
		t.Fatal("cancel blocked or failed while dispatcher was blocked")
	}
	releaseDispatcher()
	select {
	case <-reentrantID:
	case <-time.After(2 * time.Second):
		t.Fatal("reentrant dispatcher callback deadlocked")
	}
	releaseSecondCommand()
	awaitCommand(t, owner, secondID)
}

func TestRepositoryCommandOwnerRejectsDependencyOnFailedCamera(t *testing.T) {
	failure := errors.New("camera save failed")
	owner := newRepositoryCommandOwner(func(repositoryCommand) (commandStatus, error) {
		return commandFailed, failure
	}, nil, nil)
	defer awaitShutdown(t, owner, "repo#1")
	cameraID, accepted := owner.Accept(repositoryCommand{
		kind: setCameraCommand, session: "repo#1", targetPath: "/repo",
		camera: service.Viewport{X: 3, Y: -2, Zoom: 1.2},
	})
	if !accepted {
		t.Fatal("camera command was rejected")
	}
	awaitCommand(t, owner, cameraID)

	if _, accepted := owner.Accept(repositoryCommand{
		kind: navigateCommand, session: "navigation#2", generation: 2, dependsOn: cameraID,
	}); accepted {
		t.Fatal("navigation was accepted with a dependency that had already failed")
	}
	if slot := owner.CurrentCameraOutcome(); slot.ID != cameraID || !slot.Terminal || slot.Outcome.Status != commandFailed {
		t.Fatalf("failed camera outcome was not retained for navigation gating: %#v", slot)
	}
}

func TestRepositoryCommandOwnerNilAndPanickingExecutorsAreTerminal(t *testing.T) {
	nilOwner := newRepositoryCommandOwner(nil, nil, nil)
	nilCommand, _ := nilOwner.Accept(repositoryCommand{kind: placeCommand, session: "repo"})
	awaitCommand(t, nilOwner, nilCommand)
	if outcome, _ := nilOwner.Outcome(nilCommand); outcome.Status != commandFailed || outcome.Err == nil {
		t.Fatalf("nil executor outcome = %#v", outcome)
	}
	awaitShutdown(t, nilOwner, "repo")

	panicOwner := newRepositoryCommandOwner(func(repositoryCommand) (commandStatus, error) {
		panic("fixture panic")
	}, nil, nil)
	panicCommand, _ := panicOwner.Accept(repositoryCommand{kind: placeCommand, session: "repo"})
	awaitCommand(t, panicOwner, panicCommand)
	if outcome, _ := panicOwner.Outcome(panicCommand); outcome.Status != commandUnknown || outcome.Err == nil {
		t.Fatalf("panicking executor outcome = %#v", outcome)
	}
	awaitShutdown(t, panicOwner, "repo")
}

func TestRepositoryCommandOwnerBoundsTerminalHistory(t *testing.T) {
	owner := newRepositoryCommandOwner(func(repositoryCommand) (commandStatus, error) {
		return commandSucceeded, nil
	}, nil, nil)
	first, _ := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo"})
	awaitCommand(t, owner, first)
	var latest uint64
	for i := 0; i < commandHistoryLimit+8; i++ {
		latest, _ = owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo"})
		awaitCommand(t, owner, latest)
	}
	if _, ok := owner.Outcome(first); ok {
		t.Fatal("old terminal outcome survived bounded retention")
	}
	if outcome, ok := owner.Outcome(latest); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("latest terminal outcome = %#v, %v", outcome, ok)
	}
	owner.mu.Lock()
	retained := len(owner.outcomes)
	owner.mu.Unlock()
	if retained > commandHistoryLimit {
		t.Fatalf("retained %d outcomes, limit %d", retained, commandHistoryLimit)
	}
	awaitShutdown(t, owner, "repo")
}
