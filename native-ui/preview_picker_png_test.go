package nativeui

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestNativePickerCopyShowsColdPNG(t *testing.T) {
	report := requireColdPNGEncoder(t)
	prev := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prev })
	isolateConfigDir(t)
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repoPath := repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	const name = "picked-cold-copy.png"
	source := filepath.Join(t.TempDir(), name)
	writeColdFixturePNG(t, source)
	content, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(repoPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	desktop.runOnUI(func() { desktop.mediaPicker = func(string) ([]string, error) { return []string{source}, nil } })
	tester.Frame()

	runPickerMenuAction(t, tester)
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.loading }, nil, "Picker Copy import")
	tester.Frame()
	row := rowForName(desktop.workspace.Assets, name)
	if row.ID == 0 || desktop.page != canvasPage || desktop.selectedID != 0 ||
		!slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{row.ID}) || desktop.paletteRescanRequest != 0 {
		t.Fatalf("Picker Copy did not reveal the new PNG in Assets without changing Canvas selection or Rescan: %+v", row)
	}
	if !desktop.drawerAssetsVisibleOnUI() {
		tester.Key(ui.Cmd, ui.KeyB)
		tester.Frame()
	}
	awaitCanvasPosters(t, desktop, dispatcher, tester, 1, 1)
	assertColdPNGVisible(t, tester, row.ID, name, repoPath, report, false)
	if err := tester.RightClick(assetListItemLabel(row.ID, name)); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Preview"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	assertWindowPreviewColor(t, desktop, dispatcher, tester, color.RGBA{G: 245, A: 255})
	published, err := os.ReadFile(filepath.Join(repoPath, name))
	original, sourceErr := os.ReadFile(source)
	if err != nil || sourceErr != nil || !bytes.Equal(published, content) || !bytes.Equal(original, content) {
		t.Fatalf("preview changed Picker Copy or its original: %v / %v", err, sourceErr)
	}
}
