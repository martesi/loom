package nativeui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestCanvasSelectionAvailabilityFilteredOnAssetsEntryCancelsLateRealPreview(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	repoPath, cachedAsset, _ := seedCachedPreviewRepository(t, "canvas availability preview cancellation")
	writePNG(t, filepath.Join(repoPath, "unpaired.png"), color.RGBA{R: 40, G: 180, B: 90, A: 255})
	writePNG(t, filepath.Join(repoPath, "trashed.png"), color.RGBA{R: 180, G: 90, B: 40, A: 255})
	repository, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	images, err := repository.ListImages()
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	var unpairedID, trashedID int64
	for _, item := range images {
		switch filepath.Base(item.FilePath) {
		case "unpaired.png":
			unpairedID = item.ID
		case "trashed.png":
			trashedID = item.ID
		}
		if item.ID == cachedAsset.ID || item.ID == unpairedID {
			x := 20.0
			if item.ID == unpairedID {
				x = 300
			}
			if _, err := repository.DB.Exec(`UPDATE images SET canvas_x = ?, canvas_y = 20 WHERE id = ?`, x, item.ID); err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
		}
	}
	if unpairedID == 0 || trashedID == 0 {
		_ = repository.Close()
		t.Fatalf("fixture IDs missing: unpaired=%d trashed=%d", unpairedID, trashedID)
	}
	if _, err := repository.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (?, ?)`, cachedAsset.ID, trashedID); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	// Remove a registered source before opening the repository. The loaded
	// LibraryRow snapshot must retain this fact while the filter is in use.
	if err := os.Remove(filepath.Join(repoPath, "unpaired.png")); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).TrashImage(repoPath, trashedID); err != nil {
		t.Fatal(err)
	}
	opened, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := LoadWorkspace(*opened)
	if err != nil {
		t.Fatal(err)
	}
	var pairedRow, unpairedRow *service.LibraryRow
	for i := range workspace.Assets {
		row := &workspace.Assets[i]
		if row.ID == cachedAsset.ID {
			pairedRow = row
		}
		if row.ID == unpairedID {
			unpairedRow = row
		}
	}
	if pairedRow == nil || !pairedRow.Paired || pairedRow.Missing || unpairedRow == nil || unpairedRow.Paired || !unpairedRow.Missing {
		t.Fatalf("loaded rows do not preserve trashed-endpoint pairing: %#v", workspace.Assets)
	}
	if len(workspace.Canvas.Images) == 0 {
		t.Fatal("Canvas has no loaded image rows")
	}

	desktop := NewDesktop(nil)
	desktop.workspace = workspace
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	desktop.preview.canvasPosterLookup = skipBackgroundPosterInOrderingTest
	desktop.preview.setRepository(repoPath)()
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()
	var lookedUp struct {
		result service.PreviewResult
		err    error
	}
	lookupDone := make(chan struct{})
	lookupStarted := make(chan int32, 2)
	requestCanceled := make(chan int32, 2)
	releaseFirst := make(chan struct{})
	releaseSecond := make(chan struct{})
	var lookupDoneOnce, releaseFirstOnce, releaseSecondOnce sync.Once
	releaseFirstLookup := func() { releaseFirstOnce.Do(func() { close(releaseFirst) }) }
	releaseSecondLookup := func() { releaseSecondOnce.Do(func() { close(releaseSecond) }) }
	t.Cleanup(releaseFirstLookup)
	t.Cleanup(releaseSecondLookup)
	var calls atomic.Int32
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		call := calls.Add(1)
		result, err := session.Lookup(ctx, request)
		lookupStarted <- call
		if call == 1 {
			lookedUp.result, lookedUp.err = result, err
			lookupDoneOnce.Do(func() { close(lookupDone) })
			<-ctx.Done()
			requestCanceled <- call
			<-releaseFirst
		} else if call == 2 {
			<-ctx.Done()
			requestCanceled <- call
			<-releaseSecond
		}
		return result, err
	}
	clickAssetListItem(t, tester, desktop, pairedRow.ID, pairedRow.FileName)
	select {
	case <-lookupDone:
	case <-time.After(3 * time.Second):
		t.Fatal("real cached preview lookup did not complete")
	}
	if call := <-lookupStarted; call != 1 {
		t.Fatalf("first preview lookup = %d, want 1", call)
	}
	if lookedUp.err != nil || lookedUp.result.Outcome != service.PreviewReady || lookedUp.result.Image == nil {
		t.Fatalf("real cached preview result = outcome %v, image=%t, err=%v", lookedUp.result.Outcome, lookedUp.result.Image != nil, lookedUp.err)
	}
	filterAction := desktop.availabilityFilterAction()
	filterAction(availabilityMissingActive)
	if desktop.selectedID != 0 || desktop.previewStatus.Kind != previewViewIdle {
		t.Fatalf("availability filter did not clear excluded selection: selected=%d preview=%+v", desktop.selectedID, desktop.previewStatus)
	}
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatal(err)
	}
	clickNativeCanvasMode(t, desktop, dispatcher, tester, "edit")
	select {
	case <-requestCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("availability filtering did not cancel its active preview request")
	}
	clickCanvasAsset(t, tester, desktop, pairedRow.ID, pairedRow.FileName)
	if desktop.selectedID != pairedRow.ID {
		t.Fatalf("Canvas selection = %d, want paired asset %d", desktop.selectedID, pairedRow.ID)
	}
	if !desktop.drawerAssetsVisibleOnUI() {
		tester.Key(ui.Cmd, ui.KeyB)
		tester.Frame()
	}
	openCatalogFilters(t, tester)
	if _, floating := tester.AccessByRole(ui.RoleDialog, "Asset filters"); floating {
		chooseAvailabilityFilter(t, tester, availabilityMissingActive)
	} else {
		clickDrawerPaletteControl(t, tester, "Asset status")
		clickDrawerPaletteControl(t, tester, "Missing")
	}
	if desktop.selectedID != pairedRow.ID || !desktop.drawerAssetsVisibleOnUI() ||
		len(desktop.canvasDrawers.assetsSelection) != 0 || slices.Contains(desktop.currentVisibleAssetIDsOnUI(), pairedRow.ID) ||
		desktop.previewStatus.Kind == previewViewReady {
		t.Fatalf("filtered Assets drawer changed the Canvas selection or inherited the excluded row: selected=%d drawer=%v visible=%v rows=%v preview=%+v",
			desktop.selectedID, desktop.canvasDrawers.assetsSelection, desktop.drawerAssetsVisibleOnUI(), desktop.currentVisibleAssetIDsOnUI(), desktop.previewStatus)
	}
	if desktop.previewPixels == nil || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatal("Assets entry did not leave the preview bitmap cleared")
	}
	_, _, requested, closed := desktop.preview.current()
	if requested || closed || calls.Load() != 1 {
		t.Fatalf("availability-filtered selection queued an Assets preview: requested=%v closed=%v calls=%d", requested, closed, calls.Load())
	}

	// Let the canceled real lookup return its cached result while Desktop stays open.
	releaseFirstLookup()
	// The second request is a worker barrier: the single preview goroutine can
	// start it only after it has consumed the canceled first result. The first
	// result must not have queued an unprocessed UI callback.
	// Exercise the retained worker directly so the barrier does not require a
	// standalone Assets page in the Wails-mapped Canvas shell.
	desktop.changePage(assetsPage)
	desktop.selectAsset(pairedRow.ID)
	tester.Frame()
	workerDeadline := time.After(3 * time.Second)
	workerAdvanced := false
	for !workerAdvanced {
		select {
		case call := <-lookupStarted:
			if call != 2 {
				t.Fatalf("worker barrier lookup = %d, want second request", call)
			}
			workerAdvanced = true
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-workerDeadline:
			t.Fatal("preview worker did not advance past the canceled late result")
		}
	}

drainUpdates:
	for {
		select {
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		default:
			break drainUpdates
		}
	}
	if queued := len(dispatcher.updates); queued != 0 {
		t.Fatalf("late result left %d undispatched or unprocessed UI updates", queued)
	}
	if desktop.selectedID != pairedRow.ID || desktop.previewStatus.Kind != previewViewLoading || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatalf("late callback changed state before clearing the barrier selection: selected=%d status=%+v pixel=%v", desktop.selectedID, desktop.previewStatus, desktop.previewPixels.RGBAAt(0, 0))
	}
	desktop.selectAsset(0)
	select {
	case call := <-requestCanceled:
		if call != 2 {
			t.Fatalf("canceled lookup = %d, want worker barrier request 2", call)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clearing selection did not cancel the worker barrier request")
	}
	tester.Frame()
	if desktop.closed || desktop.selectedID != 0 || desktop.previewStatus.Kind != previewViewIdle || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatalf("late result changed cleared state before Close: closed=%v selected=%d status=%+v pixel=%v", desktop.closed, desktop.selectedID, desktop.previewStatus, desktop.previewPixels.RGBAAt(0, 0))
	}
	releaseSecondLookup()
	desktop.Close()
	if err := desktop.preview.wait(context.Background()); err != nil {
		t.Fatalf("drain real preview session: %v", err)
	}
}
