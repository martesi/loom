package nativeui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeModeStaleRevisionReloadsAuthoritativeCanvasAndAllowsRetry(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Mode Stale Revision")
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	images := &service.ImageService{}
	changedID := fixture.ids["a.png"]
	injectedX, injectedY := 731.0, -221.0
	desktop.modeCommit = func(path, revision string, expected, before, after []service.GeometryUpdate) error {
		if err := images.SetGeometry(path, []service.GeometryUpdate{{ImageID: changedID, X: &injectedX, Y: &injectedY}}); err != nil {
			return err
		}
		return images.SetGeometryFromDisplayAtRevision(path, revision, expected, before, after)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	id := clickNativeCanvasMode(t, desktop, dispatcher, tester, "edit")
	outcome, found := desktop.owner.Outcome(id)
	if !found || outcome.Status != commandFailed || outcome.Err == nil || !strings.Contains(outcome.Err.Error(), "stale layout revision") {
		t.Fatalf("stale mode outcome = %#v found=%t", outcome, found)
	}
	if _, shown := tester.AccessByRole(ui.RoleAlert, canvasModeErrorPrefix+"Edit"); desktop.workspace.Mode != "view" ||
		!strings.HasPrefix(desktop.modeStatus, "Mode change failed:") || !shown {
		t.Fatalf("stale mode error/state not visible or target was published: mode=%q status=%q texts=%q", desktop.workspace.Mode, desktop.modeStatus, tester.Texts())
	}
	updated := findCanvasImage(t, desktop.workspace.Canvas, changedID)
	if !updated.Placed || updated.CanvasX != injectedX || updated.CanvasY != injectedY {
		t.Fatalf("stale mode did not reload authoritative geometry: %#v", updated)
	}
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("stale mode wrote an extra geometry history step")
	}
	desktop.modeCommit = nil
	retry := clickNativeCanvasMode(t, desktop, dispatcher, tester, "edit")
	if result, ok := desktop.owner.Outcome(retry); !ok || result.Status != commandSucceeded || desktop.workspace.Mode != "edit" {
		t.Fatalf("mode retry after stale reload = %#v found=%t state=%q", result, ok, desktop.workspace.Mode)
	}
}

func TestNativeModeSettingFailureKeepsGeometryAndSettingsAtomicAndRetries(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Mode Partial Setting")
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	settings := &service.SettingsService{}
	desktop.modeSettingsSet = func(path, key, value string) error {
		if key == canvasModeSetting && value == string(workspaceToolbarEdit) {
			return errors.New("injected canvas_mode setting failure")
		}
		return nil
	}
	history := countNativeArrangeHistory(t, fixture.path)
	initial := nativeGeometrySnapshot(t, fixture.path)
	id := clickNativeCanvasMode(t, desktop, dispatcher, tester, "edit")
	outcome, found := desktop.owner.Outcome(id)
	if !found || outcome.Status != commandFailed || outcome.Err == nil || outcome.Mode == nil || outcome.Mode.GeometryCommitted ||
		!strings.Contains(outcome.Err.Error(), "injected canvas_mode setting failure") {
		t.Fatalf("atomic mode outcome = %#v found=%t", outcome, found)
	}
	if _, shown := tester.AccessByRole(ui.RoleAlert, canvasModeErrorPrefix+"Edit"); desktop.workspace.Mode != "view" ||
		!strings.HasPrefix(desktop.modeStatus, "Mode change failed:") || !shown {
		t.Fatalf("partial setting failure published Edit: mode=%q status=%q texts=%q", desktop.workspace.Mode, desktop.modeStatus, tester.Texts())
	}
	if value, err := settings.Get(fixture.path, canvasModeSetting); err != nil || value == "edit" {
		t.Fatalf("failed mode setting became authoritative: value=%q err=%v", value, err)
	}
	if got := nativeGeometrySnapshot(t, fixture.path); !reflect.DeepEqual(got, initial) {
		t.Fatalf("mode setting failure changed geometry: got=%+v want=%+v", got, initial)
	}
	if countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("mode setting failure changed geometry history")
	}
	desktop.modeSettingsSet = nil
	retry := clickNativeCanvasMode(t, desktop, dispatcher, tester, "edit")
	result, ok := desktop.owner.Outcome(retry)
	if !ok || result.Status != commandSucceeded || desktop.workspace.Mode != "edit" {
		t.Fatalf("mode retry after partial commit = %#v found=%t mode=%q", result, ok, desktop.workspace.Mode)
	}
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("successful retry did not commit exactly one geometry history entry")
	}
}

