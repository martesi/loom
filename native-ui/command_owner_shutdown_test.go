package nativeui

import (
	"errors"
	"fmt"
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
	failingID, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "failing-camera", generation: failingGeneration})
	if !accepted {
		t.Fatal("blocked operation rejected")
	}
	awaitSignal(t, started, "blocked operation start")
	for index := 0; index < commandQueueLimit; index++ {
		if _, accepted := owner.Accept(repositoryCommand{kind: placeCommand, session: fmt.Sprintf("queued-%03d", index)}); !accepted {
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
	count, sample := owner.shutdownFailureSummary()
	if count != 1 || sample.ID != failingID || !errors.Is(sample.Err, operationErr) {
		t.Fatalf("pinned shutdown failure summary = %d, %#v; want command %d with its error", count, sample, failingID)
	}
}

func TestRepositoryCommandOwnerSuccessfulNewerCameraClearsRunningFailureOnShutdown(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.camera.X == 1 {
			close(started)
			<-release
			return commandFailed, errors.New("older camera failed")
		}
		return commandSucceeded, nil
	}, nil, nil)
	first, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo#1", camera: service.Viewport{X: 1, Zoom: 1}})
	if !accepted {
		t.Fatal("older camera command was rejected")
	}
	awaitSignal(t, started, "older camera save start")
	newer, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo#1", camera: service.Viewport{X: 2, Zoom: 1}})
	if !accepted {
		t.Fatal("newer camera command was rejected")
	}
	done := owner.Shutdown("repo#1", newer)
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("owner did not finish shutdown")
	}
	if outcome, ok := owner.Outcome(newer); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("newer camera did not recover: %#v, %v", outcome, ok)
	}
	if count, sample := owner.shutdownFailureSummary(); count != 0 {
		t.Fatalf("superseded camera failure remained unresolved after recovery: count=%d sample=%#v first=%d", count, sample, first)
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
	count, sample := owner.shutdownFailureSummary()
	if count != 1 || sample.ID != cameraID || !errors.Is(sample.Err, failure) {
		t.Fatalf("shutdown failure summary = %d, %#v; want queued camera %d with its error", count, sample, cameraID)
	}
}

func TestRepositoryCommandOwnerSuccessfulCameraRecoveryClearsShutdownFailure(t *testing.T) {
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.camera.X == 1 {
			return commandFailed, errors.New("recovered camera failure")
		}
		return commandSucceeded, nil
	}, nil, nil)
	failed, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo#1", camera: service.Viewport{X: 1, Zoom: 1}})
	if !accepted {
		t.Fatal("failed camera command was rejected")
	}
	awaitCommand(t, owner, failed)
	recovered, accepted := owner.Accept(repositoryCommand{kind: setCameraCommand, session: "repo#1", camera: service.Viewport{X: 2, Zoom: 1}})
	if !accepted {
		t.Fatal("recovery camera command was rejected")
	}
	awaitCommand(t, owner, recovered)
	done := owner.Shutdown("repo#1", recovered)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("owner did not finish shutdown")
	}
	if count, sample := owner.shutdownFailureSummary(); count != 0 {
		t.Fatalf("successful camera recovery left shutdown failure count %d, representative %#v", count, sample)
	}
}

func TestRepositoryCommandOwnerKeepsAcknowledgedCameraFailureForShutdown(t *testing.T) {
	operationErr := errors.New("camera save failed before shutdown")
	owner := newRepositoryCommandOwner(func(repositoryCommand) (commandStatus, error) {
		return commandFailed, operationErr
	}, nil, nil)
	cameraID, accepted := owner.Accept(repositoryCommand{
		kind: setCameraCommand, session: "repo#1", camera: service.Viewport{X: 4, Zoom: 1},
	})
	if !accepted {
		t.Fatal("camera command was rejected")
	}
	awaitCommand(t, owner, cameraID)
	owner.AcknowledgeCameraOutcome(cameraID)
	if slot := owner.CurrentCameraOutcome(); slot.ID != 0 {
		t.Fatalf("camera acknowledgement did not retire UI outcome: %#v", slot)
	}
	done := owner.Shutdown("repo#1")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("owner did not finish shutdown")
	}
	if count, sample := owner.shutdownFailureSummary(); count != 1 || sample.ID != cameraID || !errors.Is(sample.Err, operationErr) {
		t.Fatalf("acknowledged camera failure was not retained for shutdown: count=%d sample=%#v", count, sample)
	}
}

func TestRepositoryCommandOwnerBoundsAcknowledgedCameraFailureSummary(t *testing.T) {
	operationErr := errors.New("repeated camera save failure")
	owner := newRepositoryCommandOwner(func(repositoryCommand) (commandStatus, error) {
		return commandFailed, operationErr
	}, nil, nil)
	var latestID uint64
	for index := 0; index < commandHistoryLimit+32; index++ {
		id, accepted := owner.Accept(repositoryCommand{
			kind: setCameraCommand, session: "repo#1", camera: service.Viewport{X: float64(index), Zoom: 1},
		})
		if !accepted {
			t.Fatalf("camera failure %d was rejected", index)
		}
		awaitCommand(t, owner, id)
		owner.AcknowledgeCameraOutcome(id)
		latestID = id
	}
	done := owner.Shutdown("repo#1")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("owner did not finish shutdown")
	}
	if count, sample := owner.shutdownFailureSummary(); count != commandHistoryLimit || sample.ID != latestID || !errors.Is(sample.Err, operationErr) {
		t.Fatalf("camera failure summary was not bounded and representative: count=%d sample=%#v", count, sample)
	}
}

func TestCameraRecoveryOnlyClearsFailureForSameRepository(t *testing.T) {
	operationErr := errors.New("repository A camera failure")
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.targetPath == "/repo/A" && command.camera.X == 1 {
			return commandFailed, operationErr
		}
		return commandSucceeded, nil
	}, nil, nil)
	failedA, accepted := owner.Accept(repositoryCommand{
		kind: setCameraCommand, session: "/repo/A#1", targetPath: "/repo/A",
		camera: service.Viewport{X: 1, Zoom: 1},
	})
	if !accepted {
		t.Fatal("repository A camera save was rejected")
	}
	awaitCommand(t, owner, failedA)
	owner.AcknowledgeCameraOutcome(failedA)
	savedB, accepted := owner.Accept(repositoryCommand{
		kind: setCameraCommand, session: "/repo/B#1", targetPath: "/repo/B",
		camera: service.Viewport{X: 2, Zoom: 1},
	})
	if !accepted {
		t.Fatal("repository B camera save was rejected")
	}
	awaitCommand(t, owner, savedB)
	if count, sample := owner.shutdownFailureSummary(); count != 1 || sample.ID != failedA || !errors.Is(sample.Err, operationErr) {
		t.Fatalf("repository B success cleared repository A failure: count=%d sample=%#v", count, sample)
	}
	recoveredA, accepted := owner.Accept(repositoryCommand{
		kind: setCameraCommand, session: "/repo/A#2", targetPath: "/repo/A",
		camera: service.Viewport{X: 3, Zoom: 1},
	})
	if !accepted {
		t.Fatal("repository A recovery save was rejected")
	}
	awaitCommand(t, owner, recoveredA)
	if count, sample := owner.shutdownFailureSummary(); count != 0 {
		t.Fatalf("repository A success did not clear its failure: count=%d sample=%#v", count, sample)
	}
	done := owner.Shutdown("repo#2")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("owner did not finish shutdown")
	}
}
