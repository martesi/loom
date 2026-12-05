package nativeui

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/repoconfig"
)

func TestLandingEmptyStateActionsAndText(t *testing.T) {
	var opened, created int
	actions := LandingActions{
		OpenFolder: func() { opened++ },
		CreateRepo: func() { created++ },
	}
	tester := ui.NewTester(Landing(nil, actions), 1200, 800)
	assertFound(t, tester, "Welcome to Loom")
	assertFound(t, tester, "Non-editable preview. Opening a repository updates its recent entry and may bootstrap metadata, register discovered images, repair dimensions, and permanently purge trash older than 30 days.")
	assertFound(t, tester, "Assets — browse every file, including unplaced images.")
	assertFound(t, tester, "Open Folder")
	assertFound(t, tester, "Create New Repo")
	assertRenderedText(t, tester.Image(), mustFind(t, tester, "Welcome to Loom"))
	writeScreenshot(t, "empty", tester.Image())
	openBounds := mustFind(t, tester, "Open Folder")
	assertContained(t, tester, "Open Folder", 1200, 800)
	assertRenderedText(t, tester.Image(), openBounds)
	beforeHover := append([]byte(nil), tester.Image().Pix...)
	tester.Move(openBounds.X+openBounds.W/2, openBounds.Y+openBounds.H/2)
	tester.Advance(500 * time.Millisecond)
	if bytes.Equal(beforeHover, tester.Image().Pix) {
		t.Fatal("moving over Open Folder did not change the rendered hover state")
	}
	writeScreenshot(t, "empty-open-folder-hover", tester.Image())
	tester.SetDark(true)
	tester.Frame()
	assertFound(t, tester, "Welcome to Loom")
	writeScreenshot(t, "empty-dark", tester.Image())

	if err := tester.Click("Open Folder"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Create New Repo"); err != nil {
		t.Fatal(err)
	}
	if opened != 1 || created != 1 {
		t.Fatalf("actions called: open=%d create=%d, want one each", opened, created)
	}

	keyboardTester := ui.NewTester(Landing(nil, actions), 360, 640)
	keyboardTester.Key(0, ui.KeyTab)
	if !keyboardTester.Focused("Open Folder") {
		t.Fatal("Tab did not focus the Open Folder button")
	}
	keyboardTester.Key(0, ui.KeyEnter)
	if opened != 2 {
		t.Fatalf("Enter activation calls = %d, want 2 after pointer and keyboard activation", opened)
	}
	assertContained(t, keyboardTester, "Welcome to Loom", 360, 640)
	assertContained(t, keyboardTester, "Create New Repo", 360, 640)
	warning := "Non-editable preview. Opening a repository updates its recent entry and may bootstrap metadata, register discovered images, repair dimensions, and permanently purge trash older than 30 days."
	assertContained(t, keyboardTester, warning, 360, 640)
	assertRenderedText(t, keyboardTester.Image(), mustFind(t, keyboardTester, warning))
	writeScreenshot(t, "empty-narrow", keyboardTester.Image())
}

func TestLandingRecentStateUsesRepositoryServiceRecords(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "Synthetic Loom Repo")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	repoPath, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	repos, err := repoapp.New(nil).ListRecent()
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].ID != repoPath || repos[0].Name != "Synthetic Loom Repo" || repository.Path != repoPath {
		t.Fatalf("ListRecent() = %#v", repos)
	}

	var selected string
	var opened *repoapp.Repository
	tester := ui.NewTester(Landing(repos, LandingActions{
		SelectRepo: func(path string) {
			selected = path
			var err error
			opened, err = repoapp.New(nil).Open(path)
			if err != nil {
				t.Errorf("OpenRecent(%q): %v", path, err)
			}
		},
	}), 1200, 800)
	assertFound(t, tester, "RECENT")
	if !tester.HasText("Synthetic Loom Repo") || !tester.HasText(repoPath) {
		t.Fatalf("recent repository text missing: %q", tester.Texts())
	}
	writeScreenshot(t, "recent", tester.Image())

	if err := tester.Click("Synthetic Loom Repo, " + repoPath + ", 0 images, Opened just now"); err != nil {
		t.Fatalf("click recent repository: %v", err)
	}
	if selected != repoPath {
		t.Fatalf("selected path = %q, want %q", selected, repoPath)
	}
	if opened == nil || opened.Path != repoPath || opened.Name != "Synthetic Loom Repo" {
		t.Fatalf("Open result = %#v", opened)
	}
	updated, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Recent) == 0 || updated.Recent[0].Path != repoPath {
		t.Fatalf("OpenRecent did not persist repo at front of recents: %#v", updated.Recent)
	}
}