func TestNativeModeReloadFailureDoesNotPublishUnreloadedTargetAndRetryWorks(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Mode Reload Failure")
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	desktop.modeReload = func(string) (*service.CanvasData, string, service.Viewport, bool, error) {
		return nil, "", service.Viewport{}, false, errors.New("injected workspace reload failure")
	}
	history := countNativeArrangeHistory(t, fixture.path)
	id := clickNativeCanvasMode(t, desktop, dispatcher, tester, "edit")
	outcome, found := desktop.owner.Outcome(id)
	if !found || outcome.Status != commandFailed || outcome.Err == nil || !strings.Contains(outcome.Err.Error(), "injected workspace reload failure") {
		t.Fatalf("reload failure outcome = %#v found=%t", outcome, found)
	}
	if desktop.workspace.Mode != "view" || desktop.workspace.Canvas == nil || !desktop.modeReconciliationRequired || !strings.Contains(desktop.modeStatus, "Mutations are disabled") {
		t.Fatalf("failed reload did not fence stale workspace state: workspace=%#v gate=%t status=%q", desktop.workspace, desktop.modeReconciliationRequired, desktop.modeStatus)
	}
	if toggle, ok := tester.AccessByRole(ui.RoleToggleButton, "Edit"); !ok || !toggle.Disabled {
		t.Fatalf("mode mutation remained enabled during reconciliation: %#v found=%t", toggle, ok)
	}
	if card, ok := tester.AccessByRole(ui.RoleButton, "a.png · "+fmt.Sprint(fixture.ids["a.png"])); !ok || !card.Disabled {
		t.Fatalf("stale canvas card remained interactive: %#v found=%t", card, ok)
	}
	if fit, ok := tester.AccessNamed("Fit View"); !ok || !fit.Disabled {
		t.Fatalf("Fit remained enabled during reconciliation: %#v found=%t", fit, ok)
	}
	if value, err := (&service.SettingsService{}).Get(fixture.path, canvasModeSetting); err != nil || value != "edit" {
		t.Fatalf("committed canvas_mode = %q err=%v; want backend Edit despite reload failure", value, err)
	}
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("reload failure rolled back or duplicated committed geometry")
	}
	if result := clickNativeCanvasReload(t, desktop, dispatcher, tester); result.Status != commandFailed || !desktop.modeReconciliationRequired {
		t.Fatalf("failed authoritative reload cleared the mutation gate: result=%#v gate=%t", result, desktop.modeReconciliationRequired)
	}
	if strings.Contains(desktop.modeStatus, "injected workspace reload failure") || !strings.Contains(desktop.modeStatus, "Try Reload canvas again") {
		t.Fatalf("unsafe or unactionable reload status: %q", desktop.modeStatus)
	}
	desktop.modeReload = nil
	if result := clickNativeCanvasReload(t, desktop, dispatcher, tester); result.Status != commandSucceeded || desktop.modeReconciliationRequired || desktop.workspace.Mode != "edit" {
		t.Fatalf("authoritative reload did not restore an interactive Edit workspace: result=%#v gate=%t mode=%q", result, desktop.modeReconciliationRequired, desktop.workspace.Mode)
	}
	if desktop.modeRetry != (modeGeometryRetryState{}) {
		t.Fatalf("authoritative reload to the retry target left stale retry state: %#v", desktop.modeRetry)
	}
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("retry added geometry history for an already committed layout")
	}

	viewHistory := countNativeArrangeHistory(t, fixture.path)
	desktop.modeReload = func(string) (*service.CanvasData, string, service.Viewport, bool, error) {
		return nil, "", service.Viewport{}, false, errors.New("injected View reload failure")
	}
	failedView := clickNativeCanvasMode(t, desktop, dispatcher, tester, "view")
	if result, ok := desktop.owner.Outcome(failedView); !ok || result.Status != commandFailed || desktop.workspace.Mode != "edit" || !desktop.modeReconciliationRequired {
		t.Fatalf("unreloaded View target was published or left interactive: result=%#v found=%t mode=%q gate=%t", result, ok, desktop.workspace.Mode, desktop.modeReconciliationRequired)
	}
	if value, err := (&service.SettingsService{}).Get(fixture.path, canvasModeSetting); err != nil || value != "view" {
		t.Fatalf("backend canvas_mode after committed View/reload failure = %q err=%v", value, err)
	}
	if countNativeArrangeHistory(t, fixture.path) != viewHistory+1 {
		t.Fatal("failed View reload rolled back or duplicated committed geometry")
	}
	desktop.modeReload = nil
	if result := clickNativeCanvasReload(t, desktop, dispatcher, tester); result.Status != commandSucceeded || desktop.modeReconciliationRequired || desktop.workspace.Mode != "view" {
		t.Fatalf("authoritative View reload failed to restore the workspace: result=%#v gate=%t mode=%q", result, desktop.modeReconciliationRequired, desktop.workspace.Mode)
	}
	if countNativeArrangeHistory(t, fixture.path) != viewHistory+1 {
		t.Fatal("View retry added geometry history for an already committed layout")
	}
}

