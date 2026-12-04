package main

import (
	"context"
	"errors"
	"testing"
)

type blockedDesktopLifecycle struct {
	closed       chan struct{}
	waiting      chan struct{}
	operationEnd <-chan struct{}
	waitErr      error
}

func (d *blockedDesktopLifecycle) Close() { close(d.closed) }

func (d *blockedDesktopLifecycle) WaitForShutdown(ctx context.Context) error {
	close(d.waiting)
	select {
	case <-d.operationEnd:
		return d.waitErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestRunNativeAppWaitsForAcceptedWorkAfterEventLoop(t *testing.T) {
	operationRelease := make(chan struct{})
	operationEnd := make(chan struct{})
	desktop := &blockedDesktopLifecycle{
		closed:       make(chan struct{}),
		waiting:      make(chan struct{}),
		operationEnd: operationEnd,
	}
	appReturned := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- runNativeApp(func() error {
			close(appReturned)
			return nil
		}, desktop)
	}()
	go func() {
		<-operationRelease
		close(operationEnd)
	}()

	<-appReturned
	<-desktop.closed
	<-desktop.waiting
	select {
	case err := <-done:
		t.Fatalf("app returned before accepted work drained: %v", err)
	default:
	}
	close(operationRelease)
	if err := <-done; err != nil {
		t.Fatalf("runNativeApp() error = %v", err)
	}
}

func TestRunNativeAppReportsLoopAndDrainErrors(t *testing.T) {
	loopErr := errors.New("app loop failed")
	drainErr := errors.New("shutdown barrier unknown")
	operationEnd := make(chan struct{})
	close(operationEnd)
	desktop := &blockedDesktopLifecycle{
		closed:       make(chan struct{}),
		waiting:      make(chan struct{}),
		operationEnd: operationEnd,
		waitErr:      drainErr,
	}
	err := runNativeApp(func() error { return loopErr }, desktop)
	if !errors.Is(err, loopErr) || !errors.Is(err, drainErr) {
		t.Fatalf("runNativeApp() error = %v, want both loop and shutdown failures", err)
	}
}
