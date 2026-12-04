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

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestDesktopConnectsRecentRepoToSQLiteWorkspaceAndCamera(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "Synthetic Native Workspace")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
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
	tester := ui.NewTester(desktop.View, 1200, 800)
	rowLabel := "Synthetic Native Workspace, " + repoPath + ", 2 images, Opened just now"
	if err := tester.Click(rowLabel); err != nil {
		t.Fatalf("open recent workspace: %v", err)
	}
	if desktop.workspace == nil || len(desktop.workspace.Assets) != 2 || len(desktop.workspace.Canvas.Images) != 2 {
		t.Fatalf("workspace state = %#v", desktop.workspace)
	}
	if err := tester.Click("portrait.png · " + fmt.Sprint(placedID)); err != nil {
		t.Fatalf("select prompt-backed asset: %v", err)
	}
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
	if err := tester.Click("unplaced.png · " + fmt.Sprint(unplacedID)); err != nil {
		t.Fatalf("select unplaced asset: %v", err)
	}
	if err := tester.Click("Add to Canvas"); err != nil {
		t.Fatalf("place real asset: %v", err)
	}
	if placedCount(desktop.workspace.Canvas) != 2 {
		t.Fatalf("placed assets = %d, want 2", placedCount(desktop.workspace.Canvas))
	}
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("+"); err != nil {
		t.Fatalf("zoom native canvas: %v", err)
	}
	viewport, err := (&service.ImageService{}).GetViewport(repoPath)
	if err != nil || viewport == nil || viewport.Zoom <= 1 {
		t.Fatalf("saved canvas viewport = %#v, %v", viewport, err)
	}
	if !tester.HasText("Canvas · 2 placed · 0 relationships · camera 1.20×") {
		t.Fatalf("zoomed canvas state missing: %q", tester.Texts())
	}
}

func TestDesktopDisplaysRepositoryOpenErrorsWithoutEnteringWorkspace(t *testing.T) {
	isolateConfigDir(t)
	badPath := filepath.Join(t.TempDir(), "not a repository directory")
	if err := os.WriteFile(badPath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	tester := ui.NewTester(desktop.View, 900, 640)
	desktop.openRepository(badPath)
	tester.Frame()
	if desktop.workspace != nil || !strings.Contains(desktop.errorText, "open repo at") {
		t.Fatalf("failed open state: workspace=%#v error=%q", desktop.workspace, desktop.errorText)
	}
	if !tester.HasText("Could not load repository:") {
		t.Fatalf("user-visible open error missing: %q", tester.Texts())
	}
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
