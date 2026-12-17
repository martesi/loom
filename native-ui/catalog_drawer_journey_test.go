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
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		if list, ok := tester.AccessByRole(ui.RoleToggleButton, "Asset list view"); ok && !list.Checked {
			tester.ClickAt(list.Bounds.Center())
			tester.Frame()
		}
		return
	}
	if _, ok := tester.AccessNamed("Asset browsing mode"); !ok {
		t.Fatal("the actual Canvas Assets drawer did not open")
	}
}

// The shipped drawer latches on open. Older fixture layouts offered a pin.
func openRetainedCatalogDrawer(t *testing.T, tester *ui.Tester) {
	t.Helper()
	openCatalogDrawer(t, tester)
	if _, present := tester.AccessNamed("Pin Assets drawer"); present {
		clickDrawerPaletteControl(t, tester, "Pin Assets drawer")
	}
}

func closeCatalogDrawer(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if _, floating := tester.AccessNamed("Close Assets"); floating {
		clickDrawerPaletteControl(t, tester, "Close Assets")
		return
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
}

func openCatalogFilters(t *testing.T, tester *ui.Tester) {
	t.Helper()
	openCatalogDrawer(t, tester)
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		if _, open := tester.AccessByRole(ui.RoleDialog, "Asset filters"); !open {
			clickDrawerPaletteControl(t, tester, "Filter assets")
		}
		return
	}
	if _, open := tester.AccessNamed("Asset status"); !open {
		clickDrawerPaletteControl(t, tester, "Filters")
	}
}

func chooseFloatingFilterChip(t *testing.T, tester *ui.Tester, group, label string) {
	t.Helper()
	openCatalogFilters(t, tester)
	owner, found := tester.AccessByRole(ui.RoleGroup, group)
	if !found {
		t.Fatalf("missing mounted filter group %q", group)
	}
	for _, chip := range tester.AccessAll() {
		if chip.Role == ui.RoleToggleButton && chip.Name == label && rectContainedBy(chip.Bounds, owner.Bounds) {
			tester.ClickAt(chip.Bounds.Center())
			tester.Frame()
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if _, stillOpen := tester.AccessByRole(ui.RoleDialog, "Asset filters"); stillOpen {
				t.Fatal("Escape did not dismiss the filter popover")
			}
			return
		}
	}
	t.Fatalf("missing %q chip in %q", label, group)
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
