package nativeui

import (
	"bytes"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeInspectorRenamesInMountedFolderAndReopensByOriginalID(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Rename", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}},
		Edges: []chronolayout.Edge{{ID: "ab", Source: "a", Target: "b"}},
	}, nativeArrangeFixtureOptions{})
	api := &service.ImageService{}
	aID, bID := fixture.ids["a.png"], fixture.ids["b.png"]
	for _, name := range []string{"a.png", "b.png"} {
		if _, _, err := api.MoveFile(fixture.path, fixture.ids[name], filepath.Join("album", name)); err != nil {
			t.Fatal(err)
		}
	}
	album := filepath.Join(fixture.path, "album")
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(album, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	aData, bData := read("a.png"), read("b.png")
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	awaitFolder := func() {
		t.Helper()
		for desktop.assetFolder != nil && desktop.assetFolder.pending {
			awaitUpdate(t, dispatcher)()
			tester.Frame()
		}
		if desktop.assetFolder == nil || desktop.assetFolder.failed {
			t.Fatalf("could not load Assets folder: %q", tester.Texts())
		}
	}
	click("Folders")
	awaitFolder()
	click("Folder: album")
	awaitFolder()
	folder := desktop.assetFolder
	before, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	// A rename refresh must not run discovery.
	untracked := filepath.Join(album, "not-discovered.png")
	writePNG(t, untracked, color.RGBA{G: 177, A: 255})
	click(assetListItemLabel(bID, "b.png"))
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("rename file")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if !tester.Focused("Rename file") {
		t.Fatal("rename command did not focus the Inspector file name")
	}
	setName := func(name string) {
		t.Helper()
		click("Rename file")
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(name)
		click("Rename")
		awaitInspectorReady(t, desktop, dispatcher, tester)
	}
	setName("../escape.png")
	if !tester.HasText("Enter a valid media file name without a folder path.") ||
		!bytes.Equal(read("b.png"), bData) {
		t.Fatalf("invalid name changed the source or lacked feedback: %q", tester.Texts())
	}
	setName(" a.png ")
	const renamed = "a (1).png"
	if !tester.HasText("Renamed to " + renamed + ".") {
		t.Fatalf("collision did not report the actual name: %q", tester.Texts())
	}
	if !bytes.Equal(read(renamed), bData) || !bytes.Equal(read("a.png"), aData) {
		t.Fatal("rename lost source data or replaced the existing destination")
	}
	if _, err := os.Stat(filepath.Join(album, "b.png")); !os.IsNotExist(err) {
		t.Fatalf("old location remains: %v", err)
	}
	click("Close Inspector")
	if desktop.selectedID != bID || desktop.assetFolder != folder || !slices.Equal(folder.deck, []int64{bID, aID}) ||
		!tester.HasText(renamed) || !tester.HasText(filepath.Join(album, renamed)) {
		t.Fatalf("rename did not refresh the mounted selection and deck: selected=%d deck=%v texts=%q", desktop.selectedID, folder.deck, tester.Texts())
	}
	if len(folder.rows) != 2 || len(desktop.workspace.Assets) != 2 || desktop.workspace.relations.active[bID].FileName != renamed {
		t.Fatal("rename did not update the existing catalog and relationship rows in place")
	}
	rows, err := (&service.LibraryService{}).ListImages(fixture.path, service.LibraryQuery{Status: "all"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rename registered unrelated files: rows=%+v err=%v", rows, err)
	}
	after, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("rename changed persisted geometry or relationships: before=%+v after=%+v err=%v", before, after, err)
	}
	if err := os.Remove(untracked); err != nil {
		t.Fatal(err)
	}
	click("Canvas")
	nativeCanvasCardBounds(t, tester, findCanvasImage(t, desktop.workspace.Canvas, bID))
	if _, found := tester.AccessByRole(ui.RoleButton, canvasAssetLabel(bID, renamed)); !found {
		t.Fatal("Canvas did not show the renamed original card")
	}

	click("Recent")
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	recent := desktop.recent[0]
	click(fmt.Sprintf("%s, %s, 2 images, %s", recent.Name, recent.Path, recent.OpenedAt))
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	click(assetListItemLabel(bID, renamed))
	if desktop.selectedID != bID || !tester.HasText(filepath.Join(album, renamed)) {
		t.Fatalf("Recent did not reopen the renamed original row: %q", tester.Texts())
	}
	image, err := api.GetImage(fixture.path, bID)
	if err != nil || image.FilePath != filepath.Join(album, renamed) || image.ID != bID {
		t.Fatalf("SQLite did not retain renamed asset identity: %+v err=%v", image, err)
	}
}
