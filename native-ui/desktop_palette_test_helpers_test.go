package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func attachPaletteTestDispatcher(t *testing.T, desktop *Desktop) *queuedDispatcher {
	t.Helper()
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	return dispatcher
}

func assertPaletteRevealedDrawerAsset(t *testing.T, desktop *Desktop, tester *ui.Tester, id int64, name string) {
	t.Helper()
	if desktop.page != canvasPage || !desktop.canvasDrawers.assetsVisible ||
		!slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{id}) {
		t.Fatalf("unplaced hit %s: page=%d shelf=%t selection=%v Canvas selection=%d, want only %d in the Canvas Assets shelf",
			name, desktop.page, desktop.canvasDrawers.assetsVisible, desktop.canvasDrawers.assetsSelection, desktop.selectedID, id)
	}
	option, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, name))
	if !found || !option.Checked || option.Offscreen {
		t.Fatalf("revealed asset is not visible and selected: %+v found=%t", option, found)
	}
}
