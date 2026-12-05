package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestAssetSortStableIndexesAndKeepsUndatedRowsInSnapshotOrder(t *testing.T) {
	assets := []service.LibraryRow{
		{ID: 1, CreatedAt: "2022-01-01T00:00:00.000Z"},
		{ID: 2, CreatedAt: "2021-01-01T00:00:00.000Z"},
		{ID: 3, CreatedAt: "2021-01-01T00:00:00.000Z"},
		{ID: 4, CreatedAt: "not-a-supported-timestamp"},
	}
	newest, hasUndated := indexAssetsByCreatedAt(assets, assetsNewestFirst)
	if !hasUndated || !equalIntSlice(newest, []int{0, 1, 2, 3}) {
		t.Fatalf("newest indexes = %v, undated=%v", newest, hasUndated)
	}
	oldest, hasUndated := indexAssetsByCreatedAt(assets, assetsOldestFirst)
	if !hasUndated || !equalIntSlice(oldest, []int{1, 2, 0, 3}) {
		t.Fatalf("oldest indexes = %v, undated=%v", oldest, hasUndated)
	}
	if assets[0].ID != 1 || assets[1].ID != 2 || assets[2].ID != 3 || assets[3].ID != 4 {
		t.Fatalf("sorting mutated the source snapshot: %#v", assets)
	}
}

func TestAssetNameSortStableIndexesWithDeterministicCollation(t *testing.T) {
	for _, fixture := range []struct {
		label string
		order assetSortOrder
	}{
		{label: "Name A to Z", order: assetsNameAscending},
		{label: "Name Z to A", order: assetsNameDescending},
	} {
		if order, ok := parseAssetSortOrder(fixture.label); !ok || order != fixture.order || order.label() != fixture.label {
			t.Fatalf("sort label %q parsed as %v, valid=%v", fixture.label, order, ok)
		}
	}
	fixtures := []struct {
		name       string
		filenames  []string
		ascending  []int
		descending []int
	}{
		{name: "numeric lexical order", filenames: []string{"item2", "item10"}, ascending: []int{1, 0}, descending: []int{0, 1}},
		{name: "case", filenames: []string{"A", "a"}, ascending: []int{1, 0}, descending: []int{0, 1}},
		{name: "accent", filenames: []string{"café", "cafe"}, ascending: []int{1, 0}, descending: []int{0, 1}},
		{name: "punctuation", filenames: []string{"file", "!file"}, ascending: []int{1, 0}, descending: []int{0, 1}},
		{name: "canonical equivalents are stable ties", filenames: []string{"é", "e\u0301"}, ascending: []int{0, 1}, descending: []int{0, 1}},
		{name: "duplicate names are stable ties", filenames: []string{"same", "same"}, ascending: []int{0, 1}, descending: []int{0, 1}},
		{name: "empty filename", filenames: []string{"file", ""}, ascending: []int{1, 0}, descending: []int{0, 1}},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			assets := make([]service.LibraryRow, len(fixture.filenames))
			for index, filename := range fixture.filenames {
				assets[index].FileName = filename
			}
			original := append([]service.LibraryRow(nil), assets...)
			ascending, hasUndated := indexAssetsByName(assets, assetsNameAscending)
			if hasUndated || !equalIntSlice(ascending, fixture.ascending) {
				t.Fatalf("ascending indexes=%v, undated=%v, want %v", ascending, hasUndated, fixture.ascending)
			}
			descending, hasUndated := indexAssetsByName(assets, assetsNameDescending)
			if hasUndated || !equalIntSlice(descending, fixture.descending) {
				t.Fatalf("descending indexes=%v, undated=%v, want %v", descending, hasUndated, fixture.descending)
			}
			for index := range assets {
				if assets[index].FileName != original[index].FileName {
					t.Fatal("name sorting mutated the source snapshot")
				}
			}
		})
	}
	if indexes, undated := indexAssetsByName(nil, assetsNameAscending); len(indexes) != 0 || undated {
		t.Fatalf("empty snapshot order = %v, undated=%v", indexes, undated)
	}
	if _, hasUndated := indexAssetsByCreatedAt([]service.LibraryRow{{CreatedAt: "not-canonical"}}, assetsNewestFirst); !hasUndated {
		t.Fatal("chronological mode did not identify the synthetic undated row")
	}
}

