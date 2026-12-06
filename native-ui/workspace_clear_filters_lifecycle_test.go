package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/store"
)

func TestClearAssetFiltersRejectsStaleCallbacksByLifecycle(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	for _, transition := range []string{"Back", "SwitchLoading", "SwitchSuccess", "SwitchFailure", "Close"} {
		t.Run(transition, func(t *testing.T) {
			fixture := newClearLifecycleFixture(t)
			desktop, tester := fixture.desktop, fixture.tester
			idA := fixture.selectCachedPreview(t, fixture.pathA, fixture.imagesA, fixture.namesA)
			assertClearLifecyclePreview(t, desktop, fixture.pathA, idA, previewViewReady, false)
			callback := desktop.clearAssetFiltersAction()
			if callback == nil {
				t.Fatal("clear callback was unavailable before lifecycle transition")
			}

			switch transition {
			case "Back":
				generation := desktop.generation
				sortBefore := desktop.assetSort
				desktop.backToRecent()
				if desktop.workspace == nil || desktop.generation <= generation || !desktop.loading ||
					desktop.selectedID != idA || desktop.pairingFilter != pairingPaired ||
					desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != fixture.sharedTagA ||
					desktop.assetSort != sortBefore || desktop.previewStatus.Kind != previewViewReady {
					t.Fatalf("Back state: workspace=%q generation=%d loading=%v selected=%d pairing=%v availability=%v tag=%d sort=%v preview=%+v",
						workspacePath(desktop.workspace), desktop.generation, desktop.loading, desktop.selectedID,
						desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.assetSort, desktop.previewStatus)
				}
				assertClearLifecyclePreview(t, desktop, fixture.pathA, idA, previewViewReady, false)
				for desktop.loading {
					awaitUpdate(t, fixture.dispatcher)()
				}
				if desktop.workspace != nil || desktop.selectedID != 0 || desktop.pairingFilter != pairingAll ||
					desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 ||
					desktop.assetSort != assetsNewestFirst || desktop.previewStatus.Kind != previewViewIdle {
					t.Fatalf("completed Back state: workspace=%q selected=%d pairing=%v availability=%v tag=%d sort=%v preview=%+v",
						workspacePath(desktop.workspace), desktop.selectedID, desktop.pairingFilter,
						desktop.availabilityFilter, desktop.tagFilterKey, desktop.assetSort, desktop.previewStatus)
				}

			case "SwitchLoading":
				previousWorkspace := desktop.workspace
				generation := desktop.generation
				desktop.switchRecentRepository(fixture.pathB)
				if !desktop.loading || desktop.generation <= generation || desktop.workspace != previousWorkspace ||
					desktop.selectedID != idA || desktop.pairingFilter != pairingPaired ||
					desktop.availabilityFilter != availabilityAllActive ||
					desktop.tagFilterKey != fixture.sharedTagA || desktop.previewStatus.Kind != previewViewReady {
					t.Fatalf("loading state: loading=%v generation=%d workspaceSame=%v selected=%d pairing=%v availability=%v tag=%d preview=%+v",
						desktop.loading, desktop.generation, desktop.workspace == previousWorkspace, desktop.selectedID,
						desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.previewStatus)
				}
				assertClearLifecyclePreview(t, desktop, fixture.pathA, idA, previewViewReady, false)
				tester.Frame()
				if _, ok := tester.Access("Clear asset filters"); ok {
					t.Fatal("clear control remained available while repository was loading")
				}
				// Probe the captured callback before the queued load outcome is drained.

			case "SwitchSuccess":
				generation := desktop.generation
				desktop.switchRecentRepository(fixture.pathB)
				awaitDesktopWorkspace(t, desktop, fixture.dispatcher)
				if workspacePath(desktop.workspace) != fixture.pathB || desktop.generation <= generation || desktop.loading ||
					desktop.selectedID != 0 || desktop.pairingFilter != pairingAll ||
					desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 ||
					desktop.assetSort != assetsNewestFirst || desktop.page != assetsPage ||
					desktop.previewStatus.Kind != previewViewIdle {
					t.Fatalf("successful switch state: workspace=%q generation=%d loading=%v selected=%d pairing=%v availability=%v tag=%d sort=%v page=%v preview=%+v",
						workspacePath(desktop.workspace), desktop.generation, desktop.loading, desktop.selectedID,
						desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey,
						desktop.assetSort, desktop.page, desktop.previewStatus)
				}
				assertClearLifecyclePreview(t, desktop, fixture.pathB, 0, previewViewIdle, false)

			case "SwitchFailure":
				previousWorkspace := desktop.workspace
				generation := desktop.generation
				page, sort := desktop.page, desktop.assetSort
				bitmap := desktop.previewBitmap
				badPath := filepath.Join(t.TempDir(), "not a repository")
				if err := os.WriteFile(badPath, []byte("not a directory"), 0o600); err != nil {
					t.Fatal(err)
				}
				desktop.switchRecentRepository(badPath)
				if !desktop.loading || desktop.generation <= generation || desktop.workspace != previousWorkspace ||
					desktop.selectedID != idA || desktop.pairingFilter != pairingPaired ||
					desktop.availabilityFilter != availabilityAllActive ||
					desktop.tagFilterKey != fixture.sharedTagA || desktop.previewStatus.Kind != previewViewReady {
					t.Fatalf("failed-switch loading state: loading=%v generation=%d workspaceSame=%v selected=%d pairing=%v availability=%v tag=%d preview=%+v",
						desktop.loading, desktop.generation, desktop.workspace == previousWorkspace, desktop.selectedID,
						desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.previewStatus)
				}
				assertClearLifecyclePreview(t, desktop, fixture.pathA, idA, previewViewReady, false)
				awaitDesktopWorkspace(t, desktop, fixture.dispatcher)
				if desktop.workspace != previousWorkspace || workspacePath(desktop.workspace) != fixture.pathA ||
					desktop.generation <= generation || desktop.loading || desktop.selectedID != idA ||
					desktop.page != page || desktop.assetSort != sort || desktop.pairingFilter != pairingPaired ||
					desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != fixture.sharedTagA {
					t.Fatalf("failed switch did not preserve active state: workspace=%q same=%v generation=%d loading=%v selected=%d page=%v sort=%v pairing=%v availability=%v tag=%d",
						workspacePath(desktop.workspace), desktop.workspace == previousWorkspace, desktop.generation,
						desktop.loading, desktop.selectedID, desktop.page, desktop.assetSort, desktop.pairingFilter,
						desktop.availabilityFilter, desktop.tagFilterKey)
				}
				identity, _, _, closed := desktop.preview.current()
				if identity.repository != fixture.pathA || identity.imageID != idA || closed {
					t.Fatalf("failed switch did not restore preview identity: identity=%#v closed=%v", identity, closed)
				}
				waitDesktopPreview(t, desktop, fixture.dispatcher, tester, previewViewReady)
				if desktop.previewBitmap != bitmap {
					t.Fatal("failed switch did not retain the preview bitmap")
				}
				assertClearLifecyclePreview(t, desktop, fixture.pathA, idA, previewViewReady, false)

			case "Close":
				generation := desktop.generation
				bitmap := desktop.previewBitmap
				desktop.Close()
				if !desktop.closed || desktop.generation <= generation || workspacePath(desktop.workspace) != fixture.pathA ||
					desktop.selectedID != idA || desktop.pairingFilter != pairingAll ||
					desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 ||
					desktop.previewBitmap != bitmap || desktop.previewStatus.Kind != previewViewReady {
					t.Fatalf("close state: closed=%v generation=%d workspace=%q selected=%d pairing=%v availability=%v tag=%d bitmapRetained=%v preview=%+v",
						desktop.closed, desktop.generation, workspacePath(desktop.workspace), desktop.selectedID,
						desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey,
						desktop.previewBitmap == bitmap, desktop.previewStatus)
				}
				assertClearLifecyclePreview(t, desktop, fixture.pathA, idA, previewViewReady, true)
			}

			// The captured callback is the final action. The probe sets only
			// nondefault filter sentinels; it does not replace transition state.
			assertStaleClearHasNoEffect(t, desktop, callback, transition)
		})
	}
}

