package nativeui

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
	"loom/internal/service"
	"loom/internal/store"
)

func TestLandingEmptyStateActionsAndText(t *testing.T) {
	var opened, created int
	actions := LandingActions{
		OpenFolder: func() { opened++ },
		CreateRepo: func() { created++ },
	}
	tester := ui.NewTester(Landing(nil, actions), 1200, 800)
	assertFound(t, tester, "Welcome to Loom")
	assertFound(t, tester, "Assets — browse every file, including unplaced images.")
	assertFound(t, tester, "Open Folder")
	assertFound(t, tester, "Create New Repo")
	writeScreenshot(t, "empty", tester.Image())
	openBounds, ok := tester.Find("Open Folder")
	if !ok || openBounds.W <= 0 || openBounds.H <= 0 || openBounds.X < 0 || openBounds.Y < 0 {
		t.Fatalf("Open Folder bounds = %#v, found=%v", openBounds, ok)
	}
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
}

func TestLandingRecentStateUsesRepositoryServiceRecords(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repoPath := filepath.Join(t.TempDir(), "Synthetic Loom Repo")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.TouchRecent(repoPath); err != nil {
		t.Fatal(err)
	}

	repos, err := (&service.RepoService{}).ListRecentRepos()
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].ID != repoPath || repos[0].Name != "Synthetic Loom Repo" {
		t.Fatalf("ListRecentRepos() = %#v", repos)
	}

	var selected string
	tester := ui.NewTester(Landing(repos, LandingActions{
		SelectRepo: func(path string) { selected = path },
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
}

func assertFound(t *testing.T, tester *ui.Tester, text string) {
	t.Helper()
	if _, ok := tester.Find(text); !ok {
		t.Fatalf("tester could not find %q", text)
	}
}

func writeScreenshot(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	if img.Bounds().Empty() {
		t.Fatal("tester returned an empty image")
	}
	path := filepath.Join("..", "..", ".cache", "native-landing", name+".png")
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
