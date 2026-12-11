package nativeui

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"loom/internal/service"
)

func TestNativeInspectorEditsFolderOnlyAssetAndUpdatesMountedDetails(t *testing.T) {
	isolateConfigDir(t)
	path := t.TempDir()
	album := filepath.Join(path, "album")
	if err := os.Mkdir(album, 0o755); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, path)
	const name = "found-after-open.png"
	writePNG(t, filepath.Join(album, name), color.RGBA{G: 177, A: 255})
	click := func(label string) {
		t.Helper()
		exposeInspectorControl(tester, label)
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
	if len(folder.rows) != 1 || folder.rows[0].FileName != name {
		t.Fatalf("expected discovery of the new folder asset: %+v", folder.rows)
	}
	id := folder.rows[0].ID
	if _, inCanonical := desktop.workspace.relations.active[id]; id <= 0 || inCanonical {
		t.Fatal("fixture must exist only in the folder catalog until the workspace is reloaded")
	}
	click(assetListItemLabel(id, name))
	openPaletteCommand(t, tester, "add tag")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	click("New tag")
	tester.Type("album-tag")
	click("Add to selected assets")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if !tester.HasText("album-tag — All selected assets") {
		t.Fatalf("Inspector did not save the tag: %q", tester.Texts())
	}
	click("Prompt text")
	tester.Type("A prompt from the album")
	click("Save prompt")
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if !tester.HasText("Metadata saved.") {
		t.Fatalf("Inspector did not confirm the prompt save: %q", tester.Texts())
	}
	click("Collapse Inspector shelf")
	if desktop.assetFolder != folder || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{id}) ||
		len(folder.rows) != 1 || !slices.Equal(folder.rows[0].Tags, []string{"album-tag"}) || folder.rows[0].PromptText != "A prompt from the album" {
		t.Fatalf("mounted details did not refresh without reopening the folder: %q", tester.Texts())
	}
	if _, inCanonical := desktop.workspace.relations.active[id]; inCanonical || len(desktop.workspace.Assets) != 0 {
		t.Fatal("Inspector inserted a folder-only asset into the canonical workspace")
	}

	saved, err := (&service.ImageService{}).GetImage(path, id)
	tags, tagErr := (&service.TagService{}).TagsForImage(path, id)
	if err != nil || tagErr != nil || saved.PromptText != "A prompt from the album" ||
		len(tags) != 1 || tags[0].Name != "album-tag" {
		t.Fatalf("SQLite did not preserve the confirmed edit: image=%+v tags=%+v errors=%v, %v", saved, tags, err, tagErr)
	}
	if !slices.Equal(folder.deck, []int64{id}) {
		t.Fatalf("metadata edit changed the folder carousel: %v", folder.deck)
	}
}
