package nativeui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"loom/internal/service"
)

func TestRelationshipBackWaitsForFailedCameraBeforeCancelingPreview(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, repoPath, _, derivedID := newRelationshipPreviewJourney(t)
	observer := openReadOnlyDataVersion(t, filepath.Join(repoPath, ".loom", "db.sqlite"))
	baselineVersion := observer.dataVersion(t)
	lookupReady := make(chan service.PreviewResult, 1)
	lookupDecision := make(chan bool, 1)
	lookupCanceled := make(chan struct{}, 1)
	releaseLookup := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseLookup) }) })
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID != derivedID {
			return result, err
		}
		lookupReady <- result
		select {
		case <-ctx.Done():
			lookupCanceled <- struct{}{}
		case <-releaseLookup:
		}
		return result, err
	}
	desktop.preview.afterLookup = func(identity previewIdentity, current bool) {
		if identity.imageID == derivedID {
			lookupDecision <- current
		}
	}
	clickRelationshipAction(t, tester, desktop, canvasPage, "derived.png · "+fmt.Sprint(derivedID))
	select {
	case result := <-lookupReady:
		if result.Outcome != service.PreviewReady || result.Image == nil {
			t.Fatalf("real cached preview was not ready before the gate: %#v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real cached preview did not reach the gate")
	}

	started, releaseCamera := make(chan struct{}), make(chan struct{})
	var cameraStartedOnce, cameraReleaseOnce sync.Once
	t.Cleanup(func() { cameraReleaseOnce.Do(func() { close(releaseCamera) }) })
	execute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			cameraStartedOnce.Do(func() { close(started) })
			<-releaseCamera
		}
		return execute(command)
	})
	desktop.changeCamera(service.Viewport{Zoom: 0})
	cameraID := desktop.cameraCommandID
	awaitSignal(t, started, "held invalid camera save")
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("Back while camera save is pending: %v; texts=%q", err, tester.Texts())
	}
	navigationID := desktop.activeID
	if slot := desktop.owner.CurrentNavigationOutcome(); slot.ID != navigationID || slot.Terminal || slot.Transition.kind != navigationBackToRecent {
		t.Fatalf("Back did not wait on the camera command: %#v", slot)
	}
	select {
	case <-lookupCanceled:
		t.Fatal("Back canceled the preview before its camera dependency succeeded")
	default:
	}
	if desktop.workspace == nil || desktop.selectedID != derivedID {
		t.Fatalf("pending Back changed the mounted preview selection: workspace=%#v selection=%d", desktop.workspace, desktop.selectedID)
	}
	cameraReleaseOnce.Do(func() { close(releaseCamera) })
	awaitCommand(t, desktop.owner, cameraID)
	awaitCommand(t, desktop.owner, navigationID)
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace == nil || desktop.selectedID != derivedID || !strings.HasPrefix(desktop.cameraStatus, "Camera not saved:") {
		t.Fatalf("failed camera dependency did not preserve workspace and selection: workspace=%#v selection=%d camera=%q",
			desktop.workspace, desktop.selectedID, desktop.cameraStatus)
	}
	select {
	case <-lookupCanceled:
		t.Fatal("failed camera dependency canceled the active preview")
	default:
	}
	releaseOnce.Do(func() { close(releaseLookup) })
	select {
	case current := <-lookupDecision:
		if !current {
			t.Fatal("preview result became stale while Back was blocked by the failed camera save")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("preview worker did not finish the still-current result")
	}
	for desktop.previewStatus.Kind != previewViewReady {
		awaitUpdate(t, dispatcher)()
	}
	if got := observer.dataVersion(t); got != baselineVersion {
		t.Fatalf("failed Back or cached preview changed SQLite data_version: %d -> %d", baselineVersion, got)
	}
}

