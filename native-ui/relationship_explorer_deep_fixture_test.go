package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func newDeepRelationshipJourney(t *testing.T, width, height int) (*Desktop, *queuedDispatcher, *ui.Tester, map[string]int64, int64, int64) {
	t.Helper()
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "Deep relationship explorer")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repoPath, "root.png"), color.RGBA{R: 180, G: 90, B: 60, A: 255})
	for i := 0; i < 21; i++ {
		writePNG(t, filepath.Join(repoPath, fmt.Sprintf("target-%02d.png", i)), color.RGBA{R: uint8(40 + i), G: 100, B: 160, A: 255})
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	ids := make(map[string]int64, len(images))
	for _, image := range images {
		ids[filepath.Base(image.FilePath)] = image.ID
	}
	rootID, deepID := ids["root.png"], ids["target-19.png"]
	if err := repo.SetCanvasPosition(rootID, 80, 80); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	for i := 0; i < 21; i++ {
		if _, err := repo.LinkSource(rootID, ids[fmt.Sprintf("target-%02d.png", i)]); err != nil {
			_ = repo.Close()
			t.Fatal(err)
		}
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	// The missing-file suffix gives the deep relationship's visible text a
	// unique label that does not collide with the Assets list row.
	if err := os.Remove(filepath.Join(repoPath, "target-19.png")); err != nil {
		t.Fatal(err)
	}
	prompt := "A long synthetic prompt for keyboard scrolling coverage. " + strings.Repeat("More text. ", 80)
	if _, err := (&service.PromptService{}).CreateAndAttachPrompt(repoPath, rootID, "Keyboard scroll prompt", prompt, ""); err != nil {
		t.Fatal(err)
	}
	opened, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(width), float32(height))
	if err := tester.Click(filepath.Base(opened.Path)); err != nil {
		t.Fatalf("open real SQLite workspace: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	return desktop, dispatcher, tester, ids, rootID, deepID
}
