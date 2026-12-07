package nativeui

import (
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

func awaitPaletteAssets(t *testing.T, desktop *Desktop, tester *ui.Tester, dispatcher *queuedDispatcher) {
	t.Helper()
	if message := awaitPaletteAssetSearch(t, desktop, tester, dispatcher); message != "" {
		t.Fatalf("palette asset search failed: %s", message)
	}
}

func awaitPaletteAssetSearch(t *testing.T, desktop *Desktop, tester *ui.Tester, dispatcher *queuedDispatcher) string {
	t.Helper()
	for desktop.paletteAssetSearch.loading {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	return desktop.paletteAssetSearch.errorText
}
