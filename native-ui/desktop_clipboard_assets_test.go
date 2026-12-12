package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeClipboardCopiesAllSelectedAssets(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	clipboard := &fixtureFileClipboard{}
	stage := t.TempDir()
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = stage
	})
	clickCanvasAsset(t, tester, d, fixture.ids["c.png"], "c.png")
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	clickClipboardAsset(t, d, tester, fixture.ids["a.png"], "a.png")
	tester.Frame()
	tester.Advance(time.Second)
	row := requirePageButton(t, tester, d, canvasPage, assetListItemLabel(fixture.ids["b.png"], "b.png"))
	testerClickAtWith(tester, ui.Cmd, ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
	tester.Frame()
	if !d.drawerOwnsAssetSelectionOnUI() || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["a.png"], fixture.ids["b.png"]}) ||
		d.selectedID != fixture.ids["c.png"] {
		t.Fatalf("drawer selection did not preserve independent Canvas selection: drawer=%v canvas=%d",
			d.canvasDrawers.assetsSelection, d.selectedID)
	}

	checkFiles := func() {
		t.Helper()
		awaitFixtureClipboardWrite(t, dispatcher, tester, clipboard)
		files, err := clipboard.ReadFiles()
		if err != nil || len(files) != 2 {
			t.Fatalf("expected exactly two detached files: %v (%v)", files, err)
		}
		var names []string
		for _, file := range files {
			if !filepath.IsLocal(mustClipboardRelative(t, stage, file)) {
				t.Fatalf("clipboard offered a path outside its staging directory: %q", file)
			}
			name := filepath.Base(file)
			names = append(names, name)
			want, err := os.ReadFile(filepath.Join(fixture.path, name))
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(file)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("detached clipboard file differs from %q: %v", name, err)
			}
		}
		slices.Sort(names)
		if !slices.Equal(names, []string{"a.png", "b.png"}) {
			t.Fatalf("clipboard did not contain precisely the selection: %v", names)
		}
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("copy original media")
	action, found := tester.AccessByRole(ui.RoleListItem, "Copy original media")
	if !found || action.Disabled {
		t.Fatalf("copy command unavailable for the selected Assets: %+v", action)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	checkFiles()
	clipboard.data = transfer.Data{}
	tester.Key(ui.Cmd, ui.KeyC)
	checkFiles()
}

func mustClipboardRelative(t *testing.T, root, path string) string {
	t.Helper()
	relative, err := filepath.Rel(root, path)
	if err != nil {
		t.Fatal(err)
	}
	return relative
}

func TestNativeClipboardTargetsAssetsRetainedByNarrowInspector(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	clipboard := &fixtureFileClipboard{}
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = t.TempDir()
	})
	tester.Resize(float32(680), float32(480))
	tester.Frame()
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	clickDrawerPaletteControl(t, tester, "Assets")
	clickDrawerPaletteControl(t, tester, "Asset gallery view")
	gallery, ok := tester.AccessByRole(ui.RoleList, "Asset gallery")
	if !ok {
		t.Fatal("Assets Gallery is not visible")
	}
	label := assetListItemLabel(b, "b.png")
	row := requirePageButton(t, tester, d, canvasPage, label).Bounds
	viewport := gallery.Bounds
	// The default sort can place the target on the second row.
	if row.Y < viewport.Y || row.Y+12 > viewport.Y+viewport.H {
		tester.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}, 0, row.Y-viewport.Y)
		tester.Frame()
		row = requirePageButton(t, tester, d, canvasPage, label).Bounds
	}
	top, bottom := max(row.Y, viewport.Y), min(row.Y+row.H, viewport.Y+viewport.H)
	if bottom-top < 12 {
		t.Fatalf("fixture row could not be selected: row=%+v gallery=%+v", row, viewport)
	}
	tester.ClickAt(ui.Point{X: row.X + row.W/2, Y: top + min(16, (bottom-top)/2)})
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	awaitInspectorReady(t, d, dispatcher, tester)
	if d.drawerAssetsVisibleOnUI() || !d.inspector.docked || !d.inspector.scope.drawer ||
		!slices.Equal(d.inspector.scope.ids, []int64{b}) || d.selectedID != a {
		t.Fatalf("narrow Inspector did not retain Assets independently of Canvas: assets=%v inspector=%+v canvas=%d",
			d.canvasDrawers.assetsSelection, d.inspector.scope, d.selectedID)
	}
	want, err := os.ReadFile(filepath.Join(fixture.path, "b.png"))
	if err != nil {
		t.Fatal(err)
	}
	checkCopy := func() {
		t.Helper()
		awaitFixtureClipboardWrite(t, dispatcher, tester, clipboard)
		paths, err := clipboard.ReadFiles()
		if err != nil || len(paths) != 1 || filepath.Base(paths[0]) != "b.png" || paths[0] == filepath.Join(fixture.path, "b.png") {
			t.Fatalf("Copy offered the wrong detached asset: %v (%v)", paths, err)
		}
		got, err := os.ReadFile(paths[0])
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("Copy offered the wrong media bytes: %v", err)
		}
		clipboard.data = transfer.Data{}
	}
	tester.Key(ui.Cmd, ui.KeyC)
	checkCopy()
	openPaletteCommand(t, tester, "Copy original media")
	checkCopy()

	// A stale retained selection cannot fall through to the remembered Canvas.
	d.runOnUI(func() { d.setAssetSearchOnUI("non-matching filename") })
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Frame()
	if d.clipboardCopyPending || len(clipboard.data.Formats()) != 0 {
		t.Fatal("an unavailable Inspector selection started another clipboard offer")
	}
	d.runOnUI(func() { d.setAssetSearchOnUI("") })
	tester.Frame()
	awaitInspectorReady(t, d, dispatcher, tester)

	// The retained surface also controls Paste placement in Edit.
	external := filepath.Join(t.TempDir(), "Inspector paste.png")
	if err := os.WriteFile(external, want, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clipboard.WriteFiles(external); err != nil {
		t.Fatal(err)
	}
	view := d.workspace.Viewport
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	selection := d.canvasDrawers.assetsSelection
	if len(selection) != 1 || selection[0] == b || d.selectedID != a || d.workspace.Viewport != view {
		t.Fatalf("Paste did not retain Canvas and select the new Assets item: assets=%v canvas=%d camera=%+v",
			selection, d.selectedID, d.workspace.Viewport)
	}
	pasted, err := (&service.ImageService{}).GetImage(fixture.path, selection[0])
	if err != nil || pasted.Placed || pasted.FileName != filepath.Base(external) {
		t.Fatalf("Paste used the remembered Canvas instead of the retained Assets surface: %+v (%v)", pasted, err)
	}
	if data, err := os.ReadFile(pasted.FilePath); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("Paste changed the original media bytes: %v", err)
	}
}
