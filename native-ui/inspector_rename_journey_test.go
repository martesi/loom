package nativeui

import (
	"bytes"
	"database/sql"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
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
	click("Assets")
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
	oldThumb := desktop.workspace.relations.active[bID].ThumbURL
	runWorkspaceCommand(t, desktop, tester, "move-rename-file")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if !tester.Focused("File path") {
		t.Fatal("rename command did not focus the Inspector file name")
	}
	setName := func(name string) {
		t.Helper()
		click("File path")
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type("album/" + strings.TrimSpace(name))
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		awaitInspectorReady(t, desktop, dispatcher, tester)
	}
	setName("invalid.txt")
	if !tester.HasText("Enter a valid media file name without a folder path.") ||
		!bytes.Equal(read("b.png"), bData) {
		t.Fatalf("invalid name changed the source or lacked feedback: %q", tester.Texts())
	}
	fixtureDB, err := sql.Open("sqlite", sqliteFileURI(filepath.Join(fixture.path, ".loom", "db.sqlite"), "rw"))
	if err != nil {
		t.Fatal(err)
	}
	defer fixtureDB.Close()
	if _, err := fixtureDB.Exec(`CREATE TRIGGER reject_rename_history BEFORE INSERT ON operation_log
		BEGIN SELECT RAISE(ABORT, 'forced history failure'); END`); err != nil {
		t.Fatal(err)
	}
	setName("failed.png")
	if !tester.HasText("Rename failed. Check the file and try again.") || tester.HasText("Renamed to failed.png.") ||
		desktop.inspector.records[0].image.FileName != "b.png" || !bytes.Equal(read("b.png"), bData) {
		t.Fatalf("failed history did not restore the original file: %q", tester.Texts())
	}
	if _, err := os.Stat(filepath.Join(album, "failed.png")); !os.IsNotExist(err) {
		t.Fatalf("failed rename left the new file behind: %v", err)
	}
	var persisted string
	if err := fixtureDB.QueryRow("SELECT file_path FROM images WHERE id = ?", bID).Scan(&persisted); err != nil ||
		persisted != filepath.Join(album, "b.png") {
		t.Fatalf("failed rename changed the persisted path: %q, %v", persisted, err)
	}
	click("Collapse Inspector shelf")
	if !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{bID}) || desktop.assetFolder != folder || !slices.Equal(folder.deck, []int64{aID, bID}) ||
		!tester.HasText("b.png") || tester.HasText("failed.png") {
		t.Fatalf("failed rename changed the mounted selection: %q", tester.Texts())
	}
	if _, err := fixtureDB.Exec("DROP TRIGGER reject_rename_history"); err != nil {
		t.Fatal(err)
	}
	runWorkspaceCommand(t, desktop, tester, "move-rename-file")
	awaitInspectorReady(t, desktop, dispatcher, tester)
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
	click("Collapse Inspector shelf")
	if !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{bID}) || desktop.assetFolder != folder || !slices.Equal(folder.deck, []int64{bID, aID}) ||
		!tester.HasText(renamed) {
		t.Fatalf("rename did not refresh the mounted selection and deck: selected=%v deck=%v texts=%q", desktop.canvasDrawers.assetsSelection, folder.deck, tester.Texts())
	}
	renamedRow := desktop.workspace.relations.active[bID]
	if len(folder.rows) != 2 || len(desktop.workspace.Assets) != 2 || renamedRow.FileName != renamed {
		t.Fatal("rename did not update the existing catalog and relationship rows in place")
	}
	if renamedRow.ThumbURL == oldThumb {
		t.Fatal("same-extension rename retained the old thumbnail URL")
	}
	renamedLabel := assetListItemLabel(bID, renamed)
	tester.Advance(time.Second)
	click(renamedLabel)
	point := requirePageButton(t, tester, desktop, canvasPage, renamedLabel).Bounds.Center()
	tester.PressButton(point, 0, 2)
	tester.ReleaseButton(point, 0)
	if desktop.lightbox == nil || desktop.lightbox.position.id != bID || !tester.HasText(renamed) {
		t.Fatal("the reopened folder preview did not show the renamed original")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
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
	click("Collapse Assets shelf")
	nativeCanvasCardBounds(t, tester, findCanvasImage(t, desktop.workspace.Canvas, bID))
	if _, found := tester.AccessByRole(ui.RoleButton, canvasAssetLabel(bID, renamed)); !found {
		t.Fatal("Canvas did not show the renamed original card")
	}

	closeDesktopAndWait(t, desktop)
	desktop = NewDesktop(nil)
	dispatcher = newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester = ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()
	recent := desktop.recent[0]
	click(fmt.Sprintf("%s, %s, 2 images, %s", recent.Name, recent.Path, recent.OpenedAt))
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	click("Assets")
	click("Folders")
	awaitFolder()
	click("Folder: album")
	awaitFolder()
	click(assetListItemLabel(bID, renamed))
	if !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{bID}) || !tester.HasText(renamed) {
		t.Fatalf("Recent did not reopen the renamed original row: %q", tester.Texts())
	}
	image, err := api.GetImage(fixture.path, bID)
	if err != nil || image.FilePath != filepath.Join(album, renamed) || image.ID != bID {
		t.Fatalf("SQLite did not retain renamed asset identity: %+v err=%v", image, err)
	}

	runWorkspaceCommand(t, desktop, tester, "move-rename-file")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	// A filename change does not transcode the bytes. The preview still needs
	// the new media-kind identity, rather than remaining on its image tier.
	setName("labelled-video.mp4")
	renamedImage := desktop.inspector.records[0].image
	if renamedImage.ID != bID || !store.IsVideoFile(renamedImage.FilePath) || renamedImage.ThumbURL == image.ThumbURL ||
		image.PreviewURL == "" || renamedImage.PreviewURL != "" {
		t.Fatalf("media kind change retained stale rendition URLs: %+v", renamedImage)
	}
}

