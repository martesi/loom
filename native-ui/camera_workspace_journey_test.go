package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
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

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	rowLabel := "Synthetic Native Workspace, " + repoPath + ", 2 images, Opened just now"
	if err := tester.Click(rowLabel); err != nil {
		t.Fatalf("open recent workspace: %v", err)
	}
	desktop.stateMu.Lock()
	commandID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, commandID)
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	tester.Frame()
	if desktop.workspace == nil || len(desktop.workspace.Assets) != 2 || len(desktop.workspace.Canvas.Images) != 2 {
		t.Fatalf("workspace state = %#v", desktop.workspace)
	}
	if !tester.HasText("Opening may register images, repair dimensions, or permanently purge trash older than 30 days.") {
		t.Fatalf("missing workspace side-effect disclosure: %q", tester.Texts())
	}
	clickAssetListItem(t, tester, desktop, placedID, "portrait.png")
	if !tester.HasText("portrait.png") || !tester.HasText("unplaced.png") || !tester.HasText("synthetic prompt") {
		t.Fatalf("asset data missing from workspace: %q", tester.Texts())
	}

	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("Canvas · 2 visible · 1 relationships · camera 1.00×") {
		t.Fatalf("persisted canvas state missing: %q", tester.Texts())
	}
	writeScreenshot(t, "workspace-canvas", tester.Image())
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if got := imageIDLabel(t, desktop.workspace, "unplaced.png"); got != fmt.Sprint(unplacedID) {
		t.Fatalf("unplaced fixture id = %s, want %d", got, unplacedID)
	}
	clickAssetListItem(t, tester, desktop, unplacedID, "unplaced.png")
	tester.Frame()
	if !tester.HasText("Placement is unavailable in this native preview.") {
		t.Fatalf("missing placement limit: %q", tester.Texts())
	}
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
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
	if err := tester.Click("+"); err != nil {
		t.Fatalf("zoom native canvas: %v", err)
	}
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
	if err := tester.Click("←"); err != nil {
		t.Fatalf("pan native canvas while older save is held: %v", err)
	}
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
	if !tester.HasText("Canvas · 2 visible · 1 relationships · camera 1.20×") || !tester.HasText("Saving camera…") {
		t.Fatalf("immediate mounted camera state missing: %q", tester.Texts())
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("queue Back while camera save is held: %v", err)
	}
	releaseGate.Do(func() { close(releaseCamera) })
	awaitCommand(t, desktop.owner, olderCameraID)
	awaitCommand(t, desktop.owner, cameraID)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	assertCameraDidNotChangePlacementOrRelationships(t, repoPath, placedID, unplacedID)
	viewport, err := (&service.ImageService{}).GetViewport(repoPath)
	if err != nil || viewport == nil || *viewport != wantViewport {
		t.Fatalf("camera save before Back = %#v, %v; workspace=%#v, want saved view %#v", viewport, err, desktop.workspace, wantViewport)
	}
	if desktop.loading || desktop.workspace != nil || !tester.HasText(rowLabel) {
		t.Fatalf("Back did not finish on the recent-repositories page: loading=%t workspace=%#v texts=%q",
			desktop.loading, desktop.workspace, tester.Texts())
	}
	if err := tester.Click(rowLabel); err != nil {
		t.Fatalf("reopen saved workspace: %v", err)
	}
	tester.Frame()
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Viewport != *viewport || !tester.HasText("Canvas · 2 visible · 1 relationships · camera 1.20×") {
		t.Fatalf("reopened camera does not match persisted view: workspace=%#v texts=%q", desktop.workspace, tester.Texts())
	}
	if err := tester.Click("Show commands"); err != nil {
		t.Fatalf("open command palette from workspace header: %v", err)
	}
	if !tester.HasText("Open Assets") || !tester.HasText("Open Canvas") || !tester.HasText("Recent repositories") {
		t.Fatalf("native palette commands = %q", tester.Texts())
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
	tester.Type("open canvas")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.page != canvasPage || desktop.palette.Open || !tester.Focused("Workspace page") {
		t.Fatalf("keyboard activation did not navigate to canvas: page=%d open=%t", desktop.page, desktop.palette.Open)
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	tester.Type("open assets")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); !ok || desktop.page != canvasPage || desktop.palette.Open {
		t.Fatalf("keyboard activation did not open Assets beside Canvas: page=%d open=%t", desktop.page, desktop.palette.Open)
	}
	if err := tester.Click("Close Assets"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.page != assetsPage {
		t.Fatal("dedicated Assets navigation did not leave Canvas")
	}
	if err := tester.Click("Show commands"); err != nil {
		t.Fatalf("reopen palette after page transition: %v", err)
	}
	tester.ClickAt(4, 4)
	tester.Frame()
	if desktop.palette.Open || !tester.Focused("Show commands") {
		t.Fatalf("outside click did not dismiss and restore header focus: open=%t", desktop.palette.Open)
	}
	if err := tester.Click("Show commands"); err != nil {
		t.Fatalf("reopen palette after outside dismissal: %v", err)
	}
	// The empty-query palette scrolls as additional commands become available.
	// Use the pointer to bring the actual command into view before clicking it.
	paletteViewport := mustFind(t, tester, "Palette result viewport")
	recent := mustFind(t, tester, "Recent repositories")
	if recent.W <= 0 || recent.H <= 0 || recent.Y < paletteViewport.Y || recent.Y+recent.H > paletteViewport.Y+paletteViewport.H {
		delta := (recent.Y + recent.H/2) - (paletteViewport.Y + paletteViewport.H/2)
		tester.Scroll(paletteViewport.X+paletteViewport.W/2, paletteViewport.Y+paletteViewport.H/2, 0, delta)
		tester.Frame()
		recent = mustFind(t, tester, "Recent repositories")
		if recent.W <= 0 || recent.H <= 0 || recent.Y < paletteViewport.Y || recent.Y+recent.H > paletteViewport.Y+paletteViewport.H {
			t.Fatalf("Recent repositories did not scroll into view: command=%+v paletteViewport=%+v", recent, paletteViewport)
		}
	}
	if err := tester.Click("Recent repositories"); err != nil {
		t.Fatalf("activate Recent repositories: %v", err)
	}
	if desktop.workspace == nil || !desktop.loading {
		t.Fatalf("Recent repositories did not use desktop navigation: workspace=%#v loading=%t", desktop.workspace, desktop.loading)
	}
	recentCommandID := desktop.activeID
	awaitCommand(t, desktop.owner, recentCommandID)
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	tester.Frame()
	if desktop.workspace != nil || !tester.HasText("RECENT") || !tester.Focused("Recent repositories") {
		t.Fatalf("Recent repositories route did not return focus to landing: workspace=%#v focused=%t text=%q", desktop.workspace, tester.Focused("Recent repositories"), tester.Texts())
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