func TestRelationshipBackQueueRejectionKeepsGatedPreviewActive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, repoPath, _, derivedID := newRelationshipPreviewJourney(t)
	lookupReady := make(chan service.PreviewResult, 1)
	lookupCanceled := make(chan struct{}, 1)
	releaseLookup := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseLookup) }) })
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID == derivedID {
			lookupReady <- result
			select {
			case <-ctx.Done():
				lookupCanceled <- struct{}{}
			case <-releaseLookup:
			}
		}
		return result, err
	}
	clickRelationshipAction(t, tester, desktop, canvasPage, "derived.png · "+fmt.Sprint(derivedID))
	select {
	case result := <-lookupReady:
		if result.Outcome != service.PreviewReady || result.Image == nil {
			t.Fatalf("real cached preview was not ready before queue rejection: %#v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real cached preview did not reach the gate")
	}

	started, releaseCamera := make(chan struct{}), make(chan struct{})
	var cameraStartedOnce, cameraReleaseOnce sync.Once
	t.Cleanup(func() { cameraReleaseOnce.Do(func() { close(releaseCamera) }) })
	execute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			cameraStartedOnce.Do(func() { close(started) })
			<-releaseCamera
		}
		return execute(command)
	})
	desktop.changeCamera(service.Viewport{Zoom: 0})
	cameraID := desktop.cameraCommandID
	awaitSignal(t, started, "held invalid camera save")
	queuedIDs := make([]uint64, 0, commandQueueLimit)
	for i := 0; i < commandQueueLimit; i++ {
		id, accepted := desktop.owner.Accept(repositoryCommand{
			kind: navigateCommand, session: fmt.Sprintf("preview-back-queue-fill#%d", i),
			dependsOn: cameraID,
		})
		if !accepted {
			t.Fatalf("queue filler %d was rejected before the Back action", i)
		}
		queuedIDs = append(queuedIDs, id)
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("Back with a full command queue: %v; texts=%q", err, tester.Texts())
	}
	if desktop.activeID != 0 || desktop.loading || desktop.workspace == nil || desktop.selectedID != derivedID || !strings.Contains(desktop.errorText, "unavailable") {
		t.Fatalf("rejected Back changed the mounted selection or navigation: active=%d loading=%v workspace=%#v selection=%d error=%q",
			desktop.activeID, desktop.loading, desktop.workspace, desktop.selectedID, desktop.errorText)
	}
	select {
	case <-lookupCanceled:
		t.Fatal("queue-rejected Back canceled the gated preview")
	default:
	}
	for _, id := range queuedIDs {
		if !desktop.owner.Cancel(id) {
			t.Fatalf("could not remove queued test command %d", id)
		}
	}
	cameraReleaseOnce.Do(func() { close(releaseCamera) })
	awaitCommand(t, desktop.owner, cameraID)
	drainQueuedUpdates(dispatcher)
	if desktop.workspace == nil || desktop.workspace.Repository.Path != repoPath || desktop.selectedID != derivedID {
		t.Fatalf("queue-rejected Back did not preserve the mounted repository and selection after camera completion: workspace=%#v selection=%d",
			desktop.workspace, desktop.selectedID)
	}
	select {
	case <-lookupCanceled:
		t.Fatal("queue-rejected Back canceled the gated preview after camera completion")
	default:
	}
	releaseOnce.Do(func() { close(releaseLookup) })
}

func TestSupersededBackDoesNotCancelPreviewBeforeReplacementCommit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, _, _, derivedID := newRelationshipPreviewJourney(t)
	lookupReady := make(chan service.PreviewResult, 1)
	lookupCanceled := make(chan struct{}, 1)
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID == derivedID {
			lookupReady <- result
			<-ctx.Done()
			lookupCanceled <- struct{}{}
		}
		return result, err
	}
	firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
	secondStarted, releaseSecond := make(chan struct{}), make(chan struct{})
	var firstOnce, secondOnce, releaseFirstOnce, releaseSecondOnce sync.Once
	t.Cleanup(func() {
		releaseFirstOnce.Do(func() { close(releaseFirst) })
		releaseSecondOnce.Do(func() { close(releaseSecond) })
	})
	var attempt int
	execute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == navigateCommand && command.navigation.kind == navigationBackToRecent {
			attempt++
			if attempt == 1 {
				firstOnce.Do(func() { close(firstStarted) })
				<-releaseFirst
			} else if attempt == 2 {
				secondOnce.Do(func() { close(secondStarted) })
				<-releaseSecond
			}
		}
		return execute(command)
	})
	clickRelationshipAction(t, tester, desktop, canvasPage, "derived.png · "+fmt.Sprint(derivedID))
	select {
	case result := <-lookupReady:
		if result.Outcome != service.PreviewReady || result.Image == nil {
			t.Fatalf("real cached preview was not ready before supersession: %#v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real cached preview did not reach the gate")
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("start first Back: %v", err)
	}
	firstID := desktop.activeID
	awaitSignal(t, firstStarted, "first Back load gate")
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("replace Back while its load is gated: %v", err)
	}
	secondID := desktop.activeID
	if firstID == 0 || secondID == 0 || secondID == firstID {
		t.Fatalf("second Back did not supersede the first: first=%d second=%d", firstID, secondID)
	}
	select {
	case <-lookupCanceled:
		t.Fatal("superseded Back canceled the preview before successful commit")
	default:
	}
	releaseFirstOnce.Do(func() { close(releaseFirst) })
	awaitCommand(t, desktop.owner, firstID)
	awaitSignal(t, secondStarted, "replacement Back load gate")
	select {
	case <-lookupCanceled:
		t.Fatal("replacement Back canceled the preview before successful commit")
	default:
	}
	releaseSecondOnce.Do(func() { close(releaseSecond) })
	awaitCommand(t, desktop.owner, secondID)
	cancelDeadline := time.NewTimer(5 * time.Second)
	defer cancelDeadline.Stop()
	canceled := false
	for !canceled {
		select {
		case <-lookupCanceled:
			canceled = true
		case update := <-dispatcher.updates:
			update()
		case <-cancelDeadline.C:
			t.Fatal("replacement Back did not cancel the stale preview before the deadline")
		}
	}
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace != nil || desktop.selectedID != 0 {
		t.Fatalf("replacement Back did not finish at Recent: workspace=%#v selection=%d", desktop.workspace, desktop.selectedID)
	}
}

