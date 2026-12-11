package nativeui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeCanvasDrawerClipboardTargetsAssetsWithoutMovingCanvas(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	clipboard := &fixtureFileClipboard{}
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = t.TempDir()
	})
	tester.Frame()
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	for _, label := range []string{"Pin Assets drawer", assetListItemLabel(b, "b.png")} {
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	tester.Key(ui.Cmd, ui.KeyC)
	awaitFixtureClipboardWrite(t, dispatcher, tester, clipboard)
	files, err := clipboard.ReadFiles()
	if err != nil || len(files) != 1 || filepath.Base(files[0]) != "b.png" {
		t.Fatalf("drawer Copy targeted wrong files: %v (%v)", files, err)
	}
	// A unique filename distinguishes the import from a copy of either
	// selected asset and allows assertions on the authoritative repository.
	external := filepath.Join(t.TempDir(), "Drawer import.png")
	png, err := os.ReadFile(filepath.Join(fixture.path, "b.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(external, png, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clipboard.WriteFiles(external); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	if d.page != canvasPage || d.selectedID != a || !d.canvasDrawers.assetsPinned ||
		len(d.canvasDrawers.assetsSelection) != 1 || slices.Contains(d.canvasDrawers.assetsSelection, b) {
		t.Fatalf("drawer Paste lost its drawer or unrelated Canvas selection: page=%v Canvas=%d Assets=%v", d.page, d.selectedID, d.canvasDrawers.assetsSelection)
	}
	pasted, err := (&service.ImageService{}).GetImage(fixture.path, d.canvasDrawers.assetsSelection[0])
	if err != nil || pasted == nil || pasted.Placed || pasted.FileName != filepath.Base(external) {
		t.Fatalf("drawer Paste missed the fresh unplaced Asset: %+v (%v)", pasted, err)
	}
}

func TestNativeCanvasDrawerClipboardDiscardsPasteWhenDrawerCloses(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	path := filepath.Join(t.TempDir(), "Drawer closed.png")
	png, err := os.ReadFile(filepath.Join(fixture.path, "b.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, png, 0o600); err != nil {
		t.Fatal(err)
	}
	clipboard := &fixtureFileClipboard{}
	if err := clipboard.WriteFiles(path); err != nil {
		t.Fatal(err)
	}
	d.runOnUI(func() { d.fileClipboard = clipboard })
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	for _, label := range []string{"Pin Assets drawer", assetListItemLabel(fixture.ids["b.png"], "b.png")} {
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	read := false
	clipboard.onRead = func() {
		read = true
		d.runOnUI(func() {
			d.canvasDrawers.assetsVisible = false
			d.canvasDrawers.assetsOpen = false
		})
	}
	generation := d.generation
	tester.Key(ui.Cmd, ui.KeyV)
	tester.Frame()
	if !read || d.generation != generation || d.loading {
		t.Fatal("drawer Paste opened a repository operation after losing its destination")
	}
	if _, err := os.Stat(filepath.Join(fixture.path, filepath.Base(path))); !os.IsNotExist(err) {
		t.Fatalf("drawer Paste imported after losing its destination: %v", err)
	}
}
