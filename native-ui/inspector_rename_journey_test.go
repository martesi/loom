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
	previewRequest := func() (uint64, bool) {
		desktop.preview.mu.Lock()
		defer desktop.preview.mu.Unlock()
		return desktop.preview.requestID, desktop.preview.isVideo
	}
	oldRequest, _ := previewRequest()
	oldThumb := desktop.workspace.relations.active[bID].ThumbURL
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
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		awaitInspectorReady(t, desktop, dispatcher, tester)
	}
	setName("../escape.png")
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
	click("Close Inspector")
	if desktop.selectedID != bID || desktop.assetFolder != folder || !slices.Equal(folder.deck, []int64{aID, bID}) ||
		!tester.HasText(filepath.Join(album, "b.png")) || tester.HasText(filepath.Join(album, "failed.png")) {
		t.Fatalf("failed rename changed the mounted selection: %q", tester.Texts())
	}
	if _, err := fixtureDB.Exec("DROP TRIGGER reject_rename_history"); err != nil {
		t.Fatal(err)
	}
	click("Edit metadata")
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
	click("Close Inspector")
	if desktop.selectedID != bID || desktop.assetFolder != folder || !slices.Equal(folder.deck, []int64{bID, aID}) ||
		!tester.HasText(renamed) || !tester.HasText(filepath.Join(album, renamed)) {
		t.Fatalf("rename did not refresh the mounted selection and deck: selected=%d deck=%v texts=%q", desktop.selectedID, folder.deck, tester.Texts())
	}
	renamedRow := desktop.workspace.relations.active[bID]
	if len(folder.rows) != 2 || len(desktop.workspace.Assets) != 2 || renamedRow.FileName != renamed {
		t.Fatal("rename did not update the existing catalog and relationship rows in place")
	}
	if request, video := previewRequest(); request <= oldRequest || video || renamedRow.ThumbURL == oldThumb {
		t.Fatal("same-extension rename retained the old cached preview identity or URL")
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

	oldRequest, _ = previewRequest()
	click("Edit metadata")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	// A filename change does not transcode the bytes. The preview still needs
	// the new media-kind identity, rather than remaining on its image tier.
	setName("labelled-video.mp4")
	if request, video := previewRequest(); request <= oldRequest || !video || !desktop.selectedAssetIsVideo() {
		t.Fatalf("media kind change retained the old preview request: request=%d video=%v", request, video)
	}
	renamedImage := desktop.inspector.records[0].image
	if renamedImage.ID != bID || renamedImage.ThumbURL == image.ThumbURL ||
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
	if err := tester.Click(assetListItemLabel(id, "a.png")); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, desktop, dispatcher, tester)
	s := desktop.inspector
	image := s.records[0].image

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
		{"selection replaced", func() { desktop.selectedID = fixture.ids["b.png"] }, func() { desktop.selectedID = id }},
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
}
