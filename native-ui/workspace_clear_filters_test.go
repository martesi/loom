package nativeui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestNativeAssetsClearFiltersRestoresRowsAndKeepsSort(t *testing.T) {
	path, images, names, _ := seedTagFilterRepository(t)
	for _, name := range []string{"oldest.png", "tie-a.png"} {
		if err := os.Remove(images[name].FilePath); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	allRows := len(desktop.workspace.Assets)
	if allRows == 0 {
		t.Fatal("SQLite fixture loaded no active asset rows")
	}

	if err := tester.Click("Source availability"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	chooseAssetTagWithKeyboard(t, tester, desktop, desktop.tagFilterCatalog, names["Shared"])
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Name Z to A"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.pairingFilter != pairingPaired || desktop.availabilityFilter != availabilityMissingActive ||
		desktop.tagFilterKey != tagFilterKeyForName(t, desktop.tagFilterCatalog, names["Shared"]) ||
		desktop.assetSort != assetsNameDescending {
		t.Fatalf("pre-clear state = pairing %v availability %v tag %d sort %v", desktop.pairingFilter,
			desktop.availabilityFilter, desktop.tagFilterKey, desktop.assetSort)
	}
	assertAssetNamesInOrder(t, tester, "tie-a.png", "oldest.png")
	if !tester.HasText("2 shown of 4 active") {
		t.Fatalf("pre-clear count missing: %q", tester.Texts())
	}
	clear, ok := tester.Access("Clear asset filters")
	if !ok || clear.Role != ui.RoleButton {
		t.Fatalf("clear control is not an accessible button: %#v, found=%v", clear, ok)
	}
	writeScreenshot(t, "workspace-clear-filters", tester.Image())
	if err := tester.Click("Asset tags"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Clear asset filters") {
		t.Fatal("Tab did not focus the clear control after Asset tags")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 {
		t.Fatalf("filters after clear = pairing %v availability %v tag %d", desktop.pairingFilter,
			desktop.availabilityFilter, desktop.tagFilterKey)
	}
	if desktop.assetSort != assetsNameDescending || !tester.HasText("4 shown of 4 active") {
		t.Fatalf("clear changed sort or active-row count: sort=%v text=%q", desktop.assetSort, tester.Texts())
	}
	if len(desktop.workspace.Assets) != allRows {
		t.Fatalf("loaded rows changed during clear: %d -> %d", allRows, len(desktop.workspace.Assets))
	}
	assertAssetNamesInOrder(t, tester, "tie-b.png", "tie-a.png", "oldest.png", "newest.png")
	if _, ok := tester.Access("Clear asset filters"); ok {
		t.Fatal("clear control remained visible after all native filters were reset")
	}
}

func TestClearAssetFiltersKeepsVisibleSelectionAndCachedPreview(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	path, images, names, _ := seedTagFilterRepository(t)
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	chooseAssetTagWithKeyboard(t, tester, desktop, desktop.tagFilterCatalog, names["Shared"])
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	asset := images["tie-a.png"]
	if err := tester.Click(fmt.Sprintf("%s · %d", asset.FileName, asset.ID)); err != nil {
		t.Fatal(err)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	selectedID := desktop.selectedID
	requestID := previewRequestID(desktop.preview)
	bitmap := desktop.previewBitmap
	var lookupCalls atomic.Int64
	lookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		lookupCalls.Add(1)
		return lookup(ctx, session, request)
	}
	if err := tester.Click("Clear asset filters"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.selectedID != selectedID || previewRequestID(desktop.preview) != requestID ||
		desktop.previewStatus.Kind != previewViewReady || desktop.previewBitmap != bitmap || lookupCalls.Load() != 0 {
		t.Fatalf("clear changed the visible selection/preview: selected=%d request=%d status=%v bitmapRetained=%v lookups=%d",
			desktop.selectedID, previewRequestID(desktop.preview), desktop.previewStatus.Kind,
			desktop.previewBitmap == bitmap, lookupCalls.Load())
	}
	if !tester.HasText("4 shown of 4 active") {
		t.Fatalf("clear did not restore loaded SQLite rows: %q", tester.Texts())
	}
}

func TestClearAssetFiltersRejectsStaleAndUnavailableCallbacks(t *testing.T) {
	path, _, _, _ := seedTagFilterRepository(t)
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	desktop.pairingFilter = pairingPaired
	desktop.availabilityFilter = availabilityMissingActive
	desktop.tagFilterKey = 1
	stale := desktop.clearAssetFiltersAction()
	desktop.backToRecent()
	stale()
	if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 {
		t.Fatal("stale clear callback changed filters after navigation back")
	}
	if desktop.clearAssetFiltersAction() != nil {
		t.Fatal("clear callback was offered while the repository is unavailable")
	}
}
