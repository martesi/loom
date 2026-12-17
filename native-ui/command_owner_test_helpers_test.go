package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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

func awaitSignal(t *testing.T, signal <-chan struct{}, description string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
	}
}

func awaitShutdown(t *testing.T, owner *repositoryCommandOwner, session string) {
	t.Helper()
	requested := make(chan (<-chan struct{}), 1)
	go func() { requested <- owner.Shutdown(session) }()
	var done <-chan struct{}
	select {
	case done = <-requested:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown call blocked")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not drain accepted work")
	}
}

func awaitCameraStatus(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, want string) {
	t.Helper()
	tester.Frame()
	visible := want != "Camera saved."
	matches := func() bool {
		shown := tester.HasText(cameraFailureTitle) || tester.HasText(cameraUnsavedSuffix[1:]) ||
			tester.HasText(cameraUnknownSuffix[1:])
		return desktop.cameraStatus == want && shown == visible
	}
	if matches() {
		return
	}
	for wake := 0; wake < 8; wake++ {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
		if matches() {
			return
		}
	}
	t.Fatalf("camera status %q (visible=%v) did not match after UI wakes: status=%q texts=%q",
		want, visible, desktop.cameraStatus, tester.Texts())
}

func awaitCompletion(t *testing.T, done <-chan struct{}, description string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
	}
}
