package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/store"
)

func TestClearAssetFiltersRejectsStaleAndUnavailableCallbacks(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	pathA, imagesA, namesA, _ := seedTagFilterRepository(t)
	pathB, imagesB, namesB, _ := seedTagFilterRepository(t)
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
	idA := prepareClearLifecycleSelection(t, desktop, tester, dispatcher, imagesA, namesA)
	assertClearLifecyclePreview(t, desktop, pathA, idA, previewViewReady, false)

	staleBack := desktop.clearAssetFiltersAction()
	backGeneration := desktop.generation
	desktop.backToRecent()
	if desktop.workspace != nil || desktop.generation <= backGeneration || !desktop.loading ||
		desktop.selectedID != 0 || desktop.pairingFilter != pairingAll ||
		desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 ||
		desktop.assetSort != assetsNewestFirst || desktop.previewStatus.Kind != previewViewIdle {
		t.Fatalf("Back did not produce expected state: workspace=%q generation=%d loading=%v selected=%d pairing=%v availability=%v tag=%d sort=%v preview=%+v",
			workspacePath(desktop.workspace), desktop.generation, desktop.loading, desktop.selectedID,
			desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.assetSort, desktop.previewStatus)
	}
	assertClearLifecyclePreview(t, desktop, "", 0, previewViewIdle, false)
	assertStaleClearHasNoEffect(t, desktop, staleBack, "Back")
	if desktop.clearAssetFiltersAction() != nil {
		t.Fatal("clear callback was offered while the repository is unavailable")
	}

	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.openRepository(pathA)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	idA = prepareClearLifecycleSelection(t, desktop, tester, dispatcher, imagesA, namesA)
	assertClearLifecyclePreview(t, desktop, pathA, idA, previewViewReady, false)
	previousWorkspace := desktop.workspace
	previousGeneration := desktop.generation
	loadingPairing, loadingTag := desktop.pairingFilter, desktop.tagFilterKey
	loadingCallback := desktop.clearAssetFiltersAction()
	desktop.switchRecentRepository(pathB)
	if !desktop.loading || desktop.generation <= previousGeneration || desktop.workspace != previousWorkspace ||
		desktop.selectedID != idA || desktop.pairingFilter != loadingPairing ||
		desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != loadingTag ||
		desktop.previewStatus.Kind != previewViewIdle {
		t.Fatalf("loading switch changed retained state: loading=%v generation=%d workspaceSame=%v selected=%d pairing=%v availability=%v tag=%d preview=%+v",
			desktop.loading, desktop.generation, desktop.workspace == previousWorkspace, desktop.selectedID,
			desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.previewStatus)
	}
	assertClearLifecyclePreview(t, desktop, "", 0, previewViewIdle, false)
	tester.Frame()
	if _, ok := tester.Access("Clear asset filters"); ok {
		t.Fatal("clear control remained available while the repository was loading")
	}
	assertStaleClearHasNoEffect(t, desktop, loadingCallback, "loading")
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if workspacePath(desktop.workspace) != pathB || desktop.loading || desktop.selectedID != 0 ||
		desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive ||
		desktop.tagFilterKey != 0 || desktop.assetSort != assetsNewestFirst || desktop.page != assetsPage ||
		desktop.previewStatus.Kind != previewViewIdle {
		t.Fatalf("successful switch state = workspace=%q loading=%v selected=%d pairing=%v availability=%v tag=%d sort=%v page=%v preview=%+v",
			workspacePath(desktop.workspace), desktop.loading, desktop.selectedID, desktop.pairingFilter,
			desktop.availabilityFilter, desktop.tagFilterKey, desktop.assetSort, desktop.page, desktop.previewStatus)
	}
	assertClearLifecyclePreview(t, desktop, pathB, 0, previewViewIdle, false)

	idB := prepareClearLifecycleSelection(t, desktop, tester, dispatcher, imagesB, namesB)
	assertClearLifecyclePreview(t, desktop, pathB, idB, previewViewReady, false)
	successCallback := desktop.clearAssetFiltersAction()
	previousGeneration = desktop.generation
	desktop.switchRecentRepository(pathA)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if workspacePath(desktop.workspace) != pathA || desktop.generation <= previousGeneration || desktop.loading ||
		desktop.selectedID != 0 || desktop.pairingFilter != pairingAll ||
		desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 ||
		desktop.assetSort != assetsNewestFirst || desktop.page != assetsPage ||
		desktop.previewStatus.Kind != previewViewIdle {
		t.Fatalf("successful switch did not reset repository state: workspace=%q generation=%d loading=%v selected=%d pairing=%v availability=%v tag=%d sort=%v page=%v preview=%+v",
			workspacePath(desktop.workspace), desktop.generation, desktop.loading, desktop.selectedID,
			desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey,
			desktop.assetSort, desktop.page, desktop.previewStatus)
	}
	assertClearLifecyclePreview(t, desktop, pathA, 0, previewViewIdle, false)
	assertStaleClearHasNoEffect(t, desktop, successCallback, "successful switch")

	idA = prepareClearLifecycleSelection(t, desktop, tester, dispatcher, imagesA, namesA)
	assertClearLifecyclePreview(t, desktop, pathA, idA, previewViewReady, false)
	badPath := filepath.Join(t.TempDir(), "not a repository")
	if err := os.WriteFile(badPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	failedWorkspace := desktop.workspace
	failedGeneration := desktop.generation
	failedPage, failedSort := desktop.page, desktop.assetSort
	failedBitmap := desktop.previewBitmap
	failedTag := tagFilterKeyForName(t, desktop.tagFilterCatalog, namesA["Shared"])
	failedCallback := desktop.clearAssetFiltersAction()
	desktop.switchRecentRepository(badPath)
	if !desktop.loading || desktop.generation <= failedGeneration || desktop.workspace != failedWorkspace ||
		desktop.selectedID != idA || desktop.pairingFilter != pairingPaired ||
		desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != failedTag ||
		desktop.previewStatus.Kind != previewViewIdle {
		t.Fatalf("failed-switch loading state lost current state: loading=%v generation=%d workspaceSame=%v selected=%d pairing=%v availability=%v tag=%d preview=%+v",
			desktop.loading, desktop.generation, desktop.workspace == failedWorkspace, desktop.selectedID,
			desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.previewStatus)
	}
	assertClearLifecyclePreview(t, desktop, "", 0, previewViewIdle, false)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if desktop.workspace != failedWorkspace || workspacePath(desktop.workspace) != pathA ||
		desktop.generation <= failedGeneration || desktop.loading || desktop.selectedID != idA ||
		desktop.page != failedPage || desktop.assetSort != failedSort ||
		desktop.pairingFilter != pairingPaired || desktop.availabilityFilter != availabilityAllActive ||
		desktop.tagFilterKey != failedTag {
		t.Fatalf("failed switch did not immediately preserve active workspace state: workspace=%q same=%v generation=%d loading=%v selected=%d page=%v sort=%v pairing=%v availability=%v tag=%d",
			workspacePath(desktop.workspace), desktop.workspace == failedWorkspace, desktop.generation,
			desktop.loading, desktop.selectedID, desktop.page, desktop.assetSort, desktop.pairingFilter,
			desktop.availabilityFilter, desktop.tagFilterKey)
	}
	identity, _, _, closed := desktop.preview.current()
	if identity.repository != pathA || identity.imageID != idA || closed {
		t.Fatalf("failed switch did not immediately restore selected preview identity: identity=%#v closed=%v", identity, closed)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	if desktop.workspace != failedWorkspace || workspacePath(desktop.workspace) != pathA || desktop.generation <= failedGeneration ||
		desktop.loading || desktop.selectedID != idA || desktop.page != failedPage || desktop.assetSort != failedSort ||
		desktop.pairingFilter != pairingPaired || desktop.availabilityFilter != availabilityAllActive ||
		desktop.tagFilterKey != failedTag || desktop.previewStatus.Kind != previewViewReady ||
		desktop.previewBitmap == nil || desktop.previewBitmap != failedBitmap {
		t.Fatalf("failed switch did not restore selected cached-preview state: workspace=%q same=%v generation=%d loading=%v selected=%d page=%v sort=%v pairing=%v availability=%v tag=%d preview=%+v bitmapRestored=%v",
			workspacePath(desktop.workspace), desktop.workspace == failedWorkspace, desktop.generation, desktop.loading,
			desktop.selectedID, desktop.page, desktop.assetSort, desktop.pairingFilter,
			desktop.availabilityFilter, desktop.tagFilterKey, desktop.previewStatus, desktop.previewBitmap == failedBitmap)
	}
	assertClearLifecyclePreview(t, desktop, pathA, idA, previewViewReady, false)
	assertStaleClearHasNoEffect(t, desktop, failedCallback, "failed switch")

	desktop.pairingFilter = pairingAll
	desktop.availabilityFilter = availabilityAllActive
	desktop.tagFilterKey = 0
	desktop.selectAsset(0)
	tester.Frame()
	idA = prepareClearLifecycleSelection(t, desktop, tester, dispatcher, imagesA, namesA)
	assertClearLifecyclePreview(t, desktop, pathA, idA, previewViewReady, false)
	closeCallback := desktop.clearAssetFiltersAction()
	closeGeneration := desktop.generation
	closeBitmap := desktop.previewBitmap
	desktop.Close()
	if !desktop.closed || desktop.generation <= closeGeneration || desktop.workspace == nil ||
		workspacePath(desktop.workspace) != pathA || desktop.selectedID != idA ||
		desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive ||
		desktop.tagFilterKey != 0 || desktop.previewBitmap != closeBitmap ||
		desktop.previewStatus.Kind != previewViewReady {
		t.Fatalf("close changed selected preview state: closed=%v generation=%d workspace=%q selected=%d pairing=%v availability=%v tag=%d preview=%+v bitmapRetained=%v",
			desktop.closed, desktop.generation, workspacePath(desktop.workspace), desktop.selectedID,
			desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey,
			desktop.previewStatus, desktop.previewBitmap == closeBitmap)
	}
	assertClearLifecyclePreview(t, desktop, pathA, idA, previewViewReady, true)
	assertStaleClearHasNoEffect(t, desktop, closeCallback, "close")
}

func prepareClearLifecycleSelection(
	t *testing.T,
	desktop *Desktop,
	tester *ui.Tester,
	dispatcher *queuedDispatcher,
	images map[string]store.Image,
	names map[string]string,
) int64 {
	t.Helper()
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
	if desktop.selectedID != asset.ID || desktop.previewBitmap == nil {
		t.Fatalf("fixture did not establish a selected cached preview: selected=%d asset=%d bitmap=%v",
			desktop.selectedID, asset.ID, desktop.previewBitmap != nil)
	}
	return asset.ID
}

func assertClearLifecyclePreview(
	t *testing.T,
	desktop *Desktop,
	repository string,
	assetID int64,
	wantStatus previewViewKind,
	wantClosed bool,
) {
	t.Helper()
	identity, _, requested, closed := desktop.preview.current()
	if identity.repository != repository || identity.imageID != assetID || (!wantClosed && requested) || closed != wantClosed ||
		desktop.previewStatus.Kind != wantStatus {
		t.Fatalf("preview lifecycle state = identity=%#v requested=%v closed=%v status=%+v; want repository=%q asset=%d closed=%v status=%v",
			identity, requested, closed, desktop.previewStatus, repository, assetID, wantClosed, wantStatus)
	}
	if wantStatus == previewViewReady && (desktop.previewPixels == nil || !hasExpectedPreviewBitmap(desktop.previewPixels)) {
		t.Fatal("selected asset does not have the expected cached preview pixels")
	}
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
		requestID: previewRequestID(desktop.preview), workspace: workspacePath(desktop.workspace),
		generation: desktop.generation, loading: desktop.loading, page: desktop.page, sort: desktop.assetSort,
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
