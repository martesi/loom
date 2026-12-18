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
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/repoconfig"
	"loom/internal/service"
	"loom/internal/store"
)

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
	tester := ui.NewTester(desktop.View, float32(900), float32(640))
	desktop.openRepository(badPath)
	desktop.stateMu.Lock()
	commandID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, commandID)
	awaitUpdate(t, dispatcher)()
	tester.Frame()
	if desktop.workspace != nil {
		t.Fatalf("failed open entered a workspace: %#v", desktop.workspace)
	}
	if _, ok := tester.AccessByRole(ui.RoleAlert, "Couldn’t open repository"); !ok ||
		desktop.errorText != "" || tester.HasText(badPath) {
		t.Fatalf("safe launcher notification missing: %q", tester.Texts())
	}
	if err := tester.Click("Dismiss notification"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.revealNotice.Peek().visible() {
		t.Fatal("landing notice was not dismissible")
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
	tester := ui.NewTester(desktop.View, float32(900), float32(640))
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
