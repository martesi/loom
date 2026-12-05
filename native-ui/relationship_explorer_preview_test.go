package nativeui

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestRelationshipNavigationBackRejectsGatedRealPreviewResult(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, _, _, derivedID := newRelationshipPreviewJourney(t)
	type lookupResult struct {
		result service.PreviewResult
		err    error
	}
	firstLookupFinished := make(chan lookupResult, 1)
	lookupCanceled := make(chan struct{})
	lookupDecision := make(chan bool, 1)
	releaseFirst := make(chan struct{})
	var releaseFirstOnce sync.Once
	releaseFirstGate := func() { releaseFirstOnce.Do(func() { close(releaseFirst) }) }
	t.Cleanup(releaseFirstGate)
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, lookupErr := realLookup(ctx, session, request)
		firstLookupFinished <- lookupResult{result: result, err: lookupErr}
		<-ctx.Done()
		close(lookupCanceled)
		<-releaseFirst
		return result, lookupErr
	}
	desktop.preview.afterLookup = func(_ previewIdentity, current bool) { lookupDecision <- current }
	if err := tester.Click(relationshipActionName("derived.png · " + fmt.Sprint(derivedID))); err != nil {
		t.Fatalf("navigate through mounted real relationship: %v; texts=%q", err, tester.Texts())
	}
	if desktop.selectedID != derivedID {
		t.Fatalf("relationship navigation selected %d, want %d", desktop.selectedID, derivedID)
	}
	select {
	case outcome := <-firstLookupFinished:
		if outcome.err != nil || outcome.result.Outcome != service.PreviewReady || outcome.result.Image == nil {
			t.Fatalf("real cached preview did not produce a ready image before gating: outcome=%#v", outcome)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real cached preview lookup did not finish before the gate")
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("Back while real preview result is gated: %v", err)
	}
	select {
	case <-lookupCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("Back did not cancel the gated real preview request")
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace != nil || desktop.selectedID != 0 || desktop.previewStatus.Kind == previewViewReady {
		t.Fatalf("Back did not leave Recent before releasing the real preview: workspace=%#v selection=%d preview=%#v",
			desktop.workspace, desktop.selectedID, desktop.previewStatus)
	}
	releaseFirstGate()
	select {
	case current := <-lookupDecision:
		if current {
			t.Fatal("late real preview lookup remained current after Back")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("preview worker did not decide the gated real result was stale after Back")
	}
	select {
	case update := <-dispatcher.updates:
		update()
		t.Fatal("stale preview queued a UI update after Back")
	default:
	}
	tester.Frame()
	if desktop.workspace != nil || desktop.selectedID != 0 || desktop.previewStatus.Kind == previewViewReady {
		t.Fatalf("stale real preview changed workspace state after Back: workspace=%#v selection=%d preview=%#v",
			desktop.workspace, desktop.selectedID, desktop.previewStatus)
	}
}

func TestRelationshipPreviewCloseRejectsGatedRealPreviewResult(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, _, _, derivedID := newRelationshipPreviewJourney(t)
	type lookupResult struct {
		result service.PreviewResult
		err    error
	}
	lookupFinished := make(chan lookupResult, 1)
	lookupCanceled := make(chan struct{})
	lookupDecision := make(chan bool, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseGate := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseGate)
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, lookupErr := realLookup(ctx, session, request)
		lookupFinished <- lookupResult{result: result, err: lookupErr}
		<-ctx.Done()
		close(lookupCanceled)
		<-release
		return result, lookupErr
	}
	desktop.preview.afterLookup = func(_ previewIdentity, current bool) { lookupDecision <- current }
	if err := tester.Click(relationshipActionName("derived.png · " + fmt.Sprint(derivedID))); err != nil {
		t.Fatalf("navigate through mounted real relationship: %v; texts=%q", err, tester.Texts())
	}
	select {
	case outcome := <-lookupFinished:
		if outcome.err != nil || outcome.result.Outcome != service.PreviewReady || outcome.result.Image == nil {
			t.Fatalf("real cached preview did not produce a ready image before gating: outcome=%#v", outcome)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real cached preview lookup did not finish before the Close gate")
	}
	desktop.Close()
	select {
	case <-lookupCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not cancel the gated real preview request")
	}
	releaseGate()
	select {
	case current := <-lookupDecision:
		if current {
			t.Fatal("late real preview lookup remained current after Close")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("preview worker did not decide the gated real result was stale after Close")
	}
	select {
	case update := <-dispatcher.updates:
		update()
		t.Fatal("stale preview queued a UI update after Close")
	default:
	}
	if !desktop.closed || desktop.selectedID != derivedID || desktop.previewStatus.Kind == previewViewReady {
		t.Fatalf("stale real preview changed the closed desktop state: closed=%v selection=%d preview=%#v",
			desktop.closed, desktop.selectedID, desktop.previewStatus)
	}
}
