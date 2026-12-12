package nativeui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestWorkspaceHeaderSwitchesSQLiteRepositoriesWithoutLeakingSelection(t *testing.T) {
	isolateConfigDir(t)
	firstPath := filepath.Join(t.TempDir(), "Shared Project")
	secondPath := filepath.Join(t.TempDir(), "Shared Project")
	first := seedRepositoryWithOneImage(t, firstPath)
	second := seedRepositoryWithOneImage(t, secondPath)

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	firstRecentRow := fmt.Sprintf("%s, %s, 1 image, Opened just now", first.Name, first.Path)
	if err := tester.Click(firstRecentRow); err != nil {
		t.Fatalf("open first repository from Recent: %v; rows=%q", err, tester.Texts())
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || len(desktop.workspace.Assets) != 1 || desktop.workspace.Assets[0].ID != 1 {
		t.Fatalf("first SQLite workspace = %#v", desktop.workspace)
	}
	desktop.switchRecentRepository(first.Path)
	if desktop.loading || desktop.activeID != 0 || desktop.workspace.Repository.Path != first.Path {
		t.Fatalf("switching to the current path was not a no-op: loading=%v active=%d workspace=%q", desktop.loading, desktop.activeID, desktop.workspace.Repository.Path)
	}
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click(assetListItemLabel(1, "portrait.png")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{1}) || desktop.page != canvasPage {
		t.Fatalf("pre-switch state: drawer selection=%v page=%d", desktop.canvasDrawers.assetsSelection, desktop.page)
	}
	desktop.pairingFilter = pairingPaired
	desktop.openCommandPalette()
	desktop.switchRecentRepository(second.Path)
	if desktop.palette.Open || desktop.palette.Query != "" {
		t.Fatalf("repository switch retained palette state: %#v", desktop.palette)
	}
	tester.Frame()
	if _, visible := tester.AccessNamed("Asset pairing"); visible {
		t.Fatal("pairing control remained visible during repository loading")
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != second.Path {
		t.Fatalf("palette reset switch did not load second repository: %#v", desktop.workspace)
	}
	if desktop.pairingFilter != pairingAll {
		t.Fatalf("successful repository switch retained pairing filter %v", desktop.pairingFilter)
	}

	switchFromHeader := func(wantPath string) {
		t.Helper()
		desktop.pairingFilter = pairingPaired
		if err := tester.Click("Switch repository"); err != nil {
			t.Fatalf("open workspace repository switcher: %v", err)
		}
		var target string
		for _, access := range tester.AccessAll() {
			if access.Role == ui.RoleMenuItem && !access.Disabled && strings.Contains(access.Name, "Shared Project") {
				target = access.Name
				break
			}
		}
		if target == "" {
			t.Fatalf("workspace switcher has no alternative; accessibility=%#v", tester.AccessAll())
		}
		if err := tester.Click(target); err != nil {
			t.Fatalf("select repository menu item %q: %v", target, err)
		}
		awaitDesktopLoad(t, desktop, dispatcher)
		tester.Frame()
		if desktop.workspace == nil || desktop.workspace.Repository.Path != wantPath {
			t.Fatalf("active repository = %#v, want path %q", desktop.workspace, wantPath)
		}
		if len(desktop.workspace.Assets) != 1 || desktop.workspace.Assets[0].ID != 1 {
			t.Fatalf("switched SQLite asset IDs = %#v, want the independent fixture's ID 1", desktop.workspace.Assets)
		}
		if desktop.selectedID != 0 || len(desktop.canvasDrawers.assetsSelection) != 0 || desktop.page != canvasPage {
			t.Fatalf("repository switch leaked prior view state: selection=%d page=%d", desktop.selectedID, desktop.page)
		}
		if desktop.pairingFilter != pairingAll {
			t.Fatalf("successful header switch retained pairing filter %v", desktop.pairingFilter)
		}
		identity, _, requested, closed := desktop.preview.current()
		if identity.repository != wantPath || identity.imageID != 0 || requested || closed {
			t.Fatalf("preview owner after switch = identity=%#v requested=%v closed=%v", identity, requested, closed)
		}
	}
	switchFromHeader(first.Path)
	switchFromHeader(second.Path)
}

func TestWorkspaceHeaderSwitchFailureRetainsCurrentWorkspaceAndSelection(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Working Project"))
	sourceID, derivedID := addRelatedImageFixture(t, first.Path, "derived.png")
	badPath := filepath.Join(t.TempDir(), "no longer a repository")
	if err := os.WriteFile(badPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	var logs bytes.Buffer
	previousLogOutput := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousLogOutput) })
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() {
		desktop.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := desktop.WaitForShutdown(ctx); err != nil {
			t.Errorf("drain repository switch fixture: %v", err)
		}
	})
	desktop.openRepository(first.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.recent = append(desktop.recent, repoapp.Repository{ID: "stale-id", Name: "Stale Project", Path: badPath})
	tester := ui.NewTester(desktop.View, float32(1000), float32(520))
	tester.Frame()
	if desktop.page != canvasPage {
		t.Fatalf("Canvas page did not mount before selecting the placed fixture: page=%d texts=%q", desktop.page, tester.Texts())
	}
	sourceLabel := canvasAssetLabel(sourceID, "portrait.png")
	requirePageButton(t, tester, desktop, canvasPage, sourceLabel)
	clickCanvasAsset(t, tester, desktop, sourceID, "portrait.png")
	openSwitchInspector(t, tester, desktop, dispatcher)
	clickSwitchInspectorRelationship(t, tester, "Go to derived asset derived.png")
	desktop.pairingFilter = pairingPaired
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open workspace repository switcher: %v", err)
	}
	if err := tester.Click("Stale Project"); err != nil {
		t.Fatalf("select stale repository entry: %v", err)
	}
	desktop.stateMu.Lock()
	switchID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != first.Path || desktop.selectedID != derivedID || desktop.page != canvasPage {
		t.Fatalf("failed switch replaced current workspace state: workspace=%#v selection=%d page=%d", desktop.workspace, desktop.selectedID, desktop.page)
	}
	if desktop.pairingFilter != pairingPaired {
		t.Fatalf("failed repository switch reset pairing filter to %v", desktop.pairingFilter)
	}
	identity, _, _, _ := desktop.preview.current()
	if identity.repository != first.Path || identity.imageID != derivedID {
		t.Fatalf("failed switch did not restore the current preview identity: %#v", identity)
	}
	if !desktop.canvasDrawers.inspectorVisible {
		t.Fatal("failed switch closed the source Inspector")
	}
	outcome, ok := desktop.owner.Outcome(switchID)
	if !ok || outcome.Err == nil || !strings.Contains(outcome.Err.Error(), badPath) {
		t.Fatalf("switch cause was not retained for native shutdown reporting: outcome=%#v found=%v", outcome, ok)
	}
	category := "other"
	switch {
	case errors.Is(outcome.Err, context.Canceled):
		category = "canceled"
	case errors.Is(outcome.Err, context.DeadlineExceeded):
		category = "deadline"
	case errors.Is(outcome.Err, os.ErrNotExist):
		category = "missing"
	case errors.Is(outcome.Err, os.ErrPermission):
		category = "permission"
	case errors.Is(outcome.Err, os.ErrClosed):
		category = "closed"
	}
	expectedError := "Workspace error: Repository switch failed (" + category + "). The current repository remains open."
	if desktop.errorText != expectedError || strings.Contains(desktop.errorText, badPath) {
		t.Fatalf("switch status = %q, want safe status %q", desktop.errorText, expectedError)
	}
	visibleError := false
	for _, access := range tester.AccessAll() {
		if access.Name == expectedError {
			visibleError = true
			break
		}
	}
	if !visibleError {
		t.Fatalf("exact switch error is not present in accessible UI text: want=%q accessibility=%#v", expectedError, tester.AccessAll())
	}
	if !strings.Contains(logs.String(), "operation=repository_switch category="+category+"\n") || strings.Contains(logs.String(), badPath) || strings.Contains(logs.String(), "open repo at") {
		t.Fatalf("switch failure log is missing its safe category or contains private details: %q", logs.String())
	}
	awaitSwitchInspector(t, tester, desktop, dispatcher)
	clickSwitchInspectorRelationship(t, tester, "Go to source asset portrait.png")
	if desktop.selectedID != sourceID || desktop.page != canvasPage {
		t.Fatalf("retained real relationship action did not select its endpoint on Canvas: selected=%d want=%d", desktop.selectedID, sourceID)
	}
}