func TestNativeAssetsSortUsesLoadedSQLiteSnapshotAndPreservesSelection(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	application := repoapp.New(nil)
	if _, err := application.Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatalf("open Recent repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if !tester.HasText("5 shown of 5 active") || !tester.HasText("Some timestamps are not canonical UTC values") {
		t.Fatalf("active snapshot count missing: %q", tester.Texts())
	}
	tieFirst, tieSecond := "tie-a.png", "tie-b.png"
	if images[tieFirst].ID < images[tieSecond].ID {
		tieFirst, tieSecond = tieSecond, tieFirst
	}
	// The SQLite snapshot breaks equal created_at values by descending ID;
	// stable oldest/newest sorts retain that tie order in both directions.
	assertAssetNamesInOrder(t, tester, "newest.png", tieFirst, tieSecond, "oldest.png", "undated.png")

	trigger, ok := tester.Access("Asset sort")
	if !ok || trigger.HasPopup != ui.PopupListBox || trigger.Expanded {
		t.Fatalf("Asset sort accessible control = %#v, found=%v", trigger, ok)
	}
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	trigger, ok = tester.Access("Asset sort")
	if !ok || !trigger.Expanded {
		t.Fatalf("Asset sort popup did not open: %#v, found=%v", trigger, ok)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	trigger, ok = tester.Access("Asset sort")
	if !ok || trigger.Expanded || !tester.Focused("Asset sort") {
		t.Fatalf("Escape did not dismiss sort popup and retain focus: %#v", trigger)
	}
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	popup, ok := tester.AccessByRole(ui.RoleListBox, "")
	if !ok || popup.Bounds.W <= 0 || popup.Bounds.H <= 0 {
		t.Fatalf("open sort popup bounds = %#v, found=%v", popup, ok)
	}
	const outsideX, outsideY = float32(1000), float32(700)
	if outsideX >= popup.Bounds.X && outsideX < popup.Bounds.X+popup.Bounds.W &&
		outsideY >= popup.Bounds.Y && outsideY < popup.Bounds.Y+popup.Bounds.H {
		t.Fatalf("outside click (%v, %v) falls inside popup %#v", outsideX, outsideY, popup.Bounds)
	}
	tester.ClickAt(outsideX, outsideY)
	tester.Frame()
	trigger, ok = tester.Access("Asset sort")
	if !ok || trigger.Expanded || desktop.assetSort != assetsNewestFirst {
		t.Fatalf("outside click changed sort or left popup open: %#v sort=%v", trigger, desktop.assetSort)
	}

	var previewCalls atomic.Int64
	if desktop.preview != nil {
		lookup := desktop.preview.lookup
		desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
			previewCalls.Add(1)
			return lookup(ctx, session, request)
		}
	}
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.assetSort != assetsOldestFirst {
		t.Fatalf("keyboard selection did not choose Oldest first: %v", desktop.assetSort)
	}
	assertAssetNamesInOrder(t, tester, "oldest.png", tieFirst, tieSecond, "newest.png", "undated.png")
	selected := images["tie-a.png"]
	if err := tester.Click(assetListItemLabel(selected.ID, "tie-a.png")); err != nil {
		t.Fatalf("select asset before repeated sort: %v", err)
	}
	if runtime.GOOS == "linux" {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	}
	selectedID := desktop.selectedID
	requestID := previewRequestID(desktop.preview)
	callsBeforeSort := previewCalls.Load()
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertAssetNamesInOrder(t, tester, "newest.png", "oldest.png", "tie-a.png", "tie-b.png", "undated.png")
	if desktop.assetSort != assetsNameAscending || tester.HasText("Some timestamps are not canonical UTC values") {
		t.Fatalf("name sort or undated notice is wrong: sort=%v text=%q", desktop.assetSort, tester.Texts())
	}
	if desktop.selectedID != selectedID || previewRequestID(desktop.preview) != requestID || previewCalls.Load() != callsBeforeSort {
		t.Fatal("name sort changed the selected preview or requested another preview")
	}
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Name Z to A"); err != nil {
		t.Fatalf("choose Name Z to A: %v", err)
	}
	tester.Frame()
	assertAssetNamesInOrder(t, tester, "undated.png", "tie-b.png", "tie-a.png", "oldest.png", "newest.png")
	if desktop.assetSort != assetsNameDescending || desktop.selectedID != selectedID ||
		previewRequestID(desktop.preview) != requestID || previewCalls.Load() != callsBeforeSort {
		t.Fatal("descending name sort changed the selected preview or requested another preview")
	}
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Newest first"); err != nil {
		t.Fatalf("choose Newest first: %v", err)
	}
	tester.Frame()
	if desktop.assetSort != assetsNewestFirst || desktop.selectedID != selectedID || previewRequestID(desktop.preview) != requestID {
		t.Fatalf("sort changed selection/preview identity: sort=%v selected=%d request=%d (before %d)", desktop.assetSort, desktop.selectedID, previewRequestID(desktop.preview), requestID)
	}
	if calls := previewCalls.Load(); calls != callsBeforeSort {
		t.Fatalf("sort triggered an extra preview lookup: %d -> %d", callsBeforeSort, calls)
	}
	assertAssetNamesInOrder(t, tester, "newest.png", tieFirst, tieSecond, "oldest.png", "undated.png")
	if !tester.HasText("Some timestamps are not canonical UTC values") {
		t.Fatal("chronological sort did not restore the undated notice")
	}

	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingPaired || !tester.HasText("2 shown of 5 active") {
		t.Fatalf("pairing intersection/count after sort = %v, %q", desktop.pairingFilter, tester.Texts())
	}
	assertAssetNamesInOrder(t, tester, "tie-a.png", "oldest.png")
}

