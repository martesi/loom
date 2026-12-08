package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestNativePickerCopyShowsColdPNG(t *testing.T) {
	report := requireColdPNGEncoder(t)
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
	tester := ui.NewTester(desktop.View, 1200, 800)
	desktop.runOnUI(func() { desktop.mediaPicker = func(string) ([]string, error) { return []string{source}, nil } })
	tester.Frame()

	runPickerPaletteAction(tester)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	row := rowForName(desktop.workspace.Assets, name)
	if row.ID == 0 || row.ID != desktop.selectedID || desktop.paletteRescanRequest != 0 {
		t.Fatalf("Picker Copy did not select the new PNG without Rescan: %+v", row)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	assertColdPNGVisible(t, desktop, tester, row.ID, name, repoPath, report)
	published, err := os.ReadFile(filepath.Join(repoPath, name))
	original, sourceErr := os.ReadFile(source)
	if err != nil || sourceErr != nil || !bytes.Equal(published, content) || !bytes.Equal(original, content) {
		t.Fatalf("preview changed Picker Copy or its original: %v / %v", err, sourceErr)
	}
}