func TestNativeInspectorRenameRejectsStaleOrHiddenSelectionDuringAssetLifecycle(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Rename Scope", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	id := fixture.ids["a.png"]
	clickDrawerPaletteControl(t, tester, "Assets")
	openInspectorOwnerFilePath(t, desktop, dispatcher, tester, id, "a.png")
	s := desktop.inspector
	image := s.records[0].image
	original, err := os.ReadFile(image.FilePath)
	if err != nil {
		t.Fatal(err)
	}

	// Deliver the old Inspector submission after each scope change, before
	// the next frame removes or disables its control.
	for _, change := range []struct {
		name       string
		set, reset func()
	}{
		{"hidden by filter", func() { desktop.pairingFilter = pairingPaired }, func() { desktop.pairingFilter = pairingAll }},
		{"Trash view", func() { desktop.assetStatus = assetStatusTrashed }, func() { desktop.assetStatus = assetStatusActive }},
		{"Trash confirmation", func() { desktop.trashConfirmation = &assetTrashConfirmation{} }, func() { desktop.trashConfirmation = nil }},
		{"catalog write pending", func() { desktop.assetLifecycleCommandID = 1 }, func() { desktop.assetLifecycleCommandID = 0 }},
		{"selection replaced", func() { desktop.canvasDrawers.assetsSelection = []int64{fixture.ids["b.png"]} }, func() { desktop.canvasDrawers.assetsSelection = []int64{id} }},
	} {
		admitted := false
		desktop.runOnUI(func() {
			change.set()
			desktop.submitInspectorRenameOnUI(s, image, "must-not-rename.png")
			admitted = s.busy
			change.reset()
		})
		if admitted {
			t.Fatalf("an obsolete Inspector callback admitted a rename: %s", change.name)
		}
	}
	got, err := (&service.ImageService{}).GetImage(fixture.path, id)
	if err != nil || got.FilePath != image.FilePath {
		t.Fatalf("rejected drafts changed the original path: %+v, %v", got, err)
	}
	if data, err := os.ReadFile(image.FilePath); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("rejected rename changed the source bytes: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fixture.path, "must-not-rename.png")); !os.IsNotExist(err) {
		t.Fatalf("rejected rename left a destination: %v", err)
	}
}

func TestNativeInspectorRenameUpdatesAllStatusesGallery(t *testing.T) {
	path, assets := seedAssetSortAssets(t)
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, path)
	click := func(label string) {
		t.Helper()
		exposeInspectorControl(tester, label)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	openCatalogDrawer(t, tester)
	openCatalogFilters(t, tester)
	click("Asset status")
	click("All statuses")
	click("Filters")
	click("Asset gallery view")

	id := assets["newest.png"].ID
	old := assetListItemLabel(id, "newest.png")
	exposeMetadataJourneyControl(tester, "Asset gallery", old)
	click(old)
	runWorkspaceCommand(t, desktop, tester, "move-rename-file")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	click("File path")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("renamed.png")
	click("Move or rename")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if !tester.HasText("Renamed to renamed.png.") {
		t.Fatalf("rename confirmation missing: %q", tester.Texts())
	}
	if _, found := tester.AccessByRole(ui.RoleButton, old); found {
		t.Fatal("All statuses still shows the old filename")
	}
	if _, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, "renamed.png")); !found {
		t.Fatal("All statuses does not show the new filename")
	}
}
