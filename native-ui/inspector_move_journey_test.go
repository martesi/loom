package nativeui

import (
	"os"
	"path/filepath"
	"runtime"

	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeInspectorMovesOneFileFromMountedFolder(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("guarded Inspector Move is Windows-only")
	}
	fixture := seedNativeArrangeFixture(t, "Native Move", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	if err := os.Mkdir(filepath.Join(fixture.path, "album"), 0o700); err != nil {
		t.Fatal(err)
	}
	id := fixture.ids["a.png"]
	original := filepath.Join(fixture.path, "a.png")
	path := filepath.Join(fixture.path, "album", "a.png")
	identity := store.MoveFileIdentity(fixture.path, original)
	if identity == "" {
		t.Fatal("missing fixture identity")
	}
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
			t.Fatalf("could not open folder: %q", tester.Texts())
		}
	}
	click("Folders")
	awaitFolder()
	click(assetListItemLabel(id, "a.png"))
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("move file")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	awaitInspectorReady(t, desktop, dispatcher, tester)
	if !tester.Focused("Destination path") {
		t.Fatal("Move file command did not focus the destination")
	}
	submit := func(value string) {
		t.Helper()
		click("Destination path")
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(value)
		click("Move file")
		if desktop.inspector == nil || !desktop.inspector.busy {
			t.Fatalf("move was not admitted: %q", tester.Texts())
		}
		for desktop.inspector != nil && desktop.inspector.busy &&
			(desktop.inspector.move == nil || !desktop.inspector.move.ready) {
			awaitUpdate(t, dispatcher)()
			tester.Frame()
		}
		if desktop.inspector != nil && desktop.inspector.move != nil && desktop.inspector.move.ready {
			click("Confirm Move")
			for desktop.inspector != nil && desktop.inspector.busy {
				awaitUpdate(t, dispatcher)()
				tester.Frame()
			}
		}
	}
	submit("../a.png")
	if !tester.HasText("Enter a repository-relative media path in an existing folder.") ||
		store.MoveFileIdentity(fixture.path, original) != identity {
		t.Fatalf("invalid move changed the source or skipped feedback: %q", tester.Texts())
	}
	submit("album/a.png")
	if desktop.selectedID != 0 || len(desktop.assetFolder.deck) != 0 || desktop.inspector != nil {
		t.Fatalf("source folder still has stale selection: %q", tester.Texts())
	}
	row, err := (&service.ImageService{}).GetImage(fixture.path, id)
	if err != nil || row.ID != id || row.FilePath != path || store.MoveFileIdentity(fixture.path, path) != identity {
		t.Fatalf("move lost disk or catalog identity: %+v, %v", row, err)
	}
	click("Folder: album")
	awaitFolder()
	click(assetListItemLabel(id, "a.png"))
	if desktop.selectedID != id || !tester.HasText(path) {
		t.Fatalf("target folder did not expose the same item: %q", tester.Texts())
	}
}