type clearLifecycleFixture struct {
	desktop    *Desktop
	dispatcher *queuedDispatcher
	tester     *ui.Tester
	pathA      string
	pathB      string
	imagesA    map[string]store.Image
	namesA     map[string]string
	sharedTagA int
}

func newClearLifecycleFixture(t *testing.T) clearLifecycleFixture {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	isolateConfigDir(t)
	pathA, imagesA, namesA, _ := seedTagFilterRepository(t)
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
	sharedTagA := tagFilterKeyForName(t, desktop.tagFilterCatalog, namesA["Shared"])
	return clearLifecycleFixture{
		desktop: desktop, dispatcher: dispatcher, tester: tester,
		pathA: pathA, pathB: pathB, imagesA: imagesA, namesA: namesA, sharedTagA: sharedTagA,
	}
}

func (fixture clearLifecycleFixture) selectCachedPreview(t *testing.T, path string, images map[string]store.Image, names map[string]string) int64 {
	t.Helper()
	if path != fixture.pathA && path != fixture.pathB {
		t.Fatalf("unexpected fixture repository %q", path)
	}
	prepareClearLifecycleSelection(t, fixture.desktop, fixture.tester, fixture.dispatcher, images, names)
	return images["tie-a.png"].ID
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
	clickAssetListItem(t, tester, desktop, asset.ID, filepath.Base(asset.FilePath))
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
	pixels       []byte
	requestID    uint64
	identity     previewIdentity
	requested    bool
	closed       bool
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
	identity, _, requested, closed := desktop.preview.current()
	return clearFilterSentinel{
		pairing: desktop.pairingFilter, availability: desktop.availabilityFilter, tag: desktop.tagFilterKey,
		selectedID: desktop.selectedID, preview: desktop.previewStatus, bitmap: desktop.previewBitmap,
		pixels: previewPixelsSnapshot(desktop), requestID: previewRequestID(desktop.preview), identity: identity,
		requested: requested, closed: closed, workspace: workspacePath(desktop.workspace),
		generation: desktop.generation, loading: desktop.loading, page: desktop.page, sort: desktop.assetSort,
	}
}

