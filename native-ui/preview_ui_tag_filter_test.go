package nativeui

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestTagFilterCancelsDelayedPreviewAndRejectsLateResult(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	path, images, names, _ := seedTagFilterRepository(t)
	repository, err := repoapp.New(nil).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := LoadWorkspace(*repository)
	if err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	desktop.workspace = workspace
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(workspace.Assets)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	desktop.preview.setRepository(path)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()

	lookupStarted := make(chan int32, 2)
	lookupCanceled := make(chan int32, 2)
	firstResult := make(chan service.PreviewResult, 1)
	releaseFirst := make(chan struct{})
	releaseSecond := make(chan struct{})
	var releaseFirstOnce, releaseSecondOnce sync.Once
	releaseFirstLookup := func() { releaseFirstOnce.Do(func() { close(releaseFirst) }) }
	releaseSecondLookup := func() { releaseSecondOnce.Do(func() { close(releaseSecond) }) }
	t.Cleanup(releaseFirstLookup)
	t.Cleanup(releaseSecondLookup)
	var calls atomic.Int32
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		call := calls.Add(1)
		result, err := session.Lookup(ctx, request)
		lookupStarted <- call
		if call == 1 {
			firstResult <- result
			<-ctx.Done()
			lookupCanceled <- call
			<-releaseFirst
		} else if call == 2 {
			<-ctx.Done()
			lookupCanceled <- call
			<-releaseSecond
		}
		return result, err
	}

	tieA := images["tie-a.png"]
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(tieA.FilePath), tieA.ID)); err != nil {
		t.Fatal(err)
	}
	var cachedResult service.PreviewResult
	select {
	case cachedResult = <-firstResult:
	case <-time.After(3 * time.Second):
		t.Fatal("delayed real cached-preview lookup did not start")
	}
	if call := <-lookupStarted; call != 1 {
		t.Fatalf("first lookup call = %d, want 1", call)
	}
	if cachedResult.Outcome != service.PreviewReady || cachedResult.Image == nil {
		t.Fatalf("cached preview result = outcome %v, image=%t", cachedResult.Outcome, cachedResult.Image != nil)
	}

	caseKey := tagFilterKeyForName(t, desktop.tagFilterCatalog, names["Case"])
	if action := desktop.tagFilterAction(); action != nil {
		action(caseKey)
	}
	if desktop.tagFilterKey != caseKey || desktop.selectedID != 0 || desktop.previewStatus.Kind != previewViewIdle {
		t.Fatalf("excluding filter did not clear selection: key=%d selected=%d preview=%+v", desktop.tagFilterKey, desktop.selectedID, desktop.previewStatus)
	}
	tester.Frame()
	select {
	case call := <-lookupCanceled:
		if call != 1 {
			t.Fatalf("canceled lookup = %d, want 1", call)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tag filter did not cancel the in-flight preview")
	}
	if calls.Load() != 1 {
		t.Fatalf("filter action requested another preview: calls=%d", calls.Load())
	}

	// Release the canceled lookup only after the filter has cleared selection.
	// A second request is a worker barrier proving the late result did not
	// publish over the next valid selection.
	releaseFirstLookup()
	newest := images["newest.png"]
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(newest.FilePath), newest.ID)); err != nil {
		t.Fatalf("select the matching row after filtering: %v; text=%q", err, tester.Texts())
	}
	identity, _, requested, closed := desktop.preview.current()
	if desktop.selectedID != newest.ID || identity.imageID != newest.ID || !requested || closed {
		t.Fatalf("row click did not select and request preview for intended asset: selected=%d request=%+v requested=%t closed=%t",
			desktop.selectedID, identity, requested, closed)
	}
	deadline := time.After(3 * time.Second)
	secondStarted := false
	for !secondStarted {
		select {
		case call := <-lookupStarted:
			if call != 2 {
				t.Fatalf("worker barrier lookup = %d, want 2", call)
			}
			secondStarted = true
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-deadline:
			t.Fatal("preview worker did not advance past the canceled late result")
		}
	}

drainUpdates:
	for {
		select {
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		default:
			break drainUpdates
		}
	}
	if len(dispatcher.updates) != 0 || desktop.selectedID != newest.ID ||
		desktop.previewStatus.Kind != previewViewLoading || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatalf("late callback changed the next selection: selected=%d status=%+v pixel=%v queued=%d",
			desktop.selectedID, desktop.previewStatus, desktop.previewPixels.RGBAAt(0, 0), len(dispatcher.updates))
	}
	desktop.selectAsset(0)
	select {
	case call := <-lookupCanceled:
		if call != 2 {
			t.Fatalf("barrier cancellation = %d, want 2", call)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clearing the next selection did not cancel its preview")
	}
	releaseSecondLookup()
	desktop.Close()
	if err := desktop.preview.wait(context.Background()); err != nil {
		t.Fatalf("drain preview session: %v", err)
	}
}