func TestMountedRepositorySwitchGatesRealLoadAndRejectsOldRelationshipAction(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Gate Source"))
	second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Gate Destination"))
	sourceID, relatedID := addRelatedImageFixture(t, first.Path, "related.png")
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseGate := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(func() {
		releaseGate()
		closeDesktopAndWait(t, desktop)
	})
	desktop.openRepository(first.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(func() {
		desktop.View()
	}, float32(1000), float32(700))
	tester.Frame()
	if desktop.page != canvasPage {
		t.Fatalf("Canvas page did not mount before selecting the placed fixture: page=%d texts=%q", desktop.page, tester.Texts())
	}
	sourceLabel := canvasAssetLabel(sourceID, "portrait.png")
	requirePageButton(t, tester, desktop, canvasPage, sourceLabel)
	clickCanvasAsset(t, tester, desktop, sourceID, "portrait.png")
	openSwitchInspector(t, tester, desktop, dispatcher)
	clickSwitchInspectorRelationship(t, tester, "Go to derived asset related.png")
	awaitSwitchInspector(t, tester, desktop, dispatcher)
	if desktop.selectedID != relatedID {
		t.Fatalf("mounted relationship navigation selected %d, want destination %d", desktop.selectedID, relatedID)
	}
	edge := desktop.workspace.Canvas.Relationships[0]
	stale := inspectorRelationScope{desktop.workspace, desktop.workspace.Canvas, desktop.paletteContextRevision, relatedID, edge}
	if !desktop.currentInspectorRelationshipOnUI(stale) {
		t.Fatal("loaded destination did not expose the mounted Inspector relationship")
	}
	realExecute := desktop.owner.executor()
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		status, err := realExecute(command)
		if command.kind == navigateCommand && command.navigation.kind == navigationSwitch {
			close(entered)
			<-release
		}
		return status, err
	})
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open mounted repository switcher: %v", err)
	}
	if err := tester.Click(second.Name); err != nil {
		t.Fatalf("select mounted destination repository: %v; texts=%q", err, tester.Texts())
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("destination's real repository load did not reach the gate")
	}
	if !desktop.loading || desktop.workspace == nil || desktop.workspace.Repository.Path != first.Path {
		t.Fatalf("gated switch state: loading=%v workspace=%#v", desktop.loading, desktop.workspace)
	}
	desktop.runOnUI(func() {
		// TODO(mygo 1.0): navigateInspectorRelatedAssetOnUI reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		desktop.navigateInspectorRelatedAssetOnUI(stale, sourceID)
	})
	if desktop.selectedID != relatedID {
		t.Fatalf("old relationship action changed selection while destination load was gated: %d", desktop.selectedID)
	}
	tester.Frame()
	requireDesktopPage(t, desktop, canvasPage)
	if action, present := tester.AccessByRole(ui.RoleButton, "Go to source asset portrait.png"); present && !action.Disabled {
		t.Fatalf("old mounted relationship action remained enabled during repository loading: %#v", action)
	}
	releaseGate()
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != second.Path || desktop.selectedID != 0 || desktop.page != canvasPage {
		t.Fatalf("gated real repository switch did not publish clean destination state: workspace=%#v selection=%d page=%v",
			desktop.workspace, desktop.selectedID, desktop.page)
	}
}

