package nativeui

import (
	"errors"
	"fmt"
	"testing"
	"time"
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
	failingID, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "failing-camera", generation: failingGeneration})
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

func TestRepositoryCommandOwnerShutdownRetainsQueuedCameraFailure(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	failure := errors.New("camera save failed")
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.session == "blocker" {
			close(started)
			<-release
			return commandSucceeded, nil
		}
		return commandFailed, failure
	}, nil, nil)
	_, accepted := owner.Accept(repositoryCommand{kind: placeCommand, session: "blocker"})
	if !accepted {
		t.Fatal("blocking command rejected")
	}
	awaitSignal(t, started, "blocking command start")
	cameraID, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo/session"})
	if !accepted {
		t.Fatal("queued camera save rejected")
	}
	done := owner.Shutdown("test")
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not drain queued camera save")
	}
	failures := owner.shutdownFailures()
	if len(failures) != 1 || failures[0].ID != cameraID || !errors.Is(failures[0].Err, failure) {
		t.Fatalf("shutdown failures = %#v, want queued camera %d with its error", failures, cameraID)
	}
}