func previewPixelsSnapshot(desktop *Desktop) []byte {
	if desktop.previewPixels == nil {
		return nil
	}
	return append([]byte(nil), desktop.previewPixels.Pix...)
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
	identity, _, requested, closed := desktop.preview.current()
	if desktop.pairingFilter != want.pairing || desktop.availabilityFilter != want.availability ||
		desktop.tagFilterKey != want.tag || desktop.selectedID != want.selectedID ||
		desktop.previewStatus != want.preview || desktop.previewBitmap != want.bitmap ||
		!bytes.Equal(previewPixelsSnapshot(desktop), want.pixels) || identity != want.identity ||
		requested != want.requested || closed != want.closed ||
		previewRequestID(desktop.preview) != want.requestID || workspacePath(desktop.workspace) != want.workspace ||
		desktop.generation != want.generation || desktop.loading != want.loading || desktop.page != want.page ||
		desktop.assetSort != want.sort {
		t.Fatalf("stale clear callback altered state after %s: pairing=%v availability=%v tag=%d selected=%d preview=%+v bitmapRetained=%v request=%d workspace=%q generation=%d loading=%v page=%v sort=%v",
			transition, desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey, desktop.selectedID,
			desktop.previewStatus, desktop.previewBitmap == want.bitmap, previewRequestID(desktop.preview),
			workspacePath(desktop.workspace), desktop.generation, desktop.loading, desktop.page, desktop.assetSort)
	}
}
