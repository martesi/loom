package nativeui

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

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
