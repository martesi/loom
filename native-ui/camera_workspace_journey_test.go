package nativeui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestDesktopConnectsRecentRepoToSQLiteWorkspaceAndPersistsCamera(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "Synthetic Native Workspace")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	repoPath, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repoPath, "portrait.png"), color.RGBA{R: 190, G: 90, B: 60, A: 255})
	writePNG(t, filepath.Join(repoPath, "unplaced.png"), color.RGBA{R: 50, G: 130, B: 190, A: 255})
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	repoPath = repo.Path
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 {
		t.Fatalf("fixture image rows = %d, want 2", len(images))
	}
	var placedID, unplacedID int64
	for _, image := range images {
		if filepath.Base(image.FilePath) == "portrait.png" {
			placedID = image.ID
		} else if filepath.Base(image.FilePath) == "unplaced.png" {
			unplacedID = image.ID
		}
	}
	if placedID == 0 || unplacedID == 0 {
		t.Fatalf("fixture image IDs: placed=%d unplaced=%d", placedID, unplacedID)
	}
	if err := repo.SetCanvasPosition(placedID, 96, 72); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).LinkSource(repoPath, placedID, unplacedID); err != nil {
		t.Fatal(err)
	}
	if _, err := (&service.PromptService{}).CreateAndAttachPrompt(repoPath, placedID, "Fixture prompt", "synthetic prompt", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}

	openRecent := func() (*Desktop, *queuedDispatcher, *ui.Tester) {
		t.Helper()
		d := NewDesktop(nil)
		dispatch := newQueuedDispatcher()
		d.attachDispatcher(dispatch)
		t.Cleanup(func() { closeDesktopAndWait(t, d) })
		uiTester := ui.NewTester(d.View, float32(1200), float32(800))
		rowLabel := "Synthetic Native Workspace, " + repoPath + ", 2 images, Opened just now"
		if err := uiTester.Click(rowLabel); err != nil {
			t.Fatalf("open recent workspace: %v", err)
		}
		awaitDesktopLoad(t, d, dispatch)
		uiTester.Frame()
		return d, dispatch, uiTester
	}
	desktop, dispatcher, tester := openRecent()
	if desktop.workspace == nil || len(desktop.workspace.Assets) != 2 || len(desktop.workspace.Canvas.Images) != 2 {
		t.Fatalf("workspace state = %#v", desktop.workspace)
	}
	assertCanvasGraph := func() {
		t.Helper()
		for id, name := range map[int64]string{placedID: "portrait.png", unplacedID: "unplaced.png"} {
			if _, ok := tester.AccessByRole(ui.RoleButton, canvasAssetLabel(id, name)); !ok {
				t.Fatalf("Canvas card %s not mounted: %q", name, tester.Texts())
			}
		}
		if !tester.HasText("Relationship: portrait.png to unplaced.png") {
			t.Fatalf("SQLite relationship not mounted on Canvas: %q", tester.Texts())
		}
	}
	assertCanvasGraph()
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); !ok || desktop.page != canvasPage {
		t.Fatal("Assets did not open over Canvas")
	}
	clickDrawerPaletteControl(t, tester, assetListItemLabel(placedID, "portrait.png"))
	if !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{placedID}) {
		t.Fatalf("SQLite asset was not selected in the drawer: %v", desktop.canvasDrawers.assetsSelection)
	}
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if field, ok := tester.AccessNamed("Prompt text"); !ok || field.Value != "synthetic prompt" || !tester.HasText("Name: Fixture prompt") {
		t.Fatalf("SQLite prompt missing from Inspector: %q", tester.Texts())
	}
	clickNativeBatchTrashControl(t, tester, "Collapse Inspector shelf")
	clickNativeBatchTrashControl(t, tester, "Collapse Assets shelf")
	assertCanvasGraph()
	if want := (service.Viewport{Zoom: 1}); desktop.workspace.Viewport != want {
		t.Fatalf("camera journey initial viewport = %#v, want %#v", desktop.workspace.Viewport, want)
	}
	realExecute := desktop.owner.executor()
	cameraStarted := make(chan struct{})
	releaseCamera := make(chan struct{})
	var cameraGate sync.Once
	var releaseGate sync.Once
	t.Cleanup(func() { releaseGate.Do(func() { close(releaseCamera) }) })
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			cameraGate.Do(func() {
				close(cameraStarted)
				<-releaseCamera
			})
		}
		return realExecute(command)
	})
	tester.Key(ui.Cmd, ui.KeyEqual)
	tester.Frame()
	awaitSignal(t, cameraStarted, "real camera service gate")
	desktop.stateMu.Lock()
	olderCameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	wantZoomedViewport := service.Viewport{X: 0, Y: 0, Zoom: 1.2}
	if desktop.workspace.Viewport != wantZoomedViewport {
		t.Fatalf("zoom input did not preserve the stored translation: got=%#v want=%#v",
			desktop.workspace.Viewport, wantZoomedViewport)
	}
	canvas := committedCanvasBounds(t, tester)
	x, y := canvas.X+canvas.W/2, canvas.Y+canvas.H/2
	tester.PressButton(ui.Point{X: x, Y: y}, 2, 1)
	tester.MoveTo(ui.Point{X: x + 120, Y: y})
	tester.ReleaseButton(ui.Point{X: x + 120, Y: y}, 2)
	tester.Frame()
	if desktop.workspace.Viewport.Zoom <= 1 {
		t.Fatalf("in-memory camera did not zoom: %#v", desktop.workspace.Viewport)
	}
	desktop.stateMu.Lock()
	cameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	if cameraID == olderCameraID {
		t.Fatal("new camera input did not accept a newer save")
	}
	wantViewport := service.Viewport{X: 120, Y: 0, Zoom: 1.2}
	if desktop.workspace.Viewport != wantViewport {
		t.Fatalf("newest accepted camera input was not applied immediately: %#v", desktop.workspace.Viewport)
	}
	latestCamera := desktop.owner.CurrentCameraOutcome()
	if latestCamera.ID != cameraID || latestCamera.Camera != wantViewport || !cameraTestPathsSameFile(repoPath, latestCamera.TargetPath) {
		t.Fatalf("owner did not retain the newest accepted full camera input (%s): got=%#v want id=%d camera=%#v",
			cameraTestPathDetails(repoPath, latestCamera.TargetPath), latestCamera, cameraID, wantViewport)
	}
	assertCanvasGraph()
	desktop.Close()
	releaseGate.Do(func() { close(releaseCamera) })
	if err := desktop.WaitForShutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertCameraDidNotChangePlacementOrRelationships(t, repoPath, placedID, unplacedID)
	viewport, err := (&service.ImageService{}).GetViewport(repoPath)
	if err != nil || viewport == nil || *viewport != wantViewport {
		t.Fatalf("camera save before Close = %#v, %v; want saved view %#v", viewport, err, wantViewport)
	}
	desktop, dispatcher, tester = openRecent()
	if desktop.workspace == nil || desktop.workspace.Viewport != *viewport {
		t.Fatalf("reopened camera does not match persisted view: workspace=%#v texts=%q", desktop.workspace, tester.Texts())
	}
	assertCanvasGraph()
	if err := tester.Click("Show commands"); err != nil {
		t.Fatalf("open command palette from workspace header: %v", err)
	}
	for _, unsupported := range []string{"Open Canvas", "Recent repositories"} {
		if _, found := tester.AccessByRole(ui.RoleListItem, unsupported); found {
			t.Fatalf("reference does not offer %q", unsupported)
		}
	}
	tester.Type("@portrait")
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	if !tester.HasText("portrait.png") || tester.HasText("Asset search is unavailable in this native window.") {
		t.Fatalf("repository asset search did not return the SQLite-backed portrait: %q", tester.Texts())
	}
	stateQuery := desktop.palette.Query
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if !desktop.palette.Open || desktop.palette.Query != stateQuery {
		t.Fatalf("Mod+K changed header-opened palette: open=%t query=%q", desktop.palette.Open, desktop.palette.Query)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.palette.Open || !tester.Focused("Show commands") {
		t.Fatalf("Escape after Mod+K did not dismiss and restore header focus: open=%t texts=%q", desktop.palette.Open, tester.Texts())
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if !tester.HasText("Command palette") {
		t.Fatal("Mod+K did not reopen the palette")
	}
	stateQuery = desktop.palette.Query
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if !desktop.palette.Open || desktop.palette.Query != stateQuery {
		t.Fatalf("repeated Mod+K changed an open palette: open=%t query=%q", desktop.palette.Open, desktop.palette.Query)
	}
	tester.Type("open assets")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); !ok || desktop.page != canvasPage || desktop.palette.Open {
		t.Fatalf("keyboard activation did not open Assets beside Canvas: page=%d open=%t", desktop.page, desktop.palette.Open)
	}
	if err := tester.Click("Collapse Assets shelf"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	assertCanvasGraph()
	if err := tester.Click("Show commands"); err != nil {
		t.Fatalf("reopen palette after page transition: %v", err)
	}
	tester.ClickAt(ui.Point{X: 4, Y: 4})
	tester.Frame()
	if desktop.palette.Open || !tester.Focused("Show commands") {
		t.Fatalf("outside click did not dismiss and restore header focus: open=%t", desktop.palette.Open)
	}
	openPaletteCommand(t, tester, "switch repository")
	if !desktop.repoSwitcherOpen || desktop.workspace == nil || desktop.page != canvasPage {
		t.Fatal("Switch repository did not retain the current Canvas")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.repoSwitcherOpen || !tester.Focused("Repository actions") {
		t.Fatal("Escape did not restore focus to the picker trigger")
	}

}

func assertCameraDidNotChangePlacementOrRelationships(t *testing.T, repositoryPath string, imageID, relatedID int64) {
	t.Helper()
	repo, err := store.Bootstrap(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	repositoryPath = repo.Path
	defer func() {
		if err := repo.Close(); err != nil {
			t.Error(err)
		}
	}()
	images, err := repo.ListImages()
	if err != nil {
		t.Fatal(err)
	}
	for _, image := range images {
		if image.ID == imageID && image.HasCanvasPos && image.CanvasX == 96 && image.CanvasY == 72 {
			relationships, err := (&service.ImageService{}).RelationshipsForImage(repositoryPath, imageID)
			if err != nil {
				t.Fatal(err)
			}
			if len(relationships) != 1 || relationships[0].SourceImageID != imageID || relationships[0].DerivedImageID != relatedID {
				t.Fatalf("camera operation changed relationship rows: %#v", relationships)
			}
			return
		}
	}
	t.Fatalf("camera operation changed image placement for %d: %#v", imageID, images)
}
