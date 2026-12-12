package nativeui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func openCatalogDrawer(t *testing.T, tester *ui.Tester) {
	t.Helper()
	tester.Frame()
	if _, open := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); !open {
		if _, pinned := tester.AccessByRole(ui.RoleRegion, "Pinned Assets"); !pinned {
			tester.Key(ui.Cmd, ui.KeyB)
			tester.Frame()
		}
	}
	if _, ok := tester.AccessNamed("Asset browsing mode"); !ok {
		t.Fatal("the actual Canvas Assets drawer did not open")
	}
}

func openCatalogFilters(t *testing.T, tester *ui.Tester) {
	t.Helper()
	openCatalogDrawer(t, tester)
	if _, open := tester.AccessNamed("Asset status"); !open {
		clickDrawerPaletteControl(t, tester, "Filters")
	}
}

func assertCatalogRowsInOrder(t *testing.T, tester *ui.Tester, expected ...string) {
	t.Helper()
	var names []string
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleButton && strings.HasPrefix(node.Name, "Asset list item ") {
			_, name, found := strings.Cut(node.Name, ": ")
			if found {
				names = append(names, name)
			}
		}
	}
	if !slices.Equal(names, expected) {
		t.Fatalf("catalog order = %q, want %q", names, expected)
	}
}

func awaitCatalogPoster(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, key canvasPosterKey) *ui.Bitmap {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		drainQueuedUpdates(dispatcher)
		tester.Frame()
		if bitmap := d.canvasPosterBitmaps[key]; bitmap != nil {
			return bitmap
		}
	}
	t.Fatalf("drawer poster %v did not settle: %q", key, tester.Texts())
	return nil
}
