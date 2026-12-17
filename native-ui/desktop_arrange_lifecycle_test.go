package nativeui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	assertUnifiedActionFailure(t, desktop, tester, "Arrange failed", "The layout changed. Review the Canvas and try again.")
	reloaded := findCanvasImage(t, desktop.workspace.Canvas, staleID)
	if !reloaded.Placed || reloaded.CanvasX != interveningX || reloaded.CanvasY != interveningY {
		t.Fatalf("stale write did not reload the current backend canvas: %#v", reloaded)
	}
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("stale Arrange committed a geometry history entry in addition to the injected write")
	}
	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	assertUnifiedActionFailure(t, desktop, tester, "Arrange failed", "The layout changed. Review the Canvas and try again.")
	if err := tester.Click("Dismiss notification"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.revealNotice.Peek().visible() || !strings.HasPrefix(desktop.arrangeStatus, "Arrange failed:") {
		t.Fatal("dismissal did not hide only the alert while preserving the operation result")
	}
	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	desktop.arrangeCommit = nil
	retry := clickNativeArrange(t, desktop, dispatcher, tester)
	retryOutcome, ok := desktop.owner.Outcome(retry)
	if !ok || retryOutcome.Status != commandSucceeded || desktop.arrangeStatus != "Arrange complete." {
		t.Fatalf("Arrange retry did not succeed after the stale reload: outcome=%#v status=%q", retryOutcome, desktop.arrangeStatus)
	}
}

func TestNativeArrangeReloadFailureFencesCanvasAndRecovers(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Arrange Reload Failure", readNativeArrangeGolden(t, "refinement-b.json"), nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	desktop.arrangeReload = func(string) (*service.CanvasData, error) {
		return nil, errors.New("injected Arrange reload failure")
	}
	history := countNativeArrangeHistory(t, fixture.path)
	id := clickNativeArrange(t, desktop, dispatcher, tester)
	outcome, found := desktop.owner.Outcome(id)
	if !found || outcome.Status != commandFailed || outcome.Err == nil || outcome.Arrange == nil || !outcome.Arrange.GeometryCommitted ||
		!outcome.Arrange.ReconciliationRequired || !strings.Contains(outcome.Err.Error(), "injected Arrange reload failure") {
		t.Fatalf("Arrange reload failure = %#v found=%t", outcome, found)
	}
	if !desktop.modeReconciliationRequired || !strings.Contains(desktop.modeStatus, "Mutations are disabled") ||
		!tester.HasText(desktop.modeStatus) || countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatalf("committed Arrange left a stale interactive canvas: gate=%t status=%q history=%d",
			desktop.modeReconciliationRequired, desktop.modeStatus, countNativeArrangeHistory(t, fixture.path))
	}
	if fit, ok := tester.AccessNamed("Fit View"); !ok || !fit.Disabled {
		t.Fatalf("Fit remained enabled while canvas reload was required: %#v found=%t", fit, ok)
	}
	if arrange, ok := tester.AccessNamed("Auto Layout"); ok && !arrange.Disabled {
		t.Fatalf("Arrange remained enabled while canvas reload was required: %#v found=%t", arrange, ok)
	}
	if reload, ok := tester.AccessNamed("Reload canvas"); !ok || reload.Disabled {
		t.Fatalf("canvas recovery control is unavailable: %#v found=%t", reload, ok)
	}

	assertUnifiedActionFailure(t, desktop, tester, "Arrange failed", "The layout was saved, but Canvas couldn’t refresh. Reload Canvas before trying again.")
	desktop.arrangeReload = nil
	if result := clickNativeCanvasReload(t, desktop, dispatcher, tester); result.Status != commandSucceeded || desktop.modeReconciliationRequired {
		t.Fatalf("authoritative canvas recovery = %#v gate=%t", result, desktop.modeReconciliationRequired)
	}
	if desktop.arrangeStatus != "Arrange complete." || desktop.revealNotice.Peek().visible() {
		t.Fatalf("recovered Arrange status = %q, notice=%+v", desktop.arrangeStatus, desktop.revealNotice.Peek())
	}
	desktop.runOnUI(func() {
		desktop.modeReconciliationRequired = true
		desktop.showWorkspaceActionFailureOnUI("Couldn’t copy files", "Try Copy again.")
	})
	tester.Frame()
	if result := clickNativeCanvasReload(t, desktop, dispatcher, tester); result.Status != commandSucceeded {
		t.Fatalf("second Canvas reload failed: %+v", result)
	}
	assertUnifiedActionFailure(t, desktop, tester, "Couldn’t copy files", "Try Copy again.")
	assertNativeArrangePositions(t, fixture, fixture.input, outcome.Arrange.LayoutWidth, outcome.Arrange.GroupSpacing, desktop.workspace.Canvas)
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("recovery changed Arrange history: got=%d want=%d", got, history+1)
	}
}