func openSwitchInspector(t *testing.T, tester *ui.Tester, desktop *Desktop, dispatcher *queuedDispatcher) {
	t.Helper()
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	awaitSwitchInspector(t, tester, desktop, dispatcher)
}

func awaitSwitchInspector(t *testing.T, tester *ui.Tester, desktop *Desktop, dispatcher *queuedDispatcher) {
	t.Helper()
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.inspector == nil || desktop.inspector.busy },
		func() { tester.Frame() }, "repository switch Inspector")
}

func clickSwitchInspectorRelationship(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	panel, found := tester.AccessByRole(ui.RoleRegion, "Inspector details")
	if !found {
		t.Fatal("mounted Inspector has no details scroll region")
	}
	row, found := tester.AccessByRole(ui.RoleButton, name)
	if !found || row.Disabled {
		t.Fatalf("mounted Inspector relationship %q is missing or disabled: %+v", name, row)
	}
	if !rectContainedBy(row.Bounds, panel.Bounds) || row.Offscreen {
		tester.Scroll(ui.Point{X: panel.Bounds.X + panel.Bounds.W/2, Y: panel.Bounds.Y + panel.Bounds.H/2}, 0, 840)
		tester.Frame()
		row, found = tester.AccessByRole(ui.RoleButton, name)
		if !found || !rectContainedBy(row.Bounds, panel.Bounds) || row.Offscreen {
			t.Fatalf("bounded scrolling did not reveal relationship %q: row=%+v panel=%+v", name, row, panel)
		}
	}
	if err := tester.Click(name); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
}