func TestLandingRecentOpenReportsServiceFailure(t *testing.T) {
	isolateConfigDir(t)
	invalidPath := filepath.Join(t.TempDir(), "invalid repo")
	if err := os.WriteFile(invalidPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	var openErr error
	tester := ui.NewTester(Landing([]repoapp.Repository{{
		ID: invalidPath, Name: "Invalid Repo", Path: invalidPath,
	}}, LandingActions{
		SelectRepo: func(path string) {
			_, openErr = repoapp.New(nil).Open(path)
		},
	}), 800, 600)
	if err := tester.Click("Invalid Repo, " + invalidPath + ", 0 images, "); err != nil {
		t.Fatalf("click invalid repository: %v", err)
	}
	if openErr == nil || !strings.Contains(openErr.Error(), "open repo at") {
		t.Fatalf("OpenRecent error = %v, want contextual service failure", openErr)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 0 {
		t.Fatalf("failed OpenRecent changed recent list: %#v", cfg.Recent)
	}
}

func TestLandingLongRepositoryDetailsFitNarrowWindow(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), strings.Repeat("parent-", 10), "child", strings.Repeat("repo-", 18))
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	repoPath, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	repos, err := repoapp.New(nil).ListRecent()
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(Landing(repos, LandingActions{}), 360, 640)
	assertContained(t, tester, repoPath, 360, 640)
	assertContained(t, tester, repos[0].Name, 360, 640)
	assertRenderedText(t, tester.Image(), mustFind(t, tester, repos[0].Name))
	writeScreenshot(t, "recent-narrow-long-path", tester.Image())
}

func assertFound(t *testing.T, tester *ui.Tester, text string) {
	t.Helper()
	if _, ok := tester.Find(text); !ok {
		t.Fatalf("tester could not find %q", text)
	}
}

func mustFind(t *testing.T, tester *ui.Tester, text string) ui.Rect {
	t.Helper()
	rect, ok := tester.Find(text)
	if !ok {
		t.Fatalf("tester could not find %q", text)
	}
	return rect
}

func assertContained(t *testing.T, tester *ui.Tester, text string, width, height int) {
	t.Helper()
	rect := mustFind(t, tester, text)
	if rect.W <= 0 || rect.H <= 0 || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > float32(width) || rect.Y+rect.H > float32(height) {
		t.Fatalf("%q bounds %#v exceed %dx%d viewport", text, rect, width, height)
	}
}

func assertRenderedText(t *testing.T, img *image.RGBA, rect ui.Rect) {
	t.Helper()
	left, top := max(0, int(rect.X)), max(0, int(rect.Y))
	right, bottom := min(img.Bounds().Dx(), int(rect.X+rect.W)), min(img.Bounds().Dy(), int(rect.Y+rect.H))
	background := img.RGBAAt(left, top)
	changed := 0
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			if img.RGBAAt(x, y) != background {
				changed++
			}
		}
	}
	if changed < 5 {
		t.Fatalf("text bounds %#v contain only %d non-background pixels", rect, changed)
	}
}

func writeScreenshot(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	if img.Bounds().Empty() {
		t.Fatal("tester returned an empty image")
	}
	path := filepath.Join("..", ".cache", "native-landing", name+".png")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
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

func isolateConfigDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("HOME", dir)
}