func TestCloseBeforeBackCommitFencesPreviewAndNavigation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, _, _, derivedID := newRelationshipPreviewJourney(t)
	drainQueuedUpdates(dispatcher)
	lookupReady := make(chan service.PreviewResult, 1)
	lookupCanceled := make(chan struct{}, 1)
	backStarted, releaseBack := make(chan struct{}), make(chan struct{})
	var backOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseBack) }) })
	execute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == navigateCommand && command.navigation.kind == navigationBackToRecent {
			backOnce.Do(func() { close(backStarted) })
			<-releaseBack
		}
		return execute(command)
	})
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID == derivedID {
			lookupReady <- result
			<-ctx.Done()
			lookupCanceled <- struct{}{}
		}
		return result, err
	}
	clickRelationshipAction(t, tester, desktop, canvasPage, "derived.png · "+fmt.Sprint(derivedID))
	select {
	case result := <-lookupReady:
		if result.Outcome != service.PreviewReady || result.Image == nil {
			t.Fatalf("real cached preview was not ready before Close: %#v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real cached preview did not reach the gate")
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("start Back before Close: %v", err)
	}
	navigationID := desktop.activeID
	awaitSignal(t, backStarted, "gated Back load")
	desktop.Close()
	releaseOnce.Do(func() { close(releaseBack) })
	awaitCommand(t, desktop.owner, navigationID)
	select {
	case <-lookupCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not cancel the gated preview")
	}
	if desktop.workspace == nil || desktop.selectedID != derivedID || !desktop.closed {
		t.Fatalf("late Back start changed state after Close: closed=%v workspace=%#v selection=%d",
			desktop.closed, desktop.workspace, desktop.selectedID)
	}
}

func TestRelationshipFailedBackKeepsMountedPreviewActive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, repoPath, _, derivedID := newRelationshipPreviewJourney(t)
	observer := openReadOnlyDataVersion(t, filepath.Join(repoPath, ".loom", "db.sqlite"))
	baselineVersion := observer.dataVersion(t)
	configPath := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "Loom", "config.json")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	lookupReady := make(chan service.PreviewResult, 1)
	lookupCanceled := make(chan struct{}, 1)
	releaseLookup := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseLookup) }) })
	var closeMu sync.Mutex
	closeCount := 0
	realClose := desktop.preview.closeSession
	desktop.preview.closeSession = func(session desktopPreviewSession) error {
		closeMu.Lock()
		closeCount++
		closeMu.Unlock()
		return realClose(session)
	}
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID != derivedID {
			return result, err
		}
		lookupReady <- result
		select {
		case <-ctx.Done():
			lookupCanceled <- struct{}{}
		case <-releaseLookup:
		}
		return result, err
	}
	decisions := make(chan bool, 4)
	desktop.preview.afterLookup = func(identity previewIdentity, current bool) {
		if identity.imageID == derivedID {
			decisions <- current
		}
	}
	clickRelationshipAction(t, tester, desktop, canvasPage, "derived.png · "+fmt.Sprint(derivedID))
	select {
	case result := <-lookupReady:
		if result.Outcome != service.PreviewReady || result.Image == nil {
			t.Fatalf("real cached preview was not ready before Back: %#v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real cached preview did not reach its gate")
	}
	mountedWorkspace := desktop.workspace
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("Back with an invalid recent-list config: %v", err)
	}
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace != mountedWorkspace || desktop.selectedID != derivedID || desktop.errorText == "" {
		t.Fatalf("failed Back changed the mounted workspace or selection: workspaceSame=%v selection=%d error=%q",
			desktop.workspace == mountedWorkspace, desktop.selectedID, desktop.errorText)
	}
	select {
	case <-lookupCanceled:
		t.Fatal("failed Back canceled the still-current preview")
	default:
	}
	releaseOnce.Do(func() { close(releaseLookup) })
	select {
	case current := <-decisions:
		if !current {
			t.Fatal("preview result became stale after failed Back")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("preview worker did not accept the still-current result")
	}
	for desktop.previewStatus.Kind != previewViewReady {
		awaitUpdate(t, dispatcher)()
	}
	if got := observer.dataVersion(t); got != baselineVersion {
		t.Fatalf("failed Back or preview restoration changed SQLite data_version: %d -> %d", baselineVersion, got)
	}
	closeMu.Lock()
	defer closeMu.Unlock()
	if closeCount != 0 {
		t.Fatalf("failed Back closed the retained preview session %d times", closeCount)
	}
}