func TestWorkspaceHeaderSwitchQueueRejectionRetainsCurrentWorkspaceAndPreview(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Current Project"))
	second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Other Project"))
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseExecutor := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(func() {
		releaseExecutor()
		closeDesktopAndWait(t, desktop)
	})
	desktop.openRepository(first.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.selectAsset(1)
	desktop.page = canvasPage
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			select {
			case <-started:
			default:
				close(started)
				<-release
			}
		}
		return commandSucceeded, nil
	})
	if _, accepted := desktop.owner.Accept(repositoryCommand{kind: setCameraCommand}); !accepted {
		t.Fatal("could not start queue saturation fixture")
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("queue saturation command did not start")
	}
	for i := 0; i < commandQueueLimit; i++ {
		if _, accepted := desktop.owner.Accept(repositoryCommand{kind: placeCommand}); !accepted {
			t.Fatalf("queue rejected saturation command %d of %d", i+1, commandQueueLimit)
		}
	}
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open repository switcher: %v", err)
	}
	if err := tester.Click(second.Name); err != nil {
		t.Fatalf("select alternative after owner shutdown: %v", err)
	}
	releaseExecutor()
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != first.Path || desktop.selectedID != 1 || desktop.page != canvasPage {
		t.Fatalf("rejected switch changed current workspace: workspace=%#v selected=%d page=%d", desktop.workspace, desktop.selectedID, desktop.page)
	}
	identity, _, _, closed := desktop.preview.current()
	if identity.repository != first.Path || identity.imageID != 1 || closed {
		t.Fatalf("rejected switch did not restore current preview: identity=%#v closed=%v", identity, closed)
	}
	if !strings.Contains(desktop.errorText, "Repository switch failed (busy)") || !tester.HasText("Workspace error:") {
		t.Fatalf("queue rejection error not visible: state=%q texts=%q", desktop.errorText, tester.Texts())
	}
}