func TestNativeModeEmptyGraphRepeatClickAndRapidSwitchesAreNoOps(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Empty Mode Graph", chronolayout.Input{}, nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 900)
	before := nativeGeometrySnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)
	id := clickNativeCanvasMode(t, desktop, dispatcher, tester, "edit")
	if result, ok := desktop.owner.Outcome(id); !ok || result.Status != commandSucceeded {
		t.Fatalf("empty graph Edit = %#v found=%t", result, ok)
	}
	if countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("empty graph transition created geometry history")
	}
	assertNativeGeometryEqual(t, before, nativeGeometrySnapshot(t, fixture.path))
	desktop.owner.mu.Lock()
	beforeRepeat := desktop.owner.nextID
	desktop.owner.mu.Unlock()
	tester.MoveTo(ui.Point{X: 4, Y: 4})
	tester.Frame()
	edit, _ := tester.AccessByRole(ui.RoleToggleButton, "Edit")
	tester.ClickAt(ui.Point{X: edit.Bounds.X + edit.Bounds.W/2, Y: edit.Bounds.Y + edit.Bounds.H/2})
	tester.Frame()
	desktop.owner.mu.Lock()
	afterRepeat := desktop.owner.nextID
	desktop.owner.mu.Unlock()
	if desktop.modeCommandID != 0 || afterRepeat != beforeRepeat || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("repeating the active mode submitted work or changed history")
	}
	started := startNativeCanvasMode(t, desktop, tester, "view")
	finished := finishNativeCanvasMode(t, desktop, dispatcher, tester, started)
	if finished.Status != commandSucceeded || desktop.workspace.Mode != "view" {
		t.Fatalf("rapid return to View = %#v mode=%q", finished, desktop.workspace.Mode)
	}
	modeStarted, releaseMode := make(chan struct{}), make(chan struct{})
	var startOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseMode) }) })
	desktop.modeSettingsSet = func(path, key, value string) error {
		startOnce.Do(func() { close(modeStarted); <-releaseMode })
		return nil
	}
	second := startNativeCanvasMode(t, desktop, tester, "edit")
	awaitSignal(t, modeStarted, "held empty-graph Edit setting")
	if state, ok := tester.AccessByRole(ui.RoleToggleButton, "View"); !ok || !state.Disabled {
		t.Fatalf("conflicting mode control was not disabled during transition: %#v found=%t", state, ok)
	}
	view, _ := tester.AccessByRole(ui.RoleToggleButton, "View")
	tester.MoveTo(ui.Point{X: 4, Y: 4})
	tester.Frame()
	view, _ = tester.AccessByRole(ui.RoleToggleButton, "View")
	tester.ClickAt(ui.Point{X: view.Bounds.X + view.Bounds.W/2, Y: view.Bounds.Y + view.Bounds.H/2})
	if desktop.modeCommandID != second {
		t.Fatal("rapid conflicting View click replaced the active Edit command")
	}
	releaseOnce.Do(func() { close(releaseMode) })
	finishNativeCanvasMode(t, desktop, dispatcher, tester, second)
	if desktop.workspace.Mode != "edit" || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatalf("rapid switch state/history = %q/%d, want Edit/no geometry history", desktop.workspace.Mode, countNativeArrangeHistory(t, fixture.path))
	}
}

