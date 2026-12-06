package nativeui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/repoconfig"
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
	if !tester.HasText("Non-editable preview. Opening may register images, repair dimensions, or permanently purge trash older than 30 days.") {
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
	if !tester.HasText("Canvas · 1 placed · 0 relationships · camera 1.00×") || !tester.HasText("x 96 · y 72") {
		t.Fatalf("persisted canvas state missing: %q", tester.Texts())
	}
	writeScreenshot(t, "workspace-canvas", tester.Image())
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	if got := imageIDLabel(t, desktop.workspace, "unplaced.png"); got != fmt.Sprint(unplacedID) {
		t.Fatalf("unplaced fixture id = %s, want %d", got, unplacedID)
	}
	clickAssetListItem(t, tester, desktop, unplacedID, "unplaced.png")
	if !tester.HasText("Placement is unavailable in this native preview.") {
		t.Fatalf("missing placement limit: %q", tester.Texts())
	}
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	realExecute := desktop.owner.execute
	cameraStarted := make(chan struct{})
	releaseCamera := make(chan struct{})
	var cameraGate sync.Once
	var releaseGate sync.Once
	t.Cleanup(func() { releaseGate.Do(func() { close(releaseCamera) }) })
	desktop.owner.execute = func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			cameraGate.Do(func() {
				close(cameraStarted)
				<-releaseCamera
			})
		}
		return realExecute(command)
	}
	if err := tester.Click("+"); err != nil {
		t.Fatalf("zoom native canvas: %v", err)
	}
	awaitSignal(t, cameraStarted, "real camera service gate")
	desktop.stateMu.Lock()
	olderCameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	if err := tester.Click("←"); err != nil {
		t.Fatalf("pan native canvas while older save is held: %v", err)
	}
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
	if !tester.HasText("Canvas · 1 placed · 0 relationships · camera 1.20×") || !tester.HasText("Saving camera…") {
		t.Fatalf("immediate mounted camera state missing: %q", tester.Texts())
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("queue Back while camera save is held: %v", err)
	}
	releaseGate.Do(func() { close(releaseCamera) })
	desktop.owner.execute = realExecute
	awaitCommand(t, desktop.owner, olderCameraID)
	awaitCommand(t, desktop.owner, cameraID)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	assertCameraDidNotChangePlacementOrRelationships(t, repoPath, placedID)
	viewport, err := (&service.ImageService{}).GetViewport(repoPath)
	if err != nil || viewport == nil || *viewport != wantViewport || desktop.workspace != nil {
		t.Fatalf("camera save before Back = %#v, %v; workspace=%#v, want saved view %#v", viewport, err, desktop.workspace, wantViewport)
	}
	if err := tester.Click(rowLabel); err != nil {
		t.Fatalf("reopen saved workspace: %v", err)
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Viewport != *viewport || !tester.HasText("Canvas · 1 placed · 0 relationships · camera 1.20×") {
		t.Fatalf("reopened camera does not match persisted view: workspace=%#v texts=%q", desktop.workspace, tester.Texts())
	}
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Show commands"); err != nil {
		t.Fatalf("open command palette from workspace header: %v", err)
	}
	if !tester.HasText("Open Assets") || !tester.HasText("Open Canvas") || !tester.HasText("Recent repositories") {
		t.Fatalf("native palette commands = %q", tester.Texts())
	}
	tester.Type("@portrait")
	tester.Frame()
	if !tester.HasText("Asset search is unavailable in this native window.") || tester.HasText("Loading assets…") {
		t.Fatalf("unsupported asset search state = %q", tester.Texts())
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
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.page != canvasPage || desktop.palette.Open || !tester.Focused("Workspace page") {
		t.Fatalf("keyboard activation did not navigate to canvas: page=%d open=%t", desktop.page, desktop.palette.Open)
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	tester.Type("open assets")
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.page != assetsPage || desktop.palette.Open || !tester.Focused("Workspace page") {
		t.Fatalf("keyboard activation did not navigate to assets: page=%d open=%t", desktop.page, desktop.palette.Open)
	}
	if desktop.page != assetsPage || desktop.palette.Open || !tester.Focused("Workspace page") {
		t.Fatalf("palette navigation page=%d open=%t, want assets and closed", desktop.page, desktop.palette.Open)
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
	if err := tester.Click("Recent repositories"); err != nil {
		t.Fatalf("activate Recent repositories: %v", err)
	}
	if desktop.workspace != nil || !desktop.loading {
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

func assertCameraDidNotChangePlacementOrRelationships(t *testing.T, repositoryPath string, imageID int64) {
	t.Helper()
	repo, err := store.Bootstrap(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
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
			if len(relationships) != 0 {
				t.Fatalf("camera operation changed relationship rows: %#v", relationships)
			}
			return
		}
	}
	t.Fatalf("camera operation changed image placement for %d: %#v", imageID, images)
}

func TestLoadWorkspaceRunsRepositoryMaintenanceWithoutPlacingAssets(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "maintenance fixture")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	seedPath := filepath.Join(repoPath, "seed.png")
	expiredPath := filepath.Join(repoPath, "expired.png")
	newPath := filepath.Join(repoPath, "discovered after bootstrap.png")
	writePNG(t, seedPath, color.RGBA{R: 80, G: 130, B: 190, A: 255})
	writePNG(t, expiredPath, color.RGBA{R: 190, G: 100, B: 70, A: 255})
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 2 {
		t.Fatalf("initial fixture rows = %#v, %v", rows, err)
	}
	var seedID, expiredID int64
	for _, row := range rows {
		switch filepath.Base(row.FilePath) {
		case "seed.png":
			seedID = row.ID
			if row.Width != 0 || row.Height != 0 {
				t.Fatalf("seed fixture dimensions before native load = %d×%d, want missing", row.Width, row.Height)
			}
		case "expired.png":
			expiredID = row.ID
		}
	}
	if seedID == 0 || expiredID == 0 {
		t.Fatalf("fixture ids: seed=%d expired=%d", seedID, expiredID)
	}
	if err := repo.SetCanvasPosition(seedID, 96, 72); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetTrashed(expiredID, true); err != nil {
		t.Fatal(err)
	}
	expiredRow, err := repo.GetImageByID(expiredID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`UPDATE images SET trashed_at = ? WHERE id = ?`, time.Now().Add(-31*24*time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"), expiredID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	writePNG(t, newPath, color.RGBA{R: 30, G: 160, B: 100, A: 255})

	opened, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if !hasRecentRepository(t, opened.Path) {
		t.Fatalf("opening repository did not update recents for %s", opened.Path)
	}
	loaded, err := LoadWorkspace(*opened)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Canvas.Images) != 2 {
		t.Fatalf("canvas images after discovery and purge = %d, want seed and newly discovered asset", len(loaded.Canvas.Images))
	}
	var discovered *service.ImageInfo
	for i := range loaded.Canvas.Images {
		if loaded.Canvas.Images[i].FileName == filepath.Base(newPath) {
			discovered = &loaded.Canvas.Images[i]
		}
	}
	if discovered == nil || discovered.Placed {
		t.Fatalf("newly registered image = %#v, want present and unplaced", discovered)
	}

	checkRepo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	defer checkRepo.Close()
	seed, err := checkRepo.GetImageByID(seedID)
	if err != nil {
		t.Fatal(err)
	}
	if seed.Width != 32 || seed.Height != 24 || !seed.HasCanvasPos || seed.CanvasX != 96 || seed.CanvasY != 72 {
		t.Fatalf("seed row after workspace load = %#v; want repaired dimensions and unchanged placement", seed)
	}
	registered, err := checkRepo.GetImageByID(discovered.ID)
	if err != nil {
		t.Fatal(err)
	}
	if registered.Width != 32 || registered.Height != 24 || registered.HasCanvasPos {
		t.Fatalf("newly discovered row after workspace load = %#v; want dimensions and no placement", registered)
	}
	if _, err := checkRepo.GetImageByID(expiredID); err == nil {
		t.Fatal("expired trashed row was not purged")
	}
	if _, err := os.Stat(expiredRow.FilePath); !os.IsNotExist(err) {
		t.Fatalf("expired trashed file still exists at %s (stat error %v)", expiredRow.FilePath, err)
	}

	newRepoPath := filepath.Join(t.TempDir(), "bootstrap on open")
	if _, err := repoapp.New(nil).Open(newRepoPath); err != nil {
		t.Fatal(err)
	}
	metadata, err := os.Stat(filepath.Join(newRepoPath, ".loom"))
	if err != nil || !metadata.IsDir() {
		t.Fatalf("repository open did not bootstrap .loom metadata: info=%v err=%v", metadata, err)
	}
	if !hasRecentRepository(t, newRepoPath) {
		t.Fatalf("repository open did not add bootstrap fixture to recents")
	}
}

func hasRecentRepository(t *testing.T, path string) bool {
	t.Helper()
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, recent := range cfg.Recent {
		if recent.Path == path {
			return true
		}
	}
	return false
}

func TestDesktopDisplaysRepositoryOpenErrorsWithoutEnteringWorkspace(t *testing.T) {
	isolateConfigDir(t)
	badPath := filepath.Join(t.TempDir(), "not a repository directory")
	if err := os.WriteFile(badPath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 900, 640)
	desktop.openRepository(badPath)
	desktop.stateMu.Lock()
	commandID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, commandID)
	awaitUpdate(t, dispatcher)()
	tester.Frame()
	if desktop.workspace != nil || !strings.Contains(desktop.errorText, "open repo at") {
		t.Fatalf("failed open state: workspace=%#v error=%q", desktop.workspace, desktop.errorText)
	}
	if !tester.HasText("Workspace error:") {
		t.Fatalf("user-visible open error missing: %q", tester.Texts())
	}
}

func TestDesktopShowsAccessibleRecentsAlongsideUnreadableRecentWarning(t *testing.T) {
	isolateConfigDir(t)
	validPath := filepath.Join(t.TempDir(), "accessible recent")
	if err := os.MkdirAll(validPath, 0o755); err != nil {
		t.Fatal(err)
	}
	validRepository, err := repoapp.New(nil).Open(validPath)
	if err != nil {
		t.Fatal(err)
	}
	brokenPath := filepath.Join(t.TempDir(), "unreadable recent")
	if err := os.MkdirAll(brokenPath, 0o755); err != nil {
		t.Fatal(err)
	}
	metadataPath := filepath.Join(brokenPath, ".loom")
	if err := os.WriteFile(metadataPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.TouchRecent(brokenPath); err != nil {
		t.Fatal(err)
	}

	picker := &cancelDirectoryPicker{}
	desktop := NewDesktop(picker)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	if len(desktop.recent) != 1 || desktop.recent[0].Path != validRepository.Path || !strings.Contains(desktop.recentWarning, "repository metadata") {
		t.Fatalf("partial recent state = %#v, warning=%q", desktop.recent, desktop.recentWarning)
	}
	tester := ui.NewTester(desktop.View, 900, 640)
	if !tester.HasText("accessible recent") || !tester.HasText("Recent repositories warning:") {
		t.Fatalf("partial recent warning or accessible row missing: %q", tester.Texts())
	}
	if err := tester.Click("Open Folder"); err != nil {
		t.Fatalf("click Open Folder: %v", err)
	}
	desktop.stateMu.Lock()
	commandID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, commandID)
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	tester.Frame()
	if picker.calls != 1 || desktop.workspace != nil || !tester.HasText("Recent repositories warning:") {
		t.Fatalf("cancel cleared recent warning or entered workspace: calls=%d workspace=%#v texts=%q", picker.calls, desktop.workspace, tester.Texts())
	}
}

type cancelDirectoryPicker struct{ calls int }

func (p *cancelDirectoryPicker) PickDirectory(context.Context, string) (string, error) {
	p.calls++
	return "", nil
}

func writePNG(t *testing.T, path string, fill color.Color) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			img.Set(x, y, fill)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func imageIDLabel(t *testing.T, workspace *WorkspaceData, filename string) string {
	t.Helper()
	for _, asset := range workspace.Assets {
		if asset.FileName == filename {
			return fmt.Sprint(asset.ID)
		}
	}
	t.Fatalf("asset %q not found in %#v", filename, workspace.Assets)
	return ""
}

func placedCount(canvas *service.CanvasData) int {
	count := 0
	for _, image := range canvas.Images {
		if image.Placed {
			count++
		}
	}
	return count
}
