package nativeui

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"loom/internal/service"
)

func TestRepositoryCommandOwnerPinsShutdownFailureAcrossFullQueueDrain(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	operationErr := errors.New("blocked command failed")
	const failingGeneration = uint64(1 << 62)
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.generation == failingGeneration {
			close(started)
			<-release
			return commandFailed, operationErr
		}
		return commandSucceeded, nil
	}, nil, nil)

	for index := 0; index < commandHistoryLimit; index++ {
		id, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "history"})
		if !accepted {
			t.Fatalf("history command %d rejected", index)
		}
		awaitCommand(t, owner, id)
	}
	failingID, accepted := owner.Accept(repositoryCommand{kind: navigateCommand, generation: failingGeneration})
	if !accepted {
		t.Fatal("blocked operation rejected")
	}
	awaitSignal(t, started, "blocked operation start")
	for index := 0; index < commandQueueLimit; index++ {
		if _, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: fmt.Sprintf("queued-%03d", index)}); !accepted {
			t.Fatalf("queued command %d rejected before queue filled", index)
		}
	}
	drained := owner.Shutdown("full-queue")
	close(release)
	select {
	case <-drained:
	case <-time.After(3 * time.Second):
		t.Fatal("owner did not drain the full queue")
	}
	if _, ok := owner.Outcome(failingID); ok {
		t.Fatal("test setup did not prune the failing command from finite history")
	}
	failures := owner.shutdownFailures()
	if len(failures) != 1 || failures[0].ID != failingID || !errors.Is(failures[0].Err, operationErr) {
		t.Fatalf("pinned shutdown failures = %#v, want command %d with its error", failures, failingID)
	}
}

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
	secondCallback := awaitCallback(t, callbacks)
	if outcome, ok := owner.Outcome(first); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("earlier terminal result lost during navigation: %#v, %v", outcome, ok)
	}
	firstCallback()
	secondCallback()
	firstNotification := awaitNotification(t, delivered)
	secondNotification := awaitNotification(t, delivered)
	if firstNotification.ID != first || firstNotification.Status != commandSucceeded || secondNotification.ID != navigate || secondNotification.Status != commandSucceeded {
		t.Fatalf("delayed notifications = %#v, %#v", firstNotification, secondNotification)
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

func TestRepositoryCommandOwnerShutdownDoesNotBlockAndDrainsRunningWork(t *testing.T) {
	started, release, closed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == placeCommand {
			close(started)
			<-release
		}
		if command.kind == closeCommand {
			close(closed)
		}
		return commandSucceeded, nil
	}, nil, nil)
	place, _ := owner.Accept(repositoryCommand{kind: placeCommand, session: "repo/session-1"})
	awaitSignal(t, started, "service operation start")
	shutdownResult := make(chan (<-chan struct{}), 1)
	go func() { shutdownResult <- owner.Shutdown("repo/session-1") }()
	var done <-chan struct{}
	select {
	case done = <-shutdownResult:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown blocked while operation was running")
	}
	if _, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo/session-1"}); accepted {
		t.Fatal("command accepted after shutdown began")
	}
	select {
	case <-done:
		t.Fatal("shutdown completed before running operation drained")
	default:
	}
	close(release)
	awaitCommand(t, owner, place)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("close barrier did not execute")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not finish after close barrier")
	}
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
	firstID := uint64(0)
	var owner *repositoryCommandOwner
	var calls int
	var callsMu sync.Mutex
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
		if outcome.ID == firstID {
			id, accepted := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "reentrant"})
			if !accepted {
				t.Error("reentrant command was rejected")
				return
			}
			reentrantID <- id
		}
	})
	firstID, _ = owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "first"})
	awaitSignal(t, firstStarted, "first command start")
	close(releaseFirst)
	awaitSignal(t, dispatchStarted, "first UI dispatch")
	secondID, accepted := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "second"})
	if !accepted {
		t.Fatal("accept blocked or rejected while dispatcher was blocked")
	}
	awaitSignal(t, secondStarted, "second command start")
	canceledID, accepted := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "queued"})
	if !accepted || !owner.Cancel(canceledID) {
		t.Fatal("cancel blocked or failed while dispatcher was blocked")
	}
	close(releaseDispatch)
	select {
	case <-reentrantID:
	case <-time.After(2 * time.Second):
		t.Fatal("reentrant dispatcher callback deadlocked")
	}
	close(releaseSecond)
	awaitCommand(t, owner, secondID)
	awaitShutdown(t, owner, "repo")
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