func TestNativeModeFitIntentOrderingPreservesLatestRequest(t *testing.T) {
	t.Run("later Fit waits for target Edit and supersedes center", func(t *testing.T) {
		fixture := seedNativeModeFixture(t, "Native Later Fit")
		desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 900)
		started, release := holdNativeModeCommit(t, desktop)
		modeID := startNativeCanvasMode(t, desktop, tester, "edit")
		awaitSignal(t, started, "held Edit geometry transaction")
		fitButton, found := tester.AccessNamed("Fit View")
		if !found || fitButton.Disabled {
			t.Fatalf("Fit was unavailable while Edit was pending: %#v found=%t", fitButton, found)
		}
		if err := tester.Click("Fit View"); err != nil {
			t.Fatalf("click later Fit: %v", err)
		}
		tester.Frame()
		fitID := desktop.cameraCommandID
		if fitID == 0 || desktop.owner.completion(fitID) == nil {
			t.Fatal("Fit did not enqueue an owned dependent camera command")
		}
		if !nativeCommandDependsOn(desktop.owner, fitID, modeID) {
			t.Fatalf("later Fit command %d does not depend on mode transition %d", fitID, modeID)
		}
		release()
		modeOutcome := finishNativeCanvasMode(t, desktop, dispatcher, tester, modeID)
		awaitCommand(t, desktop.owner, fitID)
		finishNativeCameraUI(t, desktop, dispatcher, tester, fitID)
		if modeOutcome.Status != commandSucceeded || desktop.workspace.Mode != "edit" {
			t.Fatalf("mode before Fit = %#v mode=%q", modeOutcome, desktop.workspace.Mode)
		}
		snapshot := nativeGeometrySnapshot(t, fixture.path)
		host := committedCanvasBounds(t, tester)
		layoutWidth := workspaceCanvasLayoutWidth(desktop.workspace, float64(host.W)/desktop.workspace.Viewport.Zoom)
		boxes, err := displayedModeBoxes(snapshot, "edit", layoutWidth, workspaceCanvasGroupSpacing(desktop.workspace))
		if err != nil {
			t.Fatal(err)
		}
		want, err := fitViewportForBoxes(boxes, float64(host.W), float64(host.H))
		if err != nil {
			t.Fatal(err)
		}
		if desktop.workspace.Viewport != want || mustGetNativeViewport(t, fixture.path) == nil || *mustGetNativeViewport(t, fixture.path) != want {
			t.Fatalf("later Fit did not win from completed Edit boxes: live=%#v persisted=%#v want=%#v", desktop.workspace.Viewport, mustGetNativeViewport(t, fixture.path), want)
		}
	})

	t.Run("earlier Fit is superseded by later Edit center", func(t *testing.T) {
		fixture := seedNativeModeFixture(t, "Native Earlier Fit")
		desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 900)
		cameraStarted, releaseCamera := make(chan struct{}), make(chan struct{})
		var cameraOnce, releaseOnce sync.Once
		t.Cleanup(func() { releaseOnce.Do(func() { close(releaseCamera) }) })
		previousExecutor := desktop.owner.executor()
		defer desktop.owner.setExecutor(previousExecutor)
		realExecute := desktop.executeRepositoryCommand
		desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
			if command.kind == setCameraCommand {
				cameraOnce.Do(func() {
					close(cameraStarted)
					<-releaseCamera
				})
			}
			return realExecute(command)
		})
		if err := tester.Click("Fit View"); err != nil {
			t.Fatalf("click earlier Fit: %v", err)
		}
		tester.Frame()
		fitID := desktop.cameraCommandID
		awaitSignal(t, cameraStarted, "earlier Fit camera write")
		modeID := startNativeCanvasMode(t, desktop, tester, "edit")
		releaseOnce.Do(func() { close(releaseCamera) })
		awaitCommand(t, desktop.owner, fitID)
		modeOutcome := finishNativeCanvasMode(t, desktop, dispatcher, tester, modeID)
		if modeOutcome.Status != commandSucceeded || modeOutcome.Mode == nil || desktop.workspace.Mode != "edit" {
			t.Fatalf("later Edit outcome = %#v mode=%q", modeOutcome, desktop.workspace.Mode)
		}
		if desktop.workspace.Viewport != modeOutcome.Mode.Center || *mustGetNativeViewport(t, fixture.path) != modeOutcome.Mode.Center {
			t.Fatalf("earlier Fit superseded later Edit center: live=%#v persisted=%#v center=%#v", desktop.workspace.Viewport, mustGetNativeViewport(t, fixture.path), modeOutcome.Mode.Center)
		}
	})
}

