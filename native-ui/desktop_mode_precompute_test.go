package nativeui

import (
	"reflect"
	"sync"
	"testing"
	"time"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func waitModePreparation(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("mode preparation did not finish")
	}
}

func nativeModePreparation(t *testing.T, desktop *Desktop) *canvasModePreparation {
	t.Helper()
	desktop.modePrecompute.mu.Lock()
	defer desktop.modePrecompute.mu.Unlock()
	job := desktop.modePrecompute.job
	if job == nil {
		t.Fatal("no alternate mode was prepared")
	}
	return job
}

func TestNativeModePrecomputeAdoptsInFlightAndCommitsAtClickWidth(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Precompute mode at click width")
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1100, 780)
	t.Cleanup(desktop.cancelCanvasModePrecomputeOnUI)
	stored := nativeGeometrySnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)

	desktop.runOnUI(desktop.scheduleCanvasModePrecomputeOnUI)
	seed := nativeModePreparation(t, desktop)
	started, release := make(chan struct{}), make(chan struct{})
	var once, startOnce sync.Once
	letFinish := func() { once.Do(func() { close(release) }) }
	t.Cleanup(letFinish)
	desktop.cancelCanvasModePrecomputeOnUI()
	desktop.modePrecompute.schedule(seed.inputs, seed.snapshot, seed.restored, 0, func(s *service.LayoutSnapshot, mode string, width, groupSpacing float64) ([]chronolayout.Box, error) {
		startOnce.Do(func() { close(started) })
		<-release
		return layoutCanvasMode(s, mode, width, groupSpacing)
	})
	waitModePreparation(t, started)
	job := nativeModePreparation(t, desktop)

	// Speculation has not mutated the source mode, geometry, or history.
	assertModeToggleState(t, tester, "edit")
	assertNativeGeometryEqual(t, stored, nativeGeometrySnapshot(t, fixture.path))
	if got := countNativeArrangeHistory(t, fixture.path); got != history {
		t.Fatalf("precompute appended history: %d != %d", got, history)
	}

	commit, finishSave := make(chan struct{}), make(chan struct{})
	var saveOnce sync.Once
	letSave := func() { saveOnce.Do(func() { close(finishSave) }) }
	t.Cleanup(letSave)
	reused := false
	desktop.modeCommit = func(_ string, _ string, _, _, after []service.GeometryUpdate) error {
		reused = job.plan != nil && len(after) > 0 && after[0].X == job.plan.after[0].X
		close(commit)
		<-finishSave
		return nil
	}
	host := committedCanvasBounds(t, tester)
	id := startNativeCanvasMode(t, desktop, tester, "view")
	letFinish()
	waitModePreparation(t, commit)
	if !reused {
		t.Fatal("click did not adopt the matching in-flight plan")
	}
	if desktop.workspace.Mode != "edit" {
		t.Fatal("target mode committed before save")
	}
	tester.Resize(1560, 920)
	tester.Frame()
	if actual := committedCanvasBounds(t, tester); actual.W <= host.W {
		t.Fatalf("resize was blocked during save: wanted more than %v, got %v", host.W, actual.W)
	}
	if desktop.workspace.Mode != "edit" {
		t.Fatal("resize committed target mode before save")
	}

	letSave()
	outcome := finishNativeCanvasMode(t, desktop, dispatcher, tester, id)
	if outcome.Status != commandSucceeded || outcome.Mode == nil ||
		!closeModeWidth(outcome.Mode.LayoutWidth, job.plan.width) {
		t.Fatalf("accepted click lost its committed packing width: %#v", outcome.Mode)
	}
	assertModeToggleState(t, tester, "view")
	if got := committedCanvasBounds(t, tester); got.W <= host.W {
		t.Fatalf("new View frame retained old host width: %v <= %v", got.W, host.W)
	}
}

