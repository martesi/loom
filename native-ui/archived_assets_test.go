package nativeui

import (
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

type archivedAssetsFixture struct {
	path   string
	images map[string]store.Image
}

func seedArchivedAssetsFixture(t *testing.T, name string) archivedAssetsFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	for index, filename := range []string{
		"active-paired.png", "active-plain.png", "active-missing.png",
		"archived-paired.png", "archived-plain.png", "archived-missing.png", "archived-trashed.png",
	} {
		writePNG(t, filepath.Join(path, filename), color.RGBA{R: uint8(50 + index*20), G: 120, B: 200, A: 255})
	}
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	stored, err := repository.ListImages()
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	images := make(map[string]store.Image, len(stored))
	for _, image := range stored {
		images[filepath.Base(image.FilePath)] = image
	}
	for _, filename := range []string{"archived-paired.png", "archived-plain.png", "archived-missing.png", "archived-trashed.png"} {
		if err := repository.SetArchived(images[filename].ID, true); err != nil {
			_ = repository.Close()
			t.Fatalf("archive %s: %v", filename, err)
		}
	}
	if err := repository.SetTrashed(images["archived-trashed.png"].ID, true); err != nil {
		_ = repository.Close()
		t.Fatalf("trash archived fixture row: %v", err)
	}
	for _, pair := range [][2]string{{"active-paired.png", "active-plain.png"}, {"archived-paired.png", "archived-plain.png"}} {
		if _, err := repository.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (?, ?)`, images[pair[0]].ID, images[pair[1]].ID); err != nil {
			_ = repository.Close()
			t.Fatalf("pair %s and %s: %v", pair[0], pair[1], err)
		}
	}
	for filename, tag := range map[string]string{
		"active-paired.png":   "Shared",
		"active-plain.png":    "Active only",
		"archived-paired.png": "Shared",
		"archived-plain.png":  "Archived only",
	} {
		tagID, err := repository.FindOrCreateTag(tag)
		if err != nil {
			_ = repository.Close()
			t.Fatalf("create tag %q: %v", tag, err)
		}
		if _, err := repository.AddImageTag(images[filename].ID, tagID); err != nil {
			_ = repository.Close()
			t.Fatalf("tag %s with %q: %v", filename, tag, err)
		}
	}
	canonicalPath := repository.Path
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"active-missing.png", "archived-missing.png"} {
		if err := os.Remove(filepath.Join(canonicalPath, filename)); err != nil {
			t.Fatalf("remove missing fixture %s: %v", filename, err)
		}
	}
	return archivedAssetsFixture{path: canonicalPath, images: images}
}

func TestNativeAssetsStatusSelectorDefaultsToActive(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedArchivedAssetsFixture(t, "status selector")
	workspace, err := LoadWorkspace(repoapp.Repository{Path: fixture.path, Name: "Status selector"})
	if err != nil {
		t.Fatal(err)
	}
	assertLibraryRowNames(t, workspace.Assets, "active-missing.png", "active-paired.png", "active-plain.png")
	assertLibraryRowNames(t, workspace.ArchivedAssets, "archived-missing.png", "archived-paired.png", "archived-plain.png")
	for _, row := range workspace.Assets {
		if row.Archived || row.Trashed {
			t.Fatalf("active snapshot contains an archived or trashed row: %+v", row)
		}
	}
	for _, row := range workspace.ArchivedAssets {
		if !row.Archived || row.Trashed {
			t.Fatalf("archived snapshot contains a non-archived or trashed row: %+v", row)
		}
	}
	if !rowForName(workspace.Assets, "active-missing.png").Missing || !rowForName(workspace.ArchivedAssets, "archived-missing.png").Missing {
		t.Fatal("missing active or archived files were dropped from their loaded snapshots")
	}
	if !rowForName(workspace.Assets, "active-paired.png").Paired || !rowForName(workspace.ArchivedAssets, "archived-paired.png").Paired {
		t.Fatal("pairing metadata is missing from an active or archived row")
	}
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(newQueuedDispatcher())
	desktop.workspace = workspace
	desktop.page = canvasPage
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(workspace.Assets)
	desktop.assetTagFilterCatalog = desktop.tagFilterCatalog
	desktop.rebuildAssetOrder()
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()
	openCatalogFilters(t, tester)
	assertMountedAssetStatus(t, tester, assetStatusActive)
	assertVisibleAssetNames(t, tester, fixture, "active-missing.png", "active-paired.png", "active-plain.png")
	for _, name := range []string{"archived-missing.png", "archived-paired.png", "archived-plain.png", "archived-trashed.png"} {
		if found, _ := hasAssetButton(tester, fixture, name); found {
			t.Fatalf("Active snapshot rendered %q", name)
		}
	}

	if _, floating := tester.AccessNamed("Filter assets"); floating {
		desktop.assetSortAction()(assetsNameAscending)
		tester.Frame()
	} else {
		chooseAssetSortWithKeyboard(t, tester, assetsNameAscending)
	}
	assertCatalogRowsInOrder(t, tester, "active-missing.png", "active-paired.png", "active-plain.png")
	activeTagKey := tagFilterKeyForName(t, desktop.tagFilterCatalog, "Active only")
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		// The floating drawer has multi-tag chips; exercise snapshot-specific
		// single-tag state directly without conflating the two stores.
		desktop.tagFilterAction()(activeTagKey)
		tester.Frame()
	} else {
		chooseAssetTagWithKeyboard(t, tester, desktop, desktop.tagFilterCatalog, "Active only")
	}
	if desktop.tagFilterKey != activeTagKey || !tester.HasText("1 asset") {
		t.Fatalf("active tag filter key/count = %d/%q, want %d and one row", desktop.tagFilterKey, tester.Texts(), activeTagKey)
	}

	activeRow := rowForName(workspace.Assets, "active-plain.png")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(activeRow.ID, activeRow.FileName))
	staleStatusAction := desktop.assetStatusAction()
	staleSelectAction := desktop.selectAssetActionOnUI()
	chooseAssetStatusWithKeyboard(t, tester, assetStatusArchived)
	staleStatusAction(assetStatusActive)
	staleSelectAction(activeRow.ID)
	if desktop.assetStatus != assetStatusArchived || desktop.selectedID != 0 || len(desktop.canvasDrawers.assetsSelection) != 0 {
		t.Fatalf("mode switch or stale callbacks retained state: status=%v selection=%d drawer=%v", desktop.assetStatus, desktop.selectedID, desktop.canvasDrawers.assetsSelection)
	}
	assertMountedAssetStatus(t, tester, assetStatusArchived)
	assertVisibleAssetNames(t, tester, fixture, "archived-missing.png", "archived-paired.png", "archived-plain.png")
	if desktop.assetTagFilterKey != 0 || desktop.tagFilterKey != activeTagKey {
		t.Fatalf("status switch crossed tag keys: view=%d active palette=%d", desktop.assetTagFilterKey, desktop.tagFilterKey)
	}
	tagFilterKeyForName(t, desktop.assetTagFilterCatalog, "Archived only")
	for _, option := range desktop.assetTagFilterCatalog.options {
		if option.name == "Active only" {
			t.Fatal("Archived tag catalog retained the Active only option")
		}
	}

	chooseArchivedAssetTagWithKeyboard(t, tester, desktop, "Archived only")
	if !tester.HasText("1 asset") || !hasVisibleAsset(tester, fixture, "archived-plain.png") {
		t.Fatalf("archived tag filter did not use archived rows: %q", tester.Texts())
	}

	if _, floating := tester.AccessNamed("Filter assets"); floating {
		desktop.tagFilterAction()(0)
		tester.Frame()
	} else {
		clickDrawerPaletteControl(t, tester, "Remove tag filter: Archived only")
	}
	choosePairingFilter(t, tester, pairingPaired)
	if !tester.HasText("2 assets") || !hasVisibleAsset(tester, fixture, "archived-paired.png") ||
		!hasVisibleAsset(tester, fixture, "archived-plain.png") || hasVisibleAsset(tester, fixture, "archived-missing.png") {
		t.Fatalf("archived pairing filter mismatch: %q", tester.Texts())
	}
	choosePairingFilter(t, tester, pairingAll)
	assertCatalogRowsInOrder(t, tester, "archived-missing.png", "archived-paired.png", "archived-plain.png")
	chooseAssetStatusWithKeyboard(t, tester, assetStatusActive)
	if !tester.HasText("1 asset") || !hasVisibleAsset(tester, fixture, "active-plain.png") ||
		hasVisibleAsset(tester, fixture, "active-paired.png") {
		t.Fatalf("switching back to Active did not restore its tag key: %q", tester.Texts())
	}
	freshWorkspace, err := LoadWorkspace(repoapp.Repository{Path: fixture.path, Name: "Status selector"})
	if err != nil {
		t.Fatal(err)
	}
	assertLibraryRowNames(t, freshWorkspace.ArchivedAssets, "archived-missing.png", "archived-paired.png", "archived-plain.png")
}

func TestNativeAssetsLoadRequiresBothSnapshotsAndHonorsArchivedCancellation(t *testing.T) {
	fixture := seedArchivedAssetsFixture(t, "atomic workspace load")
	repository := repoapp.Repository{Path: fixture.path, Name: "atomic workspace load"}
	loadErr := errors.New("archived query failed")
	var statuses []string
	workspace, err := loadWorkspaceContext(context.Background(), repository, func(_ context.Context, _ string, query service.LibraryQuery) ([]service.LibraryRow, error) {
		statuses = append(statuses, query.Status)
		if query.Status == "active" {
			return []service.LibraryRow{{ID: 1}}, nil
		}
		return []service.LibraryRow{{ID: 2}}, loadErr
	}, func(string) (*service.Viewport, error) { return nil, nil })
	if workspace != nil || !errors.Is(err, loadErr) || len(statuses) != 2 || statuses[0] != "active" || statuses[1] != "archived" {
		t.Fatalf("workspace after archived load failure = %#v, err=%v statuses=%v", workspace, err, statuses)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	archivedStarted := make(chan struct{})
	var archivedGate sync.Once
	loadDone := make(chan struct {
		workspace *WorkspaceData
		err       error
	}, 1)
	go func() {
		workspace, err := loadWorkspaceContext(ctx, repository, func(ctx context.Context, path string, query service.LibraryQuery) ([]service.LibraryRow, error) {
			return service.ListImagesContextWithAfterStat(ctx, path, query, func(ctx context.Context, _ string, _ os.FileInfo, _ error) {
				if query.Status == "archived" {
					archivedGate.Do(func() {
						close(archivedStarted)
						<-ctx.Done()
					})
				}
			})
		}, func(string) (*service.Viewport, error) { return nil, nil })
		loadDone <- struct {
			workspace *WorkspaceData
			err       error
		}{workspace: workspace, err: err}
	}()
	select {
	case <-archivedStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("workspace loader did not start the archived query")
	}
	cancel()
	select {
	case result := <-loadDone:
		if result.workspace != nil || !errors.Is(result.err, context.Canceled) {
			t.Fatalf("canceled archived load published data: workspace=%#v err=%v", result.workspace, result.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("workspace load did not stop after archived-query cancellation")
	}
}

func TestNativeAssetsStatusRejectsLatePreviewAndResetsOnBackAndClose(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedArchivedAssetsFixture(t, "preview status fence")
	workspace, err := LoadWorkspace(repoapp.Repository{Path: fixture.path, Name: "preview status fence"})
	if err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.workspace = workspace
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(workspace.Assets)
	desktop.assetTagFilterCatalog = desktop.tagFilterCatalog
	desktop.rebuildAssetOrder()
	desktop.preview.openSession = func(string) (desktopPreviewSession, error) { return newFakePreviewSession(nil), nil }
	desktop.preview.platformState = func() (previewViewKind, bool) { return previewViewLoading, true }
	started := make(chan struct{})
	canceled := make(chan struct{})
	desktop.preview.lookup = func(ctx context.Context, _ desktopPreviewSession, _ service.PreviewRequest) (service.PreviewResult, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return service.PreviewResult{}, ctx.Err()
	}
	desktop.runOnUI(func() { desktop.deferUIEffect(desktop.preview.setRepository(fixture.path)) })
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()
	activeRow := rowForName(workspace.Assets, "active-paired.png")
	desktop.selectAsset(activeRow.ID)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("preview lookup did not start for the selected active asset")
	}
	identity, _, requested, _ := desktop.preview.current()
	if !requested || identity.assetStatusVersion != desktop.assetStatusVersion {
		t.Fatalf("preview identity does not match the active snapshot: %+v requested=%t", identity, requested)
	}
	desktop.previewPixels.Set(0, 0, color.RGBA{G: 220, A: 255})
	if _, mounted := tester.AccessNamed("Asset status"); mounted {
		chooseAssetStatusWithKeyboard(t, tester, assetStatusArchived)
	} else {
		// Directly exercise the shared status/version fence; the shipped chip
		// is separately exercised in the mounted floating drawer.
		desktop.assetStatusAction()(assetStatusArchived)
		tester.Frame()
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("status change did not cancel the active preview lookup")
	}
	desktop.runOnUI(func() {
		desktop.applyPreviewOnUI(identity, service.PreviewResult{
			ImageID: identity.imageID, IsVideo: identity.isVideo, Tier: identity.tier,
			Image: image.NewUniform(color.RGBA{R: 255, A: 255}),
		}, nil, previewViewReady)
	})
	if desktop.previewStatus.Kind != previewViewIdle || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatalf("late active preview published into Archived mode: status=%+v pixel=%v", desktop.previewStatus, desktop.previewPixels.RGBAAt(0, 0))
	}
	desktop.runOnUI(desktop.clearWorkspaceForRecent)
	if desktop.assetStatus != assetStatusActive || desktop.workspace != nil {
		t.Fatalf("Back did not reset the Assets status: mode=%v workspace=%#v", desktop.assetStatus, desktop.workspace)
	}
	desktop.runOnUI(func() {
		desktop.workspace = workspace
		desktop.setAssetStatusOnUI(assetStatusArchived)
	})
	desktop.Close()
	if desktop.assetStatus != assetStatusActive || desktop.assetStatusVersion == 0 {
		t.Fatalf("Close did not reset the Assets status: mode=%v version=%d", desktop.assetStatus, desktop.assetStatusVersion)
	}
}

func assertMountedAssetStatus(t *testing.T, tester *ui.Tester, want assetStatusMode) {
	t.Helper()
	openCatalogFilters(t, tester)
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		chip, found := tester.AccessByRole(ui.RoleToggleButton, want.label())
		if !found || !chip.Checked || !tester.HasText("3 assets") {
			t.Fatalf("expected %s checked and three rows: %q", want.label(), tester.Texts())
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		return
	}
	status, found := tester.AccessNamed("Asset status")
	if !found || status.Value != want.label() || !tester.HasText("3 assets") {
		t.Fatalf("expected %s selected and three rows: %q", want.label(), tester.Texts())
	}
}

func chooseAssetStatusWithKeyboard(t *testing.T, tester *ui.Tester, status assetStatusMode) {
	t.Helper()
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		openCatalogFilters(t, tester)
		if err := tester.Focus(status.label()); err != nil {
			t.Fatal(err)
		}
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		clickDrawerPaletteControl(t, tester, "Close filters")
		return
	}
	if err := tester.Click("Asset status"); err != nil {
		t.Fatal(err)
	}
	if status == assetStatusArchived {
		tester.Key(0, ui.KeyDown)
	} else {
		tester.Key(0, ui.KeyHome)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
}

func chooseAssetSortWithKeyboard(t *testing.T, tester *ui.Tester, order assetSortOrder) {
	t.Helper()
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	steps := map[assetSortOrder]int{
		assetsNewestFirst: 0, assetsOldestFirst: 1, assetsNameAscending: 2, assetsNameDescending: 3,
	}[order]
	tester.Key(0, ui.KeyHome)
	for range steps {
		tester.Key(0, ui.KeyDown)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
}

func choosePairingFilter(t *testing.T, tester *ui.Tester, filter assetPairingFilter) {
	t.Helper()
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		chooseFloatingFilterChip(t, tester, "Relationships", filter.label())
		return
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	switch filter {
	case pairingPaired:
		tester.Key(0, ui.KeyDown)
	case pairingUnpaired:
		tester.Key(0, ui.KeyEnd)
	default:
		tester.Key(0, ui.KeyHome)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
}

func chooseAvailabilityFilter(t *testing.T, tester *ui.Tester, filter assetAvailabilityFilter) {
	t.Helper()
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		label := "All"
		if filter == availabilityMissingActive {
			label = "No source"
		}
		if filter == availabilityPresent {
			label = "Has source"
		}
		chooseFloatingFilterChip(t, tester, "Source availability", label)
		return
	}
	if err := tester.Click("Source availability"); err != nil {
		t.Fatal(err)
	}
	if filter == availabilityMissingActive {
		tester.Key(0, ui.KeyDown)
	} else {
		tester.Key(0, ui.KeyHome)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
}

func chooseArchivedAssetTagWithKeyboard(t *testing.T, tester *ui.Tester, desktop *Desktop, name string) {
	t.Helper()
	key := tagFilterKeyForName(t, desktop.assetTagFilterCatalog, name)
	if _, floating := tester.AccessNamed("Filter assets"); floating {
		desktop.tagFilterAction()(key)
		tester.Frame()
		if desktop.assetTagFilterKey != key {
			t.Fatalf("archived tag key = %d, want %d", desktop.assetTagFilterKey, key)
		}
		return
	}
	if err := tester.Click("Asset tags"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyHome)
	for range key {
		tester.Key(0, ui.KeyDown)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	control, found := tester.AccessNamed("Asset tags")
	if !found || control.Value != desktop.assetTagFilterCatalog.labelForKey(key) || desktop.assetTagFilterKey != key {
		t.Fatalf("archived tag filter selection = %#v found=%t key=%d want=%d", control, found, desktop.assetTagFilterKey, key)
	}
}

func assertLibraryRowNames(t *testing.T, rows []service.LibraryRow, names ...string) {
	t.Helper()
	want := make(map[string]bool, len(names))
	for _, name := range names {
		want[name] = true
	}
	got := make(map[string]bool, len(rows))
	for _, row := range rows {
		got[row.FileName] = true
	}
	if len(got) != len(want) {
		t.Fatalf("snapshot row names = %v, want %v", sortedMapKeys(got), sortedMapKeys(want))
	}
	for name := range want {
		if !got[name] {
			t.Fatalf("snapshot row names = %v, missing %q", sortedMapKeys(got), name)
		}
	}
}

func rowForName(rows []service.LibraryRow, name string) service.LibraryRow {
	for _, row := range rows {
		if row.FileName == name {
			return row
		}
	}
	return service.LibraryRow{}
}

func assertVisibleAssetNames(t *testing.T, tester *ui.Tester, fixture archivedAssetsFixture, names ...string) {
	t.Helper()
	want := make(map[string]bool, len(names))
	for _, name := range names {
		want[name] = true
	}
	for name, image := range fixture.images {
		_, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(image.ID, name))
		if found != want[name] {
			t.Errorf("asset row %q visible=%t, want %t", name, found, want[name])
		}
	}
}

func hasAssetButton(tester *ui.Tester, fixture archivedAssetsFixture, name string) (bool, int64) {
	image, found := fixture.images[name]
	if !found {
		return false, 0
	}
	_, visible := tester.AccessByRole(ui.RoleButton, assetListItemLabel(image.ID, name))
	return visible, image.ID
}

func hasVisibleAsset(tester *ui.Tester, fixture archivedAssetsFixture, name string) bool {
	visible, _ := hasAssetButton(tester, fixture, name)
	return visible
}

func sortedMapKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
