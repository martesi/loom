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
	"loom/internal/store"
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
	// Record after repository loading and filter setup. The subsequent keyboard
	// clear must not produce a write to the repository database.
	auditRepo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	var dataVersionBefore int
	if err := auditRepo.DB.QueryRow(`PRAGMA data_version`).Scan(&dataVersionBefore); err != nil {
		_ = auditRepo.Close()
		t.Fatal(err)
	}
	if err := tester.Click("Asset tags"); err != nil {
		_ = auditRepo.Close()
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Clear asset filters") {
		_ = auditRepo.Close()
		t.Fatal("Tab did not focus the clear control after Asset tags")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	var dataVersionAfter int
	if err := auditRepo.DB.QueryRow(`PRAGMA data_version`).Scan(&dataVersionAfter); err != nil {
		_ = auditRepo.Close()
		t.Fatal(err)
	}
	if err := auditRepo.Close(); err != nil {
		t.Fatal(err)
	}
	if dataVersionAfter != dataVersionBefore {
		t.Fatalf("clearing filters changed SQLite data_version: %d -> %d", dataVersionBefore, dataVersionAfter)
	}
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
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != 0 {
		t.Fatalf("filtering out selected asset retained selection %d", desktop.selectedID)
	}
	if err := tester.Click("Clear asset filters"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.selectedID != 0 {
		t.Fatalf("clearing filters resurrected filtered-out selection %d", desktop.selectedID)
	}
}

func TestClearFiltersVisibilityForEachNativeFilterAndNoMatches(t *testing.T) {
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
	if _, ok := tester.Access("Clear asset filters"); ok {
		t.Fatal("clear control was visible with no active native filters")
	}
	sharedKey := tagFilterKeyForName(t, desktop.tagFilterCatalog, "Shared")
	for _, filter := range []struct {
		name  string
		apply func()
	}{
		{name: "pairing", apply: func() { desktop.pairingFilter = pairingPaired }},
		{name: "availability", apply: func() { desktop.availabilityFilter = availabilityMissingActive }},
		{name: "tag", apply: func() { desktop.tagFilterKey = sharedKey }},
	} {
		t.Run(filter.name, func(t *testing.T) {
			filter.apply()
			tester.Frame()
			if _, ok := tester.Access("Clear asset filters"); !ok {
				t.Fatalf("clear control was hidden for the single %s filter", filter.name)
			}
			if err := tester.Click("Clear asset filters"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 {
				t.Fatalf("single %s clear did not reset all offered filters", filter.name)
			}
			if _, ok := tester.Access("Clear asset filters"); ok {
				t.Fatalf("clear control remained visible after clearing single %s filter", filter.name)
			}
		})
	}
	desktop.pairingFilter = pairingUnpaired
	desktop.availabilityFilter = availabilityMissingActive
	desktop.tagFilterKey = sharedKey
	tester.Frame()
	if !tester.HasText("No active assets match these filters.") {
		t.Fatalf("no-match state is not rendered safely: %q", tester.Texts())
	}
	if _, ok := tester.Access("Clear asset filters"); !ok {
		t.Fatal("clear control was hidden in the no-match state")
	}
	if err := tester.Click("Clear asset filters"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("4 shown of 4 active") {
		t.Fatalf("no-match clear did not restore SQLite rows: %q", tester.Texts())
	}
}

func TestClearFiltersEmptyRepositoryIsSafe(t *testing.T) {
	isolateConfigDir(t)
	path := filepath.Join(t.TempDir(), "empty repository")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	opened, err := repoapp.New(nil).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := LoadWorkspace(*opened)
	if err != nil {
		t.Fatal(err)
	}
	if len(workspace.Assets) != 0 {
		t.Fatal("empty SQLite fixture unexpectedly loaded assets")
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
	if !tester.HasText("0 shown of 0 active") || !tester.HasText("No image assets in this repository.") {
		t.Fatalf("empty repository state is unsafe: %q", tester.Texts())
	}
	if _, ok := tester.Access("Clear asset filters"); ok {
		t.Fatal("clear control was visible in the empty repository with no filters")
	}
}

func TestClearAssetFiltersRejectsStaleAndUnavailableCallbacks(t *testing.T) {
	pathA, _, _, _ := seedTagFilterRepository(t)
	pathB, _, _, _ := seedTagFilterRepository(t)
	if _, err := repoapp.New(nil).Open(pathA); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	if err := tester.Click(filepath.Base(pathA)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	staleBack := desktop.clearAssetFiltersAction()
	desktop.backToRecent()
	setClearFilterSentinel(desktop)
	assertStaleClearHasNoEffect(t, desktop, staleBack, "Back")
	if desktop.clearAssetFiltersAction() != nil {
		t.Fatal("clear callback was offered while the repository is unavailable")
	}

	desktop.openRepository(pathA)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	loadingCallback := desktop.clearAssetFiltersAction()
	desktop.switchRecentRepository(pathB)
	if !desktop.loading {
		t.Fatal("repository switch did not enter loading state")
	}
	setClearFilterSentinel(desktop)
	assertStaleClearHasNoEffect(t, desktop, loadingCallback, "loading")
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if desktop.workspace.Repository.Path != pathB {
		t.Fatalf("successful switch ended at %q, want %q", desktop.workspace.Repository.Path, pathB)
	}

	successCallback := desktop.clearAssetFiltersAction()
	desktop.switchRecentRepository(pathA)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	setClearFilterSentinel(desktop)
	assertStaleClearHasNoEffect(t, desktop, successCallback, "successful switch")

	badPath := filepath.Join(t.TempDir(), "not a repository")
	if err := os.WriteFile(badPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop.pairingFilter = pairingUnpaired
	desktop.availabilityFilter = availabilityMissingActive
	desktop.tagFilterKey = 1
	failedCallback := desktop.clearAssetFiltersAction()
	desktop.switchRecentRepository(badPath)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if desktop.workspace.Repository.Path != pathA || desktop.loading {
		t.Fatalf("failed switch changed active workspace or remained loading: workspace=%#v loading=%v", desktop.workspace, desktop.loading)
	}
	if desktop.pairingFilter != pairingUnpaired || desktop.availabilityFilter != availabilityMissingActive || desktop.tagFilterKey != 1 {
		t.Fatalf("failed switch changed filter state: pairing=%v availability=%v tag=%d", desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey)
	}
	setClearFilterSentinel(desktop)
	assertStaleClearHasNoEffect(t, desktop, failedCallback, "failed switch")

	closeCallback := desktop.clearAssetFiltersAction()
	desktop.Close()
	setClearFilterSentinel(desktop)
	assertStaleClearHasNoEffect(t, desktop, closeCallback, "close")
}

type clearFilterSentinel struct {
	pairing      assetPairingFilter
	availability assetAvailabilityFilter
	tag          int
	selectedID   int64
	preview      previewViewState
	bitmap       *ui.Bitmap
	requestID    uint64
	workspace    string
	generation   uint64
	loading      bool
	page         workspacePage
	sort         assetSortOrder
}

func setClearFilterSentinel(desktop *Desktop) clearFilterSentinel {
	desktop.pairingFilter = pairingUnpaired
	desktop.availabilityFilter = availabilityMissingActive
	desktop.tagFilterKey = 1
	desktop.selectedID = 987654
	desktop.previewStatus = previewViewState{Kind: previewViewReady}
	return clearFilterSentinel{
		pairing: desktop.pairingFilter, availability: desktop.availabilityFilter, tag: desktop.tagFilterKey,
		selectedID: desktop.selectedID, preview: desktop.previewStatus, bitmap: desktop.previewBitmap,
		requestID: previewRequestID(desktop.preview),
		workspace: workspacePath(desktop.workspace), generation: desktop.generation, loading: desktop.loading,
		page: desktop.page, sort: desktop.assetSort,
	}
}

func workspacePath(workspace *WorkspaceData) string {
	if workspace == nil {
		return ""
	}
	return workspace.Repository.Path
}

func assertStaleClearHasNoEffect(t *testing.T, desktop *Desktop, callback func(), transition string) {
	t.Helper()
	if callback == nil {
		t.Fatalf("no clear callback captured before %s", transition)
	}
	want := setClearFilterSentinel(desktop)
	callback()
	if desktop.pairingFilter != want.pairing || desktop.availabilityFilter != want.availability ||
		desktop.tagFilterKey != want.tag || desktop.selectedID != want.selectedID ||
		desktop.previewStatus != want.preview || desktop.previewBitmap != want.bitmap ||
		previewRequestID(desktop.preview) != want.requestID || workspacePath(desktop.workspace) != want.workspace ||
		desktop.generation != want.generation || desktop.loading != want.loading || desktop.page != want.page ||
		desktop.assetSort != want.sort {
		t.Fatalf("stale clear callback altered state after %s: pairing=%v availability=%v tag=%d selected=%d preview=%+v bitmapRetained=%v request=%d workspace=%q generation=%d loading=%v page=%v sort=%v",
			transition, desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.selectedID,
			desktop.previewStatus, desktop.previewBitmap == want.bitmap, previewRequestID(desktop.preview),
			workspacePath(desktop.workspace), desktop.generation, desktop.loading, desktop.page, desktop.assetSort)
	}
}
