package nativeui

import (
	"testing"
	"time"
)

func TestRepositoryCommandOwnerRejectsExternalAndCancelableClose(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	owner := newRepositoryCommandOwner(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == placeCommand {
			close(started)
			<-release
		}
		return commandSucceeded, nil
	}, nil, nil)
	_, _ = owner.Accept(repositoryCommand{kind: placeCommand, session: "repo"})
	awaitSignal(t, started, "service operation start")
	if _, accepted := owner.Accept(repositoryCommand{kind: closeCommand, session: "repo"}); accepted {
		t.Fatal("external close command was accepted")
	}
	shutdownResult := make(chan (<-chan struct{}), 1)
	cancelResult := make(chan bool, 1)
	start := make(chan struct{})
	go func() {
		<-start
		shutdownResult <- owner.Shutdown("repo")
	}()
	go func() {
		<-start
		cancelResult <- owner.Cancel(2) // Shutdown's internal ID is predictable but not cancelable.
	}()
	close(start)
	if owner.Cancel(2) {
		t.Fatal("guessed close ID was cancelable")
	}
	var done <-chan struct{}
	select {
	case done = <-shutdownResult:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown blocked in close/cancel race")
	}
	select {
	case canceled := <-cancelResult:
		if canceled {
			t.Fatal("racing cancel removed the close barrier")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel blocked in close/cancel race")
	}
	if owner.Cancel(2) {
		t.Fatal("close barrier became cancelable after shutdown")
	}
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("close barrier did not complete")
	}
}