func TestNativeArrangeUnknownOutcomeRequiresReload(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Arrange Unknown", readNativeArrangeGolden(t, "refinement-b.json"), nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	desktop.arrangeCommit = func(string, string, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate) error {
		panic("fixture lost Arrange confirmation")
	}
	history := countNativeArrangeHistory(t, fixture.path)
	id := clickNativeArrange(t, desktop, dispatcher, tester)
	outcome, found := desktop.owner.Outcome(id)
	if !found || outcome.Status != commandUnknown || !desktop.modeReconciliationRequired {
		t.Fatalf("Arrange with unknown outcome must fence mutations, got %+v", outcome)
	}
	assertUnifiedActionFailure(t, desktop, tester, "Arrange failed",
		"Couldn’t confirm whether the Canvas operation completed. Reload Canvas before trying again.")
	desktop.arrangeCommit = nil
	result := clickNativeCanvasReload(t, desktop, dispatcher, tester)
	if result.Status != commandSucceeded || desktop.modeReconciliationRequired ||
		desktop.revealNotice.Peek().visible() || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatalf("Reload must reconcile without attempting Arrange again, got %+v and notice %+v", result, desktop.revealNotice.Peek())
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

func TestNativeArrangeCommitSurvivesFailedNavigation(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Arrange Failed Navigation", readNativeArrangeGolden(t, "refinement-b.json"), nativeArrangeFixtureOptions{})
	invalidTarget := filepath.Join(t.TempDir(), "not a repository directory")
	if err := os.WriteFile(invalidTarget, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	curves := &canvasCurveRecorder{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800, curves)
	started, release := holdNativeArrangeCommit(t, desktop)
	arrangeID := clickNativeArrangeUntilRunning(t, desktop, tester)
	awaitSignal(t, started, "held Arrange write before failed navigation")
	desktop.openRepositoryForSwitch(invalidTarget)
	desktop.stateMu.Lock()
	navigationID := desktop.activeID
	desktop.stateMu.Unlock()
	if navigationID == 0 || !desktop.loading || desktop.workspace == nil || desktop.workspace.Repository.Path != fixture.path {
		t.Fatalf("failed-navigation fixture did not retain the original workspace while loading: navigation=%d loading=%t workspace=%#v",
			navigationID, desktop.loading, desktop.workspace)
	}
	release()
	awaitCommand(t, desktop.owner, arrangeID)
	awaitCommand(t, desktop.owner, navigationID)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()

	if desktop.loading || desktop.workspace == nil || desktop.workspace.Repository.Path != fixture.path {
		t.Fatalf("failed navigation did not restore the retained workspace: loading=%t workspace=%#v", desktop.loading, desktop.workspace)
	}
	if desktop.revealNotice.Peek().title != "Repository switch failed" || desktop.arrangeStatus != "Arrange complete." ||
		!tester.HasText("Repository switch failed") || tester.HasText("Arrange complete.") {
		t.Fatalf("navigation failure or committed Arrange status was lost: error=%q arrange=%q texts=%q",
			desktop.errorText, desktop.arrangeStatus, tester.Texts())
	}
	outcome, found := desktop.owner.Outcome(arrangeID)
	if !found || outcome.Status != commandSucceeded || outcome.Arrange == nil || outcome.Arrange.Canvas == nil {
		t.Fatalf("Arrange did not commit while navigation was pending: outcome=%#v found=%v", outcome, found)
	}
	assertNativeArrangePositions(t, fixture, fixture.input, outcome.Arrange.LayoutWidth, outcome.Arrange.GroupSpacing, desktop.workspace.Canvas)
	assertNativeRenderedCurves(t, desktop, tester, fixture, curves)
}

func TestNativeArrangeQueuedFailureIsReportedByShutdown(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Arrange Queued Failure", readNativeArrangeGolden(t, "refinement-b.json"), nativeArrangeFixtureOptions{})
	desktop, _, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	started, release := make(chan struct{}), make(chan struct{})
	var startOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			startOnce.Do(func() { close(started); <-release })
		}
		return realExecute(command)
	})
	desktop.changeCamera(service.Viewport{X: 0, Y: 0, Zoom: 1.25})
	awaitSignal(t, started, "held camera command before queued Arrange")
	desktop.arrangeCommit = func(string, string, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate) error {
		return errors.New("injected queued Arrange failure")
	}
	arrangeID := clickNativeArrangeUntilRunning(t, desktop, tester)
	if completion := desktop.owner.completion(arrangeID); completion == nil {
		t.Fatalf("queued Arrange %d has no owner completion", arrangeID)
	}
	desktop.Close()
	releaseOnce.Do(func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := desktop.WaitForShutdown(ctx)
	if err == nil || !strings.Contains(err.Error(), "injected queued Arrange failure") {
		t.Fatalf("shutdown did not report queued Arrange failure: %v", err)
	}
	outcome, found := desktop.owner.Outcome(arrangeID)
	if !found || outcome.Status != commandFailed || outcome.Err == nil || !strings.Contains(outcome.Err.Error(), "injected queued Arrange failure") {
		t.Fatalf("queued Arrange terminal outcome = %#v, found=%v", outcome, found)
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
	desktop.arrangeCommit = func(path, revision string, expected, before, after []service.GeometryUpdate) error {
		startedOnce.Do(func() { close(started) })
		<-release
		return nil
	}
	return started, func() { releaseOnce.Do(func() { close(release) }) }
}

func clickNativeArrangeUntilRunning(t *testing.T, desktop *Desktop, tester *ui.Tester) uint64 {
	t.Helper()
	startNativeAutoArrange(t, desktop, tester)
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
