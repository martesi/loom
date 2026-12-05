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

func TestRelationshipExplorerKeyboardScrollAndActivateDeepEndpoint(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "Keyboard relationship explorer")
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
		name := fmt.Sprintf("target-%02d.png", i)
		if _, err := repo.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id, pairing_order) VALUES (?, ?, ?)`, rootID, ids[name], i); err != nil {
			_ = repo.Close()
			t.Fatal(err)
		}
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := (&service.PromptService{}).CreateAndAttachPrompt(repoPath, rootID, "Keyboard scroll prompt", "A long synthetic prompt for keyboard scrolling coverage. "+strings.Repeat("More text. ", 80), ""); err != nil {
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
	tester := ui.NewTester(desktop.View, 1400, 900)
	if err := tester.Click(filepath.Base(opened.Path)); err != nil {
		t.Fatalf("open real SQLite workspace: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click(fmt.Sprintf("root.png · %d", rootID)); err != nil {
		t.Fatalf("select placed root on Canvas: %v; texts=%q", err, tester.Texts())
	}
	if err := tester.Click("Assets"); err != nil {
		t.Fatalf("open Assets details: %v; texts=%q", err, tester.Texts())
	}
	deepAction := fmt.Sprintf("target-19.png · %d", deepID)
	before, found := tester.Find(deepAction)
	if !found || before.W <= 0 || before.H <= 0 || before.Y+before.H <= 900 {
		t.Fatalf("deep relationship control was not initially below the viewport: bounds=%#v found=%v", before, found)
	}
	// Focus a child relationship action first. PageDown must then scroll its
	// actual parent surface through the focus chain, not through pointer hover.
	firstAction := fmt.Sprintf("target-00.png · %d", ids["target-00.png"])
	focusedFirst := false
	for i := 0; i < 100; i++ {
		tester.Key(0, ui.KeyTab)
		if tester.Focused(firstAction) {
			focusedFirst = true
			break
		}
	}
	if !focusedFirst {
		t.Fatalf("Tab did not focus the first relationship action: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyPageDown)
	tester.Frame()
	after, found := tester.Find(deepAction)
	if !found || after.W <= 0 || after.H <= 0 || after.Y == before.Y || after.Y < 0 || after.Y+after.H > 900 || after.X < 0 || after.X+after.W > 1400 {
		t.Fatalf("keyboard scrolling did not move the deep control into view: before=%#v after=%#v found=%v", before, after, found)
	}
	focused := false
	for i := 0; i < 100; i++ {
		tester.Key(0, ui.KeyTab)
		if tester.Focused(deepAction) {
			focused = true
			break
		}
	}
	if !focused {
		t.Fatalf("Tab did not reach the deep relationship action; bounds=%#v", after)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != deepID || desktop.page != assetsPage {
		t.Fatalf("keyboard activation selected %d on page %v, want endpoint %d on Assets", desktop.selectedID, desktop.page, deepID)
	}
}
