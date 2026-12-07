package nativeui

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"loom/internal/service"
)

func TestRepositoryCommandOwnerCoalescingPinsSharedDependencyAtFullHistory(t *testing.T) {
	gateStarted, releaseGate := make(chan struct{}), make(chan struct{})
	barrierStarted, releaseBarrier := make(chan struct{}), make(chan struct{})
	var gateOnce, barrierOnce sync.Once
	openGate := func() { gateOnce.Do(func() { close(releaseGate) }) }
	openBarrier := func() { barrierOnce.Do(func() { close(releaseBarrier) }) }
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		switch command.targetPath {
		case "gate":
			close(gateStarted)
			<-releaseGate
		case "barrier":
			close(barrierStarted)
			<-releaseBarrier
		}
		return commandSucceeded, nil
	}, nil, nil)
	t.Cleanup(func() {
		openGate()
		openBarrier()
		done := owner.Shutdown("repo")
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("command owner did not stop during test cleanup")
		}
	})

	_, _ = owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "gate"})
	awaitSignal(t, gateStarted, "gate command start")
	dependency, ok := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "dependency"})
	if !ok {
		t.Fatal("dependency command rejected")
	}
	var filler uint64
	// The gate is already running; leave room for the dependency and barrier
	// within the bounded queue while still filling terminal history to its cap.
	for i := 0; i < commandHistoryLimit-2; i++ {
		filler, ok = owner.Accept(repositoryCommand{
			kind:    setCameraCommand,
			session: fmt.Sprintf("filler-%d", i),
			camera:  service.Viewport{X: float64(i), Zoom: 1},
		})
		if !ok {
			t.Fatalf("history filler %d rejected", i)
		}
	}
	openGate()
	awaitCommand(t, owner, filler)
	if _, ok := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "barrier"}); !ok {
		t.Fatal("barrier command rejected")
	}
	awaitSignal(t, barrierStarted, "history barrier start")
	cameraID, ok := owner.Accept(repositoryCommand{
		kind:      setCameraCommand,
		session:   "target",
		dependsOn: dependency,
		camera:    service.Viewport{X: 1, Zoom: 1},
	})
	if !ok {
		t.Fatal("dependent camera rejected")
	}

	for i := 0; i < commandHistoryLimit+32; i++ {
		cameraID, ok = owner.Accept(repositoryCommand{
			kind:      setCameraCommand,
			session:   "target",
			dependsOn: dependency,
			camera:    service.Viewport{X: float64(i + 2), Zoom: 1},
		})
		if !ok {
			t.Fatalf("camera %d was rejected after dependency coalescing and history rollover", i)
		}
	}
	if outcome, ok := owner.Outcome(dependency); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("shared camera dependency was pruned: %#v, %v", outcome, ok)
	}
	openBarrier()
	awaitCommand(t, owner, cameraID)
	if outcome, ok := owner.Outcome(cameraID); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("latest camera after dependency rollover = %#v, %v", outcome, ok)
	}
	owner.mu.Lock()
	remainingDependents := owner.dependents[dependency]
	owner.mu.Unlock()
	if remainingDependents != 0 {
		t.Fatalf("camera dependency retained %d completed dependents", remainingDependents)
	}
	awaitShutdown(t, owner, "repo")
}

func TestRepositoryCommandOwnerWaitsForRescanInstallationBeforeNextCommand(t *testing.T) {
	rescanFinished := make(chan struct{})
	laterCommandStarted := make(chan struct{})
	var owner *repositoryCommandOwner
	owner = newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		switch command.kind {
		case rescanCommand:
			owner.setRescanResult(command.id, &desktopRescanPayload{requestID: 1})
			close(rescanFinished)
		case placeCommand:
			close(laterCommandStarted)
		}
		return commandSucceeded, nil
	}, nil, nil)
	t.Cleanup(func() { awaitShutdown(t, owner, "rescan-install-barrier") })

	rescanID, accepted := owner.Accept(repositoryCommand{
		kind: rescanCommand, session: "rescan", rescanRequestID: 1,
	})
	if !accepted {
		t.Fatal("rescan command was rejected")
	}
	laterID, accepted := owner.Accept(repositoryCommand{kind: placeCommand, session: "later"})
	if !accepted {
		t.Fatal("command after rescan was rejected")
	}
	awaitSignal(t, rescanFinished, "rescan command completion")
	awaitCommand(t, owner, rescanID)
	if slot := owner.CurrentRescanOutcome(); slot.ID != rescanID || !slot.Terminal || slot.Outcome.Rescan == nil {
		t.Fatalf("rescan outcome was not retained for UI installation: %#v", slot)
	}
	select {
	case <-laterCommandStarted:
		t.Fatal("later repository command started before the rescan workspace was installed")
	default:
	}

	owner.AcknowledgeRescanOutcome(rescanID)
	awaitCommand(t, owner, laterID)
	awaitSignal(t, laterCommandStarted, "command after rescan installation")
}

func TestRepositoryCommandOwnerCoalescesWakeupsAcrossBlockedDispatchAndShutdown(t *testing.T) {
	firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
	dispatchStarted, releaseDispatch := make(chan struct{}), make(chan struct{})
	callbacks := make(chan func(), 4)
	delivered := make(chan commandOutcome, 4)
	dispatchCalls := 0
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.targetPath == "first" {
			close(firstStarted)
			<-releaseFirst
		}
		return commandSucceeded, nil
	}, func(callback func()) {
		dispatchCalls++ // Only the owner's serialized notification loop calls this.
		if dispatchCalls == 1 {
			close(dispatchStarted)
			<-releaseDispatch
		}
		callbacks <- callback
	}, func(outcome commandOutcome) { delivered <- outcome })
	t.Cleanup(func() {
		closeOnce(releaseFirst)
		closeOnce(releaseDispatch)
		awaitShutdown(t, owner, "repo")
	})

	firstID, _ := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "first"})
	awaitSignal(t, firstStarted, "first operation start")
	canceledID, _ := owner.Accept(repositoryCommand{kind: navigateCommand, session: "repo", targetPath: "canceled"})
	if !owner.Cancel(canceledID) {
		t.Fatal("queued command was not canceled")
	}
	awaitSignal(t, dispatchStarted, "blocked UI dispatch")
	close(releaseFirst)
	awaitCommand(t, owner, firstID)

	shutdownReturned := make(chan (<-chan struct{}), 1)
	go func() { shutdownReturned <- owner.Shutdown("repo") }()
	var done <-chan struct{}
	select {
	case done = <-shutdownReturned:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown call blocked behind UI dispatch")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown waited for a blocked UI notification")
	}
	if outcome, ok := owner.Outcome(firstID); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("first terminal outcome missing before UI callback: %#v, %v", outcome, ok)
	}
	close(releaseDispatch)

	for i := 0; i < 2; i++ {
		awaitCallback(t, callbacks)()
	}
	got := []commandOutcome{awaitNotification(t, delivered), awaitNotification(t, delivered)}
	if got[0].ID != 0 || got[1].ID != 0 {
		t.Fatalf("coalesced wakeups carried command results: %#v", got)
	}
	if slot := owner.CurrentNavigationOutcome(); slot.ID != 0 {
		t.Fatalf("canceled navigation outcome slot was not released: %#v", slot)
	}
}

func closeOnce(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}
