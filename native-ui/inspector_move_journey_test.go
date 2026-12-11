package nativeui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeInspectorMovesOneFileFromMountedFolder(t *testing.T) {
	if !service.InspectorMoveSupported() {
		t.Skip("Inspector Move is unavailable on this platform")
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
	awaitFolder := func(want string) {
		t.Helper()
		for desktop.assetFolder != nil && desktop.assetFolder.pending {
			awaitUpdate(t, dispatcher)()
			tester.Frame()
		}
		if desktop.assetFolder == nil || desktop.assetFolder.failed || desktop.assetFolder.path != want {
			t.Fatalf("did not mount folder %q: %q", want, tester.Texts())
		}
	}
	click("Folders")
	awaitFolder("")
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
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		if desktop.inspector == nil || !desktop.inspector.busy {
			t.Fatalf("move was not admitted: %q", tester.Texts())
		}
		for desktop.inspector != nil && desktop.inspector.busy &&
			(desktop.inspector.move == nil || !desktop.inspector.move.ready) {
			awaitUpdate(t, dispatcher)()
			tester.Frame()
		}
		if desktop.inspector != nil && desktop.inspector.move != nil && desktop.inspector.move.ready {
			if store.MoveFileIdentity(fixture.path, original) != identity {
				t.Fatal("Enter moved the file before confirmation")
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("destination changed before confirmation: %v", err)
			}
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
	awaitFolder("album")
	click(assetListItemLabel(id, "a.png"))
	if desktop.selectedID != id || !tester.HasText(path) {
		t.Fatalf("target folder did not expose the same item: %q", tester.Texts())
	}
}

// A portable fixture supplies the post-move catalog and file. The journey
// above also exercises preparation, confirmation and mutation.
func TestNativeInspectorMoveReconciliationClosesOwnerBeforeNextFrame(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Move reconciliation", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	if err := os.Mkdir(filepath.Join(fixture.path, "album"), 0o700); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	clickCreateFolderFixture(t, tester, "Folders")
	awaitCreateFolderParent(t, d, dispatcher, tester)
	id := fixture.ids["a.png"]
	clickAssetListItem(t, tester, d, id, "a.png")
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, d, dispatcher, tester)
	inspector := d.inspector

	api := &service.ImageService{}
	oldPath, _, err := api.MoveFile(fixture.path, id, filepath.Join("album", "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	updated, err := api.GetImage(fixture.path, id)
	if err != nil {
		t.Fatal(err)
	}
	d.runOnUI(func() { d.finishInspectorMoveOnUI(inspector, oldPath, updated, nil) })
	if d.inspector != nil || d.selectedID != 0 || len(d.assetFolder.rows) != 0 {
		t.Fatal("the Move result left the old Inspector or selection until render")
	}
	tester.Frame()
	if !tester.HasText("New folder") {
		t.Fatalf("first frame after Move did not restore all folder controls: %q", tester.Texts())
	}
	clickCreateFolderFixture(t, tester, "Folder: album")
	awaitCreateFolderParent(t, d, dispatcher, tester)
	if d.assetFolder.path != "album" {
		t.Fatalf("first click did not mount the destination: %q", tester.Texts())
	}
	clickAssetListItem(t, tester, d, id, "a.png")
	if d.selectedID != id || !tester.HasText(updated.FilePath) {
		t.Fatalf("destination did not show the same asset: %q", tester.Texts())
	}
}

func TestNativeInspectorReplacementCancelsPreviousMountedMoveOwner(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Inspector owner replacement", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	if err := tester.Click("Folders"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for desktop.assetFolder != nil && desktop.assetFolder.pending {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	mounted := desktop.assetFolder
	if mounted == nil || mounted.failed {
		t.Fatalf("could not mount the source folder: %q", tester.Texts())
	}
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	desktop.runOnUI(func() {
		desktop.selectAssetOnUI(a)
		desktop.openInspectorOnUI(desktop.inspectorScopeOnUI(), "")
	})
	awaitInspectorReady(t, desktop, dispatcher, tester)
	old := desktop.inspector

	// The fake Move wait shares the owner's real cancellation path. This
	// lifetime check also runs on platforms without the Windows Move API.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	desktop.runOnUI(func() {
		old.move = &inspectorMoveRequest{cancel: cancel, confirm: make(chan struct{}), ready: true}
		old.busy = true
		desktop.openInspectorOnUI(old.scope, "tag")
		if desktop.inspector != old || old.focusTarget != "tag" || ctx.Err() != nil {
			t.Fatal("same-scope refocus discarded the active Move owner")
		}

		// Admit a new Inspector from another mounted row before any render
		// has an opportunity to invalidate the previous owner.
		desktop.selectAssetOnUI(b)
		desktop.openInspectorOnUI(old.scope, "")
		if ctx.Err() != nil {
			t.Fatal("rejected stale open canceled the existing owner")
		}
		desktop.openInspectorOnUI(desktop.inspectorScopeOnUI(), "rename")
	})
	if ctx.Err() != context.Canceled || old.move != nil {
		t.Fatal("replacing the Inspector did not cancel its previous Move wait")
	}
	awaitInspectorReady(t, desktop, dispatcher, tester)
	newOwner := desktop.inspector
	if newOwner == old || newOwner.scope.folder != mounted || newOwner.records[0].image.ID != b ||
		!tester.Focused("Rename file") {
		t.Fatalf("replacement lost selected row or requested focus: %q", tester.Texts())
	}
	closeCtx, closeCancel := context.WithCancel(context.Background())
	defer closeCancel()
	desktop.runOnUI(func() {
		newOwner.move = &inspectorMoveRequest{cancel: closeCancel, confirm: make(chan struct{}), ready: true}
		newOwner.busy = true
	})
	desktop.Close()
	if closeCtx.Err() != context.Canceled || newOwner.move != nil || desktop.inspector != nil {
		t.Fatal("closing the desktop did not cancel the replacement owner")
	}
}