func TestWorkspaceSwitchRejectsLatePreviewAfterSwitchingBackWithSameAssetID(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "First project"))
	second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Second project"))
	desktop, dispatcher, tester := openPreviewWindowMedia(t, first.Path)
	desktop.lightboxPreview = newDesktopPreviewWithPresentation(desktop, desktop.applyLightboxPreviewOnUI, false)
	preview := desktop.lightboxPreview
	preview.platformState = func() (previewViewKind, bool) { return previewViewLoading, true }
	oldSession := newFakePreviewSession(nil)
	var sessionOpens int
	preview.openSession = func(string) (desktopPreviewSession, error) {
		sessionOpens++
		if sessionOpens == 1 {
			return oldSession, nil
		}
		return newFakePreviewSession(nil), nil
	}
	firstStarted := make(chan service.PreviewRequest, 1)
	secondStarted := make(chan service.PreviewRequest, 1)
	firstCanceled := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	releaseSecond := make(chan struct{})
	var releaseFirstOnce, releaseSecondOnce sync.Once
	releaseFirstGate := func() { releaseFirstOnce.Do(func() { close(releaseFirst) }) }
	releaseSecondGate := func() { releaseSecondOnce.Do(func() { close(releaseSecond) }) }
	t.Cleanup(func() {
		releaseFirstGate()
		releaseSecondGate()
	})
	var calls int
	decisions := make(chan bool, 2)
	preview.afterLookup = func(_ previewIdentity, current bool) { decisions <- current }
	preview.lookup = func(ctx context.Context, _ desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		calls++
		resultColor := color.RGBA{R: 220, A: 255}
		if calls == 1 {
			firstStarted <- request
			<-ctx.Done()
			firstCanceled <- struct{}{}
			<-releaseFirst // deliberately return after this repository has been left and re-entered
		} else {
			secondStarted <- request
			<-releaseSecond
			resultColor = color.RGBA{B: 220, A: 255}
		}
		previewImage := image.NewRGBA(image.Rect(0, 0, 2, 2))
		for i := 0; i < len(previewImage.Pix); i += 4 {
			previewImage.Pix[i], previewImage.Pix[i+1], previewImage.Pix[i+2], previewImage.Pix[i+3] = resultColor.R, resultColor.G, resultColor.B, resultColor.A
		}
		return service.PreviewResult{
			ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo,
			RequestID: request.RequestID, Version: request.Version,
			Outcome: service.PreviewReady, Image: previewImage,
		}, nil
	}
	openFolderPreviewForID(t, desktop, dispatcher, tester, 1)
	var firstRequest service.PreviewRequest
	select {
	case firstRequest = <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the original A preview")
	}
	if firstRequest.ImageID != 1 {
		t.Fatalf("first preview request ID = %d, want fixture ID 1", firstRequest.ImageID)
	}
	// Use the explicit fallback controller without a desktop window host.
	// The shipped picker opens another window; that case has its own test.
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	desktop.switchRecentRepository(second.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	select {
	case <-firstCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("switching repositories did not cancel the in-flight old preview")
	}
	select {
	case <-oldSession.done:
	case <-time.After(2 * time.Second):
		t.Fatal("switching repositories did not retire the old preview session")
	}
	desktop.switchRecentRepository(first.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	openFolderPreviewForID(t, desktop, dispatcher, tester, 1)
	releaseFirstGate()
	var secondRequest service.PreviewRequest
	select {
	case secondRequest = <-secondStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the re-entered A preview")
	}
	if secondRequest.ImageID != firstRequest.ImageID || secondRequest.RequestID == firstRequest.RequestID || secondRequest.Version == firstRequest.Version {
		t.Fatalf("re-entered preview identity = %#v; first request = %#v", secondRequest, firstRequest)
	}
	assertObsoleteRelatedResult(t, decisions)
	if desktop.lightbox.position.id != 1 || desktop.lightbox.bitmap != nil {
		t.Fatal("late preview from the earlier A session painted after returning to the same numeric asset ID")
	}
	releaseSecondGate()
	assertWindowPreviewColor(t, desktop, dispatcher, tester, color.RGBA{B: 220, A: 255})
}

func TestWorkspaceHeaderSelectsLateRepositoryWithoutLeavingSource(t *testing.T) {
	isolateConfigDir(t)
	target := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Oldest target"))
	base := t.TempDir()
	for i := range 26 {
		path := filepath.Join(base, fmt.Sprintf("Repository %02d", i))
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := repoapp.New(nil).Open(path); err != nil {
			t.Fatal(err)
		}
	}
	source := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Source"))
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() {
		desktop.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := desktop.WaitForShutdown(ctx); err != nil {
			t.Errorf("drain recent refresh: %v", err)
		}
	})
	desktop.openRepository(source.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	workspace, generation := desktop.workspace, desktop.generation
	var requested string
	desktop.openRepositoryWindow = func(path string, _ func()) error {
		requested = path
		return nil
	}

	const width, height = 900, 480
	tester := ui.NewTester(desktop.View, float32(width), float32(height))
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open repository picker: %v", err)
	}
	tester.Key(0, ui.KeyEnd)
	row, ok := tester.AccessByRole(ui.RoleMenuItem, target.Name)
	if !ok || !row.Focused || row.Offscreen || row.Bounds.X < 0 || row.Bounds.X+row.Bounds.W > width ||
		row.Bounds.Y < 0 || row.Bounds.Y+row.Bounds.H > height {
		t.Fatalf("End did not expose the late repository inside the picker: %+v found=%t", row, ok)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if requested != target.Path || desktop.workspace != workspace || desktop.generation != generation || desktop.loading {
		t.Fatalf("selecting late repository changed source or dispatched the wrong target: requested=%q", requested)
	}
}

func TestWorkspaceHeaderDisablesRepositorySwitchWhileLoadingOrClosed(t *testing.T) {
	isolateConfigDir(t)
	for _, state := range []struct {
		name    string
		loading bool
		closed  bool
		attach  bool
	}{
		{name: "loading", loading: true, attach: true},
		{name: "closed", closed: true, attach: true},
		{name: "missing owner", attach: false},
	} {
		t.Run(state.name, func(t *testing.T) {
			desktop := NewDesktop(nil)
			if state.attach {
				desktop.attachDispatcher(newQueuedDispatcher())
				t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
			}
			desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{
				ID: "current", Name: "Current", Path: "/repos/current",
			}}
			desktop.recent = []repoapp.Repository{{ID: "other", Name: "Other", Path: "/repos/other"}}
			desktop.loading = state.loading
			if state.closed {
				desktop.Close()
				awaitShutdown(t, desktop.owner, "closed workspace header fixture")
			}
			tester := ui.NewTester(desktop.View, float32(800), float32(500))
			button, ok := tester.AccessByRole(ui.RoleMenuButton, "Switch repository")
			if !ok || !button.Disabled || button.Expanded {
				t.Fatalf("switch control in %s state = %#v, found %v", state.name, button, ok)
			}
		})
	}
}

func seedRepositoryWithOneImage(t *testing.T, path string) repoapp.Repository {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(path, "portrait.png"), color.RGBA{R: 190, G: 90, B: 60, A: 255})
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	images, err := repository.ListImages()
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if len(images) != 1 || images[0].ID != 1 {
		_ = repository.Close()
		t.Fatalf("seeded image rows = %#v, want one row with ID 1", images)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := repoapp.New(nil).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return *opened
}

func awaitDesktopLoad(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher) {
	t.Helper()
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
}
