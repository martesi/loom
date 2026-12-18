package nativeui

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNativeRepositoryHistoryFromAssets(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedArchivedAssetsFixture(t, "Assets history")
	d, dispatch, window := openArchivedAssetBrowser(t, fixture.path)
	openCatalogDrawer(t, window)
	const name = "active-plain.png"
	id := fixture.images[name].ID
	label := assetListItemLabel(id, name)
	assertVisible := func(want bool) {
		t.Helper()
		if _, visible := window.AccessByRole(ui.RoleButton, label); visible != want {
			t.Fatalf("asset visibility=%v, want %v: %q", visible, want, window.Texts())
		}
		if d.page != canvasPage || !d.drawerAssetsVisibleOnUI() {
			t.Fatal("history did not retain the Assets drawer and Canvas")
		}
	}
	assertVisible(true)
	clickNativeBatchTrashControl(t, window, label)
	launchArchivePaletteAction(t, d, dispatch, window, "archive-selection", "Archive")
	window.Frame()
	assertVisible(false)

	assertVisible(false)

	// A regular text field also keeps its own Undo, without a modal.
	draft := ui.NewSignal("")
	textWindow := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.TextInput(draft).Label("Editable text")
			d.View()
		})
	}, float32(1200), float32(800))
	clickNativeBatchTrashControl(t, textWindow, "Editable text")
	textWindow.Type("local edit")
	textWindow.Key(ui.Cmd, ui.KeyZ)
	textWindow.Frame()
	if draft.Peek() != "" || d.arrangeCommandID != 0 {
		t.Fatalf("Undo did not stay in the text input: draft=%q, pending=%d", draft.Peek(), d.arrangeCommandID)
	}
	assertVisible(false)

	window.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, window, "Undo complete.")
	assertVisible(true)

	window.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, window, "Redo complete.")
	assertVisible(false)
}

func TestNativeRepositoryHistoryWithRenameAndTrashConfirmation(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	id := fixture.ids["a.png"]
	clickCanvasAsset(t, tester, d, id, "a.png")
	openCatalogDrawer(t, tester)
	d.runOnUI(func() { d.changeAssetFolderOnUI("") })
	awaitCreateFolderParent(t, d, dispatch, tester)
	assertName := func(name string) {
		t.Helper()
		if row, ok := lightboxAsset(d.workspace, id); !ok || row.FileName != name {
			t.Fatalf("workspace image %d after history: %+v, want %q", id, row, name)
		}
	}
	assertName("a.png")
	if err := tester.RightClick(assetListItemLabel(id, "a.png")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	clickNativeBatchTrashControl(t, tester, "Rename…")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("renamed.png")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.assetFolderRename == nil || !d.assetFolderRename.running {
		t.Fatal("rename did not enter the repository worker")
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	tester.Frame()
	if d.arrangeCommandID != 0 {
		t.Fatal("history started before the active rename finished")
	}
	awaitRepositoryPhase(t, dispatch, func() bool { return d.assetFolderRename != nil && d.assetFolderRename.running }, tester.Frame, "rename")
	assertName("renamed.png")
	closeCatalogDrawer(t, tester)
	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, tester, "Undo complete.")
	assertName("a.png")

	tester.Resize(float32(680), float32(800))
	tester.Frame()
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.RightClickAt(card.Center())
	clickCanvasMenuItem(t, tester, "Move to trash")
	if d.trashConfirmation == nil {
		t.Fatal("the real Canvas Trash confirmation did not open")
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tester.Frame()
	if d.arrangeCommandID != 0 || d.arrangeStatus != "Undo complete." || d.trashConfirmation == nil {
		t.Fatal("history escaped the active Trash confirmation")
	}
	clickNativeBatchTrashControl(t, tester, "Cancel")
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, tester, "Redo complete.")
	tester.Resize(float32(1440), float32(960))
	tester.Frame()
	assertName("renamed.png")
}
