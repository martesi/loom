package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeRepositoryHistoryFromAssets(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedArchivedAssetsFixture(t, "Assets history")
	d, dispatch, window := openArchivedAssetBrowser(t, fixture.path)
	const name = "active-plain.png"
	id := fixture.images[name].ID
	label := assetListItemLabel(id, name)
	assertVisible := func(want bool) {
		t.Helper()
		if _, visible := window.AccessByRole(ui.RoleButton, label); visible != want {
			t.Fatalf("asset visibility=%v, want %v: %q", visible, want, window.Texts())
		}
		if d.page != assetsPage {
			t.Fatal("history switched away from Assets")
		}
	}
	assertVisible(true)
	clickNativeBatchTrashControl(t, window, label)
	launchArchivePaletteAction(t, d, dispatch, window, "archive-selection", "Archive")
	window.Frame()
	assertVisible(false)

	// A modal and its active text input must leave repository history alone.
	clickNativeBatchTrashControl(t, window, "Show commands")
	window.Type("fit")
	window.Key(ui.Cmd, ui.KeyZ)
	window.Frame()
	if !d.palette.Open || d.arrangeCommandID != 0 {
		t.Fatal("text edit or modal replayed repository history")
	}
	window.Key(0, ui.KeyEscape)
	window.Frame()
	if d.palette.Open {
		t.Fatal("palette did not close")
	}
	assertVisible(false)

	// A regular text field also keeps its own Undo, without a modal.
	var draft string
	textWindow := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.TextInput(c, &draft).Label("Editable text")
			d.View(c)
		})
	}, 1200, 800)
	clickNativeBatchTrashControl(t, textWindow, "Editable text")
	textWindow.Type("local edit")
	textWindow.Key(ui.Cmd, ui.KeyZ)
	textWindow.Frame()
	if draft != "" || d.arrangeCommandID != 0 {
		t.Fatalf("Undo did not stay in the text input: draft=%q, pending=%d", draft, d.arrangeCommandID)
	}
	assertVisible(false)

	window.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, window, "Undo complete.")
	assertVisible(true)

	clickNativeBatchTrashControl(t, window, "Show commands")
	window.Type("redo")
	window.Frame()
	row, ok := window.AccessByRole(ui.RoleListItem, "Redo")
	if !ok || row.Disabled {
		t.Fatalf("Redo is not enabled in the Assets palette: %q", window.Texts())
	}
	window.Key(0, ui.KeyEnter)
	awaitCanvasEdit(t, d, dispatch, window, "Redo complete.")
	assertVisible(false)
}

func TestNativeRepositoryHistoryWithPinnedAndModalInspector(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(card.X+card.W/2, card.Y+card.H/2)
	tester.Frame()
	clickNativeBatchTrashControl(t, tester, "Pin Inspector")
	awaitInspectorReady(t, d, dispatch, tester)
	assertInspectorName := func(name string) {
		t.Helper()
		if s := d.inspector; s == nil || !s.docked || len(s.records) != 1 || s.records[0].image.FileName != name || s.draftName != name {
			t.Fatalf("docked Inspector does not show %q: %q", name, tester.Texts())
		}
	}
	assertInspectorName("a.png")
	clickNativeBatchTrashControl(t, tester, "Rename file")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("renamed.png")
	clickNativeBatchTrashControl(t, tester, "Rename")
	tester.Key(ui.Cmd, ui.KeyZ)
	tester.Frame()
	if d.arrangeCommandID != 0 {
		t.Fatal("history started before the active Inspector operation finished")
	}
	awaitInspectorReady(t, d, dispatch, tester)
	assertInspectorName("renamed.png")
	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, tester, "Undo complete.")
	awaitInspectorReady(t, d, dispatch, tester)
	assertInspectorName("a.png")

	clickNativeBatchTrashControl(t, tester, "Unpin Inspector")
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); !ok || d.inspectorModalOnUI() {
		t.Fatal("unpinning should leave the wide Inspector drawer open and nonmodal")
	}
	assertInspectorName("a.png")

	tester.SetSize(680, 800)
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Inspector"); !ok {
		t.Fatal("narrow Inspector did not use its modal fallback")
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tester.Frame()
	if d.arrangeCommandID != 0 || !tester.HasText("Undo complete.") {
		t.Fatal("history escaped modal Inspector")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, tester, "Redo complete.")
	tester.SetSize(1440, 960)
	tester.Frame()
	clickNativeBatchTrashControl(t, tester, "Pin Inspector")
	awaitInspectorReady(t, d, dispatch, tester)
	assertInspectorName("renamed.png")
}
