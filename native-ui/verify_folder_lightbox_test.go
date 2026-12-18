package nativeui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func openSelectedFolderPreview(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	id := d.selectedID
	if d.drawerOwnsAssetSelectionOnUI() && len(d.canvasDrawers.assetsSelection) == 1 {
		id = d.canvasDrawers.assetsSelection[0]
	}
	openFolderPreviewForID(t, d, dispatcher, tester, id)
}

func openFolderPreviewForID(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, id int64) {
	t.Helper()
	if d.page != canvasPage {
		t.Fatalf("Folders preview must open from Canvas, got page %v", d.page)
	}
	if !d.drawerAssetsVisibleOnUI() {
		tester.Key(ui.Cmd, ui.KeyB)
		tester.Frame()
	}
	selected, ok := lightboxAsset(d.workspace, id)
	if !ok {
		t.Fatalf("fixture has no folder source for image %d", id)
	}
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		openCatalogDrawer(t, tester)
		label := assetListItemLabel(id, selected.FileName)
		clickDrawerPaletteControl(t, tester, label)
		if d.lightbox != nil {
			t.Fatalf("single click opened the viewer for %q", label)
		}
		if err := tester.RightClick(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		clickDrawerPaletteControl(t, tester, "Preview")
		if d.lightbox == nil || d.lightbox.position.id != id {
			t.Fatalf("Assets Preview did not open %q: %q", label, tester.Texts())
		}
		return
	}
	directory, err := filepath.Rel(d.workspace.Repository.Path, filepath.Dir(selected.FilePath))
	if err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	wait := func() {
		t.Helper()
		awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder != nil && d.assetFolder.pending }, func() {
			tester.Frame()
		}, "folder preview source")
	}
	if d.assetFolder == nil || d.assetFolder.path != directory && !(directory == "." && d.assetFolder.path == "") {
		if d.assetFolder != nil {
			click("All Assets")
		}
		click("Folders")
		wait()
		if directory != "." {
			for _, part := range strings.Split(filepath.ToSlash(directory), "/") {
				click("Folder: " + part)
				wait()
			}
		}
	}
	label := assetListItemLabel(id, selected.FileName)
	tester.Advance(time.Second)
	click(label)
	if d.lightbox != nil {
		t.Fatalf("single click opened the folder viewer for %q", label)
	}
	if bounds, found := tester.Find(label); found {
		tester.ClickCount(bounds.Center(), 2)
		tester.Frame()
	} else {
		t.Fatalf("missing double-click option %q", label)
	}
	if d.lightbox == nil || d.lightbox.position.id != id {
		t.Fatalf("folder double-click did not open %q: %q", label, tester.Texts())
	}
}
