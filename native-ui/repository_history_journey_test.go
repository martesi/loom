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
	draft := ui.NewSignal("")
	textWindow := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep draft in a *ui.Signal and pass it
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

func TestNativeRepositoryHistoryWithPinnedInspectorAndTrashConfirmation(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	clickNativeBatchTrashControl(t, tester, "Pin Inspector drawer")
	awaitInspectorReady(t, d, dispatch, tester)
	assertInspectorName := func(name string) {
		t.Helper()
		if s := d.inspector; s == nil || !s.docked || len(s.records) != 1 || s.records[0].image.FileName != name {
			t.Fatalf("docked Inspector does not show %q: %q", name, tester.Texts())
		}
	}
	assertInspectorName("a.png")
	clickNativeBatchTrashControl(t, tester, "File path")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("renamed.png")
	clickNativeBatchTrashControl(t, tester, "Move or rename")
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

	clickNativeBatchTrashControl(t, tester, "Unpin Inspector drawer")
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); !ok || d.inspectorModalOnUI() {
		t.Fatal("unpinning should leave the wide Inspector drawer open and nonmodal")
	}
	assertInspectorName("a.png")

	tester.Resize(float32(680), float32(800))
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); !ok || d.inspectorModalOnUI() {
		t.Fatal("narrow Inspector should still be a nonmodal drawer")
	}
	card = canvasPointerCard(t, tester, fixture, "a.png", true)
	tester.RightClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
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
	clickNativeBatchTrashControl(t, tester, "Pin Inspector drawer")
	awaitInspectorReady(t, d, dispatch, tester)
	assertInspectorName("renamed.png")
}