func TestNativeModePrecomputeDiscardsOldWidthBeforeClick(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Invalidate idle mode geometry")
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 900, 600)
	t.Cleanup(desktop.cancelCanvasModePrecomputeOnUI)
	desktop.runOnUI(desktop.scheduleCanvasModePrecomputeOnUI)
	seed := nativeModePreparation(t, desktop)
	started, release := make(chan struct{}), make(chan struct{})
	var once, startOnce sync.Once
	letFinish := func() { once.Do(func() { close(release) }) }
	t.Cleanup(letFinish)
	desktop.cancelCanvasModePrecomputeOnUI()
	desktop.modePrecompute.schedule(seed.inputs, seed.snapshot, seed.restored, 0, func(s *service.LayoutSnapshot, mode string, width, groupSpacing float64) ([]chronolayout.Box, error) {
		startOnce.Do(func() { close(started) })
		<-release
		return layoutCanvasMode(s, mode, width, groupSpacing)
	})
	waitModePreparation(t, started)
	old := nativeModePreparation(t, desktop)

	tester.Resize(1540, 920)
	tester.Frame()
	newHost := committedCanvasBounds(t, tester)
	expectedWidth, err := resolveModeLayoutWidth("view", "", float64(newHost.W)/desktop.workspace.Viewport.Zoom)
	if err != nil || closeModeWidth(expectedWidth, old.inputs.width) {
		t.Fatalf("fixture did not change the packing input: old=%v new=%v err=%v", old.inputs.width, expectedWidth, err)
	}
	desktop.runOnUI(desktop.scheduleCanvasModePrecomputeOnUI)
	select {
	case <-old.ctx.Done():
	default:
		t.Fatal("resize did not cancel the old AOT plan")
	}
	current := nativeModePreparation(t, desktop)
	if current == old || !closeModeWidth(current.inputs.width, expectedWidth) {
		t.Fatal("latest width was not queued")
	}

	id := startNativeCanvasMode(t, desktop, tester, "view")
	outcome := finishNativeCanvasMode(t, desktop, dispatcher, tester, id)
	if outcome.Status != commandSucceeded || outcome.Mode == nil || !closeModeWidth(outcome.Mode.LayoutWidth, expectedWidth) {
		t.Fatalf("stale width reached the committed transition: expected=%v mode=%#v", expectedWidth, outcome.Mode)
	}
	letFinish()
	waitModePreparation(t, old.done)
	if old.plan != nil {
		t.Fatal("the old in-flight plan was published after the new frame")
	}
}

func TestCanvasModePrecomputeRejectsSameRevisionRestoredSnapshot(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Compare mode snapshot authority")
	before, err := service.ReadLayoutSnapshot(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	after := *before
	after.Images = append([]service.LayoutImage(nil), before.Images...)
	newWidth := 221.0
	after.Images[0].Geometry.W = &newWidth
	if sameCanvasModeSnapshot(before, &after) || reflect.DeepEqual(before, &after) {
		t.Fatal("same-revision restored geometry was accepted as current")
	}
	after = *before
	after.Relationships = append([]service.RelationshipInfo(nil), before.Relationships...)
	after.Relationships[0].PairingOrder++
	if sameCanvasModeSnapshot(before, &after) {
		t.Fatal("same-revision restored topology order was accepted as current")
	}
}

func TestCanvasModePrecomputeCancelsDenseJobOnRepositoryChange(t *testing.T) {
	var cache canvasModePrecompute
	t.Cleanup(cache.invalidate)
	all := &service.LayoutSnapshot{Revision: "1"}
	width, height := 160.0, 120.0
	for i := int64(1); i <= 16; i++ {
		all.Images = append(all.Images, service.LayoutImage{ID: i, Geometry: service.GeometryUpdate{ImageID: i, W: &width, H: &height}})
		for j := int64(1); j < i; j++ {
			id := int64(len(all.Relationships) + 1)
			all.Relationships = append(all.Relationships, service.RelationshipInfo{ID: id, SourceImageID: j, DerivedImageID: i, PairingOrder: id})
		}
	}
	oldInputs := canvasModeInputs{path: "old repository", generation: 1, source: "edit", target: "view", sourceWidth: 1000, sourceSpacing: 120, width: 1000, spacing: 120}
	cache.schedule(oldInputs, all, restoredCanvasPose{}, 0, nil)
	cache.mu.Lock()
	old := cache.job
	cache.mu.Unlock()
	for limit := time.Now().Add(time.Second); ; time.Sleep(time.Millisecond) {
		cache.mu.Lock()
		started := old.started
		cache.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("dense idle job never started")
		}
	}
	// This allows the speculative worker to reach the chronolayout engine,
	// without waiting for this deliberately expensive complete graph.
	time.Sleep(15 * time.Millisecond)
	next := oldInputs
	next.path, next.generation, next.width = "new repository", 2, 1400
	fresh := &service.LayoutSnapshot{Revision: "2"}
	cache.schedule(next, fresh, restoredCanvasPose{}, 0, nil)
	cache.mu.Lock()
	latest := cache.job
	cache.mu.Unlock()
	select {
	case <-latest.done:
	case <-time.After(time.Second):
		t.Fatal("obsolete dense layout blocked the new repository")
	}
	if old.ctx.Err() == nil || old.plan != nil || cache.take(next, fresh, restoredCanvasPose{}) == nil {
		t.Fatal("repository transition left stale work eligible or dropped the newest plan")
	}
}
