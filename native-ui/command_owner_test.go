package nativeui

import (
	"errors"
	"reflect"
	"sync"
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
	<-started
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
		{kind: navigateCommand, session: "repo/session-1"},
		{kind: setCameraCommand, session: "repo/session-1", camera: service.Viewport{X: 10, Zoom: 1}},
		{kind: placeCommand, session: "repo/session-1", imageID: 42, dependsOn: cameraA},
		{kind: setCameraCommand, session: "repo/session-1", camera: service.Viewport{X: 20, Zoom: 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("execution order = %#v, want %#v", got, want)
	}
	if outcome, ok := owner.Outcome(place); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("place outcome = %#v, %v", outcome, ok)
	}
	<-owner.Shutdown("repo/session-1")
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
	<-started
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
	<-owner.Shutdown("repo")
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
	<-owner.Shutdown("repo/session-1")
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
	<-owner.Shutdown("repo/session-1")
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
	<-started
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
	<-owner.Shutdown("repo")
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
	<-owner.Shutdown("repo")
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
	<-started
	shutdownStart := time.Now()
	done := owner.Shutdown("repo/session-1")
	if time.Since(shutdownStart) > 100*time.Millisecond {
		t.Fatal("shutdown blocked while an operation was running")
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

func awaitCommand(t *testing.T, owner *repositoryCommandOwner, id uint64) {
	t.Helper()
	select {
	case <-owner.completion(id):
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for command %d terminal outcome", id)
	}
}

func awaitCallback(t *testing.T, callbacks <-chan func()) func() {
	t.Helper()
	select {
	case callback := <-callbacks:
		return callback
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for dispatched outcome callback")
		return nil
	}
}

func awaitNotification(t *testing.T, notifications <-chan commandOutcome) commandOutcome {
	t.Helper()
	select {
	case outcome := <-notifications:
		return outcome
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for dispatched outcome notification")
		return commandOutcome{}
	}
}
