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
)

func TestNativeClipboardCopiesAllSelectedAssets(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	clipboard := &fixtureFileClipboard{}
	stage := t.TempDir()
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = stage
	})
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	clickAssetListItem(t, tester, d, fixture.ids["a.png"], "a.png")
	tester.Frame()
	tester.Advance(time.Second)
	row := requirePageButton(t, tester, d, assetsPage, assetListItemLabel(fixture.ids["b.png"], "b.png"))
	tester.ClickAtWith(ui.Cmd, row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
	tester.Frame()
	if d.selectedID != fixture.ids["a.png"] || !slices.Equal(d.selectedAssetIDs, []int64{fixture.ids["b.png"]}) {
		t.Fatalf("expected exactly two selected Assets: primary=%d extras=%v", d.selectedID, d.selectedAssetIDs)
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