func TestNativeModeTransitionPreservesFailedNavigationAndFencesSuccessfulNavigation(t *testing.T) {
	t.Run("failed navigation retains completed mode", func(t *testing.T) {
		fixture := seedNativeModeFixture(t, "Native Mode Failed Navigation")
		invalid := filepath.Join(t.TempDir(), "invalid-repository")
		if err := os.WriteFile(invalid, []byte("not a repository"), 0o600); err != nil {
			t.Fatal(err)
		}
		desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
		started, release := holdNativeModeCommit(t, desktop)
		modeID := startNativeCanvasMode(t, desktop, tester, "edit")
		awaitSignal(t, started, "mode commit before failed navigation")
		desktop.openRepositoryForSwitch(invalid)
		desktop.stateMu.Lock()
		navigationID := desktop.activeID
		desktop.stateMu.Unlock()
		if navigationID == 0 || !desktop.loading || desktop.workspace.Repository.Path != fixture.path {
			t.Fatalf("failed-navigation fixture did not retain current workspace: id=%d loading=%t workspace=%#v", navigationID, desktop.loading, desktop.workspace)
		}
		release()
		modeOutcome := finishNativeCanvasMode(t, desktop, dispatcher, tester, modeID)
		awaitCommand(t, desktop.owner, navigationID)
		for attempts := 0; attempts < 5 && desktop.loading; attempts++ {
			awaitUpdate(t, dispatcher)()
			tester.Frame()
		}
		if modeOutcome.Status != commandSucceeded || desktop.loading || desktop.workspace.Mode != "edit" || desktop.workspace.Repository.Path != fixture.path {
			t.Fatalf("failed navigation lost mode result: outcome=%#v loading=%t workspace=%#v", modeOutcome, desktop.loading, desktop.workspace)
		}
		if !strings.Contains(desktop.errorText, "Repository switch failed") || !strings.Contains(desktop.modeStatus, "Edit mode ready") {
			t.Fatalf("failed navigation or mode status missing: navigation=%q mode=%q", desktop.errorText, desktop.modeStatus)
		}
	})

	t.Run("successful navigation discards stale mode result", func(t *testing.T) {
		fixture := seedNativeModeFixture(t, "Native Mode Navigation Source")
		target := seedNativeArrangeFixture(t, "Native Mode Navigation Target", chronolayout.Input{}, nativeArrangeFixtureOptions{})
		desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
		started, release := holdNativeModeCommit(t, desktop)
		modeID := startNativeCanvasMode(t, desktop, tester, "edit")
		awaitSignal(t, started, "mode commit before successful navigation")
		desktop.openRepository(target.path)
		desktop.stateMu.Lock()
		navigationID := desktop.activeID
		desktop.stateMu.Unlock()
		release()
		awaitCommand(t, desktop.owner, modeID)
		awaitCommand(t, desktop.owner, navigationID)
		for attempts := 0; attempts < 6 && (desktop.loading || desktop.modeCommandID != 0); attempts++ {
			awaitUpdate(t, dispatcher)()
			tester.Frame()
		}
		if desktop.loading || desktop.modeCommandID != 0 || desktop.workspace.Repository.Path != target.path || desktop.workspace.Mode != "view" {
			t.Fatalf("stale mode replaced the successfully navigated workspace: modeID=%d loading=%t workspace=%#v", desktop.modeCommandID, desktop.loading, desktop.workspace)
		}
		if desktop.modeStatus != "" || len(desktop.workspace.Canvas.Images) != 0 {
			t.Fatalf("old mode/canvas state leaked into destination: status=%q canvas=%#v", desktop.modeStatus, desktop.workspace.Canvas)
		}
	})
}

func TestNativeModeQueuedFailureDrainsThroughBlockedDispatchOnShutdown(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Mode Queued Shutdown")
	desktop, _, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	dispatchStarted, releaseDispatch := make(chan struct{}), make(chan struct{})
	var dispatchOnce, releaseDispatchOnce sync.Once
	desktop.owner.setDispatcher(func(func()) {
		dispatchOnce.Do(func() { close(dispatchStarted) })
		<-releaseDispatch
	})
	t.Cleanup(func() { releaseDispatchOnce.Do(func() { close(releaseDispatch) }) })
	cameraStarted, releaseCamera := make(chan struct{}), make(chan struct{})
	var cameraOnce, releaseCameraOnce sync.Once
	t.Cleanup(func() { releaseCameraOnce.Do(func() { close(releaseCamera) }) })
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			cameraOnce.Do(func() { close(cameraStarted); <-releaseCamera })
			return realExecute(command)
		}
		if command.kind == canvasModeCommand {
			return commandFailed, errors.New("injected queued mode failure")
		}
		return realExecute(command)
	})
	desktop.changeCamera(service.Viewport{X: 4, Y: 5, Zoom: 1.1})
	awaitSignal(t, cameraStarted, "camera command before queued mode transition")
	modeID := startNativeCanvasMode(t, desktop, tester, "edit")
	desktop.Close()
	releaseCameraOnce.Do(func() { close(releaseCamera) })
	awaitSignal(t, dispatchStarted, "blocked outcome dispatch")
	awaitCommand(t, desktop.owner, modeID)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := desktop.WaitForShutdown(ctx)
	if err == nil || !strings.Contains(err.Error(), "injected queued mode failure") {
		t.Fatalf("shutdown did not report queued mode failure without UI callback delivery: %v", err)
	}
	outcome, found := desktop.owner.Outcome(modeID)
	if !found || outcome.Status != commandFailed || outcome.Err == nil {
		t.Fatalf("queued mode terminal outcome = %#v found=%t", outcome, found)
	}
	releaseDispatchOnce.Do(func() { close(releaseDispatch) })
}

