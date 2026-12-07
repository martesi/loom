package nativeui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeArrangeRejectsStaleRevisionReloadsAndAllowsRetry(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Arrange Stale", readNativeArrangeGolden(t, "refinement-b.json"), nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	images := &service.ImageService{}
	staleID := fixture.ids["b.png"]
	interveningX, interveningY := 555.0, 666.0
	var injected bool
	desktop.arrangeCommit = func(path, revision string, expected, before, after []service.GeometryUpdate) error {
		if !injected {
			injected = true
			if err := images.SetGeometry(path, []service.GeometryUpdate{{
				ImageID: staleID, X: &interveningX, Y: &interveningY,
				W: expectedSize(expected, staleID, true), H: expectedSize(expected, staleID, false),
			}}); err != nil {
				return fmt.Errorf("inject intervening geometry write: %w", err)
			}
		}
		return images.SetGeometryFromDisplayAtRevision(path, revision, expected, before, after)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	staleCommand := clickNativeArrange(t, desktop, dispatcher, tester)
	staleOutcome, ok := desktop.owner.Outcome(staleCommand)
	if !ok || staleOutcome.Status != commandFailed || staleOutcome.Err == nil ||
		!strings.Contains(staleOutcome.Err.Error(), "stale layout revision") {
		t.Fatalf("stale Arrange outcome = %#v, found=%v", staleOutcome, ok)
	}
	if !strings.HasPrefix(desktop.arrangeStatus, "Arrange failed:") || !tester.HasText(desktop.arrangeStatus) {
		t.Fatalf("stale Arrange failure is not visible: status=%q text=%q", desktop.arrangeStatus, tester.Texts())
	}
	reloaded := findCanvasImage(t, desktop.workspace.Canvas, staleID)
	if !reloaded.Placed || reloaded.CanvasX != interveningX || reloaded.CanvasY != interveningY {
		t.Fatalf("stale write did not reload the current backend canvas: %#v", reloaded)
	}
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("stale Arrange committed a geometry history entry in addition to the injected write")
	}
	desktop.arrangeCommit = nil
	retry := clickNativeArrange(t, desktop, dispatcher, tester)
	retryOutcome, ok := desktop.owner.Outcome(retry)
	if !ok || retryOutcome.Status != commandSucceeded || desktop.arrangeStatus != "Arrange complete." {
		t.Fatalf("Arrange retry did not succeed after the stale reload: outcome=%#v status=%q", retryOutcome, desktop.arrangeStatus)
	}
}

func TestNativeArrangeCompletionCannotReplaceNavigatedWorkspace(t *testing.T) {
	first := seedNativeArrangeFixture(t, "Native Arrange Navigation Source", readNativeArrangeGolden(t, "refinement-b.json"), nativeArrangeFixtureOptions{})
	second := seedNativeArrangeFixture(t, "Native Arrange Navigation Target", chronolayout.Input{}, nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, first.path, 1280, 800)
	started, release := holdNativeArrangeCommit(t, desktop)
	commandID := clickNativeArrangeUntilRunning(t, desktop, tester)
	awaitSignal(t, started, "serialized native Arrange write")
	desktop.openRepository(second.path)
	if desktop.workspace == nil || !desktop.loading {
		t.Fatalf("repository navigation did not start while Arrange was running: workspace=%#v loading=%v",
			desktop.workspace, desktop.loading)
	}
	release()
	awaitCommand(t, desktop.owner, commandID)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != second.path || desktop.loading {
		t.Fatalf("stale Arrange completion replaced the navigated workspace: workspace=%#v loading=%v",
			desktop.workspace, desktop.loading)
	}
	if desktop.arrangeStatus != "" {
		t.Fatalf("old repository Arrange status leaked into the new workspace: %q", desktop.arrangeStatus)
	}
	if len(desktop.workspace.Canvas.Images) != 0 || len(desktop.workspace.Canvas.Relationships) != 0 {
		t.Fatalf("new empty repository received old canvas data: %#v", desktop.workspace.Canvas)
	}
}

func TestNativeArrangeRepositoryCommandDrainsOnShutdown(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Arrange Shutdown", readNativeArrangeGolden(t, "refinement-b.json"), nativeArrangeFixtureOptions{})
	desktop, _, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	started, release := holdNativeArrangeCommit(t, desktop)
	commandID := clickNativeArrangeUntilRunning(t, desktop, tester)
	awaitSignal(t, started, "native Arrange command before window shutdown")
	desktop.Close()
	release()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := desktop.WaitForShutdown(ctx); err != nil {
		t.Fatalf("native Arrange command did not drain cleanly on shutdown: %v", err)
	}
	if !desktop.closed {
		t.Fatal("desktop remained open after its repository command drained")
	}
	outcome, found := desktop.owner.Outcome(commandID)
	if !found || outcome.Status != commandSucceeded {
		t.Fatalf("shutdown-drained Arrange outcome = %#v, found=%v", outcome, found)
	}
	snapshot := nativeGeometrySnapshot(t, fixture.path)
	if image := nativeImageByID(t, snapshot, fixture.ids["a.png"]); image.Geometry.X == nil || image.Geometry.Y == nil {
		t.Fatalf("accepted Arrange was not persisted before owner shutdown: %#v", image.Geometry)
	}
}

func holdNativeArrangeCommit(t *testing.T, desktop *Desktop) (<-chan struct{}, func()) {
	t.Helper()
	started, release := make(chan struct{}), make(chan struct{})
	startedOnce, releaseOnce := new(sync.Once), new(sync.Once)
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	commit := (&service.ImageService{}).SetGeometryFromDisplayAtRevision
	desktop.arrangeCommit = func(path, revision string, expected, before, after []service.GeometryUpdate) error {
		startedOnce.Do(func() { close(started) })
		<-release
		return commit(path, revision, expected, before, after)
	}
	return started, func() { releaseOnce.Do(func() { close(release) }) }
}

func clickNativeArrangeUntilRunning(t *testing.T, desktop *Desktop, tester *ui.Tester) uint64 {
	t.Helper()
	button, found := tester.AccessByRole(ui.RoleButton, "Arrange")
	if !found || button.Disabled {
		t.Fatalf("Arrange control unavailable before held command: %#v found=%v", button, found)
	}
	if err := tester.Click("Arrange"); err != nil {
		t.Fatalf("start held Arrange command: %v", err)
	}
	tester.Frame()
	id := desktop.arrangeCommandID
	if id == 0 {
		t.Fatal("held Arrange did not receive a repository command ID")
	}
	return id
}

func expectedSize(entries []service.GeometryUpdate, id int64, width bool) *float64 {
	for _, entry := range entries {
		if entry.ImageID == id {
			if width {
				return entry.W
			}
			return entry.H
		}
	}
	return nil
}