func TestAssetSortRepositoryLifecycleKeepsFailedSwitchAndRejectsStaleAction(t *testing.T) {
	pathA, imagesA := seedChronologicalAssets(t)
	pathB, imagesB := seedChronologicalAssets(t)
	if imagesA["tie-a.png"].ID != imagesB["tie-a.png"].ID {
		t.Fatalf("synthetic repositories do not share the expected IDs: A=%d B=%d", imagesA["tie-a.png"].ID, imagesB["tie-a.png"].ID)
	}
	if imagesA["tie-a.png"].FilePath == imagesB["tie-a.png"].FilePath {
		t.Fatal("synthetic repository rows do not have distinct provenance")
	}
	application := repoapp.New(nil)
	if _, err := application.Open(pathA); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	if err := tester.Click(filepath.Base(pathA)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	staleSortAction := desktop.assetSortAction()
	staleSortAction(assetsNameDescending)
	if desktop.assetSort != assetsNameDescending {
		t.Fatal("current sort action did not update the in-memory order")
	}
	staleSortAction(assetSortOrder(255))
	if desktop.assetSort != assetsNameDescending {
		t.Fatal("invalid sort callback changed the in-memory order")
	}
	desktop.switchRecentRepository(pathB)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if desktop.workspace.Repository.Path != pathB || desktop.assetSort != assetsNewestFirst {
		t.Fatalf("successful repository switch did not reset sort: path=%q sort=%v", desktop.workspace.Repository.Path, desktop.assetSort)
	}
	var tieAFromB *service.LibraryRow
	for i := range desktop.workspace.Assets {
		if desktop.workspace.Assets[i].ID == imagesA["tie-a.png"].ID {
			tieAFromB = &desktop.workspace.Assets[i]
			break
		}
	}
	if tieAFromB == nil || tieAFromB.ID != imagesB["tie-a.png"].ID ||
		tieAFromB.FilePath != imagesB["tie-a.png"].FilePath || tieAFromB.FilePath == imagesA["tie-a.png"].FilePath ||
		filepath.Clean(filepath.Dir(tieAFromB.FilePath)) != filepath.Clean(pathB) {
		t.Fatalf("same-ID asset provenance after switch: A=%+v B=%+v", imagesA["tie-a.png"], tieAFromB)
	}
	staleSortAction(assetsOldestFirst)
	if desktop.assetSort != assetsNewestFirst {
		t.Fatal("stale repository A sort callback changed repository B")
	}
	if action := desktop.assetSortAction(); action != nil {
		action(assetsNameAscending)
	}
	if desktop.assetSort != assetsNameAscending {
		t.Fatal("repository B sort action failed")
	}
	badPath := filepath.Join(t.TempDir(), "not-a-repository")
	if err := os.WriteFile(badPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop.switchRecentRepository(badPath)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if desktop.workspace.Repository.Path != pathB || desktop.assetSort != assetsNameAscending {
		t.Fatalf("failed switch changed current repository sort: path=%q sort=%v", desktop.workspace.Repository.Path, desktop.assetSort)
	}
	desktop.backToRecent()
	for desktop.loading {
		select {
		case update := <-dispatcher.updates:
			update()
		case <-time.After(3 * time.Second):
			t.Fatal("Back did not finish")
		}
	}
	if desktop.assetSort != assetsNewestFirst || desktop.assetOrder != nil {
		t.Fatalf("Back did not clear sort state: sort=%v order=%v", desktop.assetSort, desktop.assetOrder)
	}
	staleSortAction(assetsNameDescending)
	if desktop.assetSort != assetsNewestFirst {
		t.Fatal("stale sort callback changed state after Back")
	}
	desktop.Close()
	if desktop.assetOrder != nil {
		t.Fatalf("Close retained an asset index: %v", desktop.assetOrder)
	}
}

func seedChronologicalAssets(t *testing.T) (string, map[string]store.Image) {
	return seedChronologicalAssetsWithUndated(t, false)
}

func seedAssetSortAssets(t *testing.T) (string, map[string]store.Image) {
	return seedChronologicalAssetsWithUndated(t, true)
}

func seedChronologicalAssetsWithUndated(t *testing.T, includeUndated bool) (string, map[string]store.Image) {
	t.Helper()
	isolateConfigDir(t)
	path := filepath.Join(t.TempDir(), "Chronological assets")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	type assetFixture struct {
		name      string
		id        int64
		createdAt string
		color     color.RGBA
	}
	fixtures := []assetFixture{
		{name: "newest.png", id: 1, createdAt: "2022-01-01T00:00:00.000Z", color: color.RGBA{R: 40, G: 90, B: 170, A: 255}},
		{name: "oldest.png", id: 2, createdAt: "2020-01-01T00:00:00.000Z", color: color.RGBA{R: 70, G: 90, B: 170, A: 255}},
		{name: "tie-a.png", id: 3, createdAt: "2021-01-01T00:00:00.000Z", color: color.RGBA{R: 100, G: 90, B: 170, A: 255}},
		{name: "tie-b.png", id: 4, createdAt: "2021-01-01T00:00:00.000Z", color: color.RGBA{R: 130, G: 90, B: 170, A: 255}},
	}
	if includeUndated {
		fixtures = append(fixtures, assetFixture{
			name: "undated.png", id: 5, createdAt: "not-canonical",
			color: color.RGBA{R: 160, G: 90, B: 170, A: 255},
		})
	}
	for _, fixture := range fixtures {
		writePNG(t, filepath.Join(path, fixture.name), fixture.color)
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	// Bootstrap stores and scans the canonical root. Seed rows with that same
	// path so Windows extended-length paths do not register duplicate rows.
	path = repo.Path
	for _, fixture := range fixtures {
		if _, err := repo.DB.Exec(`INSERT INTO images(id, file_path, created_at) VALUES (?, ?, ?)`, fixture.id, filepath.Join(path, fixture.name), fixture.createdAt); err != nil {
			_ = repo.Close()
			t.Fatal(err)
		}
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	stored, err := repo.ListImages()
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	byName := make(map[string]store.Image, len(stored))
	for _, item := range stored {
		byName[filepath.Base(item.FilePath)] = item
	}
	if _, err := repo.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (?, ?)`, byName["oldest.png"].ID, byName["tie-a.png"].ID); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	seedPreviewCache(t, path, byName["tie-a.png"], previewTier)
	return path, byName
}

func assertAssetNamesInOrder(t *testing.T, tester *ui.Tester, expected ...string) {
	t.Helper()
	text := strings.Join(tester.Texts(), "\n")
	last := -1
	for _, name := range expected {
		position := strings.Index(text, name)
		if position < 0 || position <= last {
			t.Fatalf("asset order does not contain %q after index %d: %q", name, last, tester.Texts())
		}
		last = position
	}
}

func previewRequestID(preview *desktopPreview) uint64 {
	if preview == nil {
		return 0
	}
	preview.mu.Lock()
	defer preview.mu.Unlock()
	return preview.requestID
}

func equalIntSlice(left, right []int) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