func TestNativeModeRunningFailureDrainsOnShutdown(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Native Mode Running Shutdown")
	desktop, _, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	started, release := make(chan struct{}), make(chan struct{})
	var startOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	desktop.modeCommit = func(string, string, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate) error {
		startOnce.Do(func() { close(started); <-release })
		return errors.New("injected running mode failure")
	}
	modeID := startNativeCanvasMode(t, desktop, tester, "edit")
	awaitSignal(t, started, "running mode transaction")
	desktop.Close()
	releaseOnce.Do(func() { close(release) })
	awaitCommand(t, desktop.owner, modeID)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := desktop.WaitForShutdown(ctx)
	if err == nil || !strings.Contains(err.Error(), "injected running mode failure") {
		t.Fatalf("shutdown did not report running mode failure: %v", err)
	}
}

func seedNativeModeFixture(t *testing.T, name string) nativeArrangeFixture {
	t.Helper()
	return seedNativeArrangeFixture(t, name, chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "a", Width: 110, Height: 70}, {ID: "b", Width: 90, Height: 60},
			{ID: "c", Width: 120, Height: 80}, {ID: "d", Width: 100, Height: 75},
		},
		Edges: []chronolayout.Edge{
			{ID: "ab", Source: "a", Target: "b", PairingOrder: 1},
			{ID: "cd", Source: "c", Target: "d", PairingOrder: 2},
		},
	}, nativeArrangeFixtureOptions{
		orphanIDs:   []string{"loose-placed", "loose-unplaced"},
		unplacedIDs: map[string]bool{"loose-unplaced": true},
	})
}

func holdNativeModeCommit(t *testing.T, desktop *Desktop) (started chan struct{}, release func()) {
	t.Helper()
	started, releaseChannel := make(chan struct{}), make(chan struct{})
	var startOnce, releaseOnce sync.Once
	release = func() { releaseOnce.Do(func() { close(releaseChannel) }) }
	t.Cleanup(release)
	desktop.modeCommit = func(path, revision string, expected, before, after []service.GeometryUpdate) error {
		startOnce.Do(func() { close(started); <-releaseChannel })
		return nil
	}
	return started, release
}

func finishNativeCanvasMode(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, id uint64) commandOutcome {
	t.Helper()
	awaitCommand(t, desktop.owner, id)
	for attempts := 0; attempts < 12; attempts++ {
		waitingCamera := strings.HasPrefix(desktop.cameraStatus, "Saving") || desktop.cameraStatus == "Fitting canvas…"
		if desktop.modeCommandID != id && !waitingCamera {
			break
		}
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	if desktop.modeCommandID == id {
		t.Fatalf("mode command %d was not applied: status=%q", id, desktop.modeStatus)
	}
	outcome, found := desktop.owner.Outcome(id)
	if !found {
		t.Fatalf("mode command %d has no retained outcome", id)
	}
	return outcome
}

func finishNativeCameraUI(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, id uint64) {
	t.Helper()
	for attempts := 0; attempts < 12 && desktop.cameraStatus != "Camera saved."; attempts++ {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	if desktop.cameraStatus != "Camera saved." {
		t.Fatalf("camera command %d did not publish its saved status: %q", id, desktop.cameraStatus)
	}
}

func nativeCommandDependsOn(owner *repositoryCommandOwner, commandID, dependencyID uint64) bool {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	command := owner.byID[commandID]
	return command != nil && command.command.dependsOn == dependencyID
}
