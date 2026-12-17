package nativeui

import (
	"sync"
	"testing"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeIdleModePrecomputeCanceledByRepositoryNavigation(t *testing.T) {
	initial := seedNativeModeFixture(t, "Old mode precompute")
	destination := seedNativeModeFixture(t, "New mode precompute")
	d, dispatcher, tester := openNativeArrangeJourney(t, initial.path, 1200, 800)
	d.runOnUI(d.scheduleCanvasModePrecomputeOnUI)
	seed := nativeModePreparation(t, d)
	started, release := make(chan struct{}), make(chan struct{})
	var startOnce, releaseOnce sync.Once
	letFinish := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(letFinish)
	d.cancelCanvasModePrecomputeOnUI()
	d.modePrecompute.schedule(seed.inputs, seed.snapshot, seed.restored, 0, func(s *service.LayoutSnapshot, m string, w, g float64) ([]chronolayout.Box, error) {
		startOnce.Do(func() { close(started) })
		<-release
		return layoutCanvasMode(s, m, w, g)
	})
	waitModePreparation(t, started)
	old := nativeModePreparation(t, d)
	d.openRepository(destination.path)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	assertRepositoryPathSameFile(t, destination.path, d.workspace.Repository.Path)
	if old.ctx.Err() == nil {
		t.Fatal("native repository navigation did not cancel the old precompute")
	}
	letFinish()
	waitModePreparation(t, old.done)
	if old.plan != nil {
		t.Fatal("old repository published a speculative layout after navigation")
	}
}
