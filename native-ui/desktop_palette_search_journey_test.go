package nativeui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativePaletteSearchMatchesFilenameTagsAndNestedPaths(t *testing.T) {
	workspace, ids := loadPaletteWorkspace(t, "Search metadata", []paletteWorkspaceAsset{
		{name: "nested/portrait.png", tags: []string{"violet glass"}},
		{name: "exports/landscape.png", tags: []string{"blue sky"}},
		{name: "archive/other.png", tags: []string{"amber"}, archived: true},
		{name: "deleted.png", trashed: true},
	})
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette: CommandPaletteState{Open: true},
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Type("@")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	if desktop.paletteAssetSearch.total != 3 {
		t.Fatalf("non-trashed search total = %d; want 3", desktop.paletteAssetSearch.total)
	}

	search := func(query string) {
		desktop.palette.Query = query
		tester.Frame()
		awaitPaletteAssets(t, desktop, tester, dispatcher)
	}
	search("@violet glass")
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "portrait.png"), true)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "landscape.png"), false)
	search("@nested/portrait.png")
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "portrait.png"), true)
	search("@amber")
	archived := paletteAssetFromRepositorySnapshot(t, workspace, "other.png")
	assertPaletteAssetListItem(t, tester, archived, true)
	search("@deleted")
	if desktop.paletteAssetSearch.total != 0 {
		t.Fatalf("trashed asset query returned %d rows", desktop.paletteAssetSearch.total)
	}
	if ids["portrait.png"] == 0 {
		t.Fatal("SQLite fixture did not register the nested portrait")
	}
}

func TestNativePaletteSearchRetriesAProviderFailure(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Retry search", []paletteWorkspaceAsset{{name: "retry.png"}})
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette: CommandPaletteState{Open: true},
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	attempts := 0
	desktop.paletteAssetSearchLoad = func(ctx context.Context, repository string, query service.LibraryQuery) ([]service.LibraryRow, error) {
		attempts++
		if attempts == 1 {
			return nil, errors.New("injected search failure")
		}
		return service.ListImagesContext(ctx, repository, query)
	}
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Type("@retry")
	if message := awaitPaletteAssetSearch(t, desktop, tester, dispatcher); message != "injected search failure" {
		t.Fatalf("first search error = %q", message)
	}
	if !tester.HasText("injected search failure") || !tester.HasText("Retry assets") {
		t.Fatalf("failed search did not expose retry UI: %q", tester.Texts())
	}
	if err := tester.Click("Retry assets"); err != nil {
		t.Fatalf("retry repository search: %v", err)
	}
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "retry.png"), true)
	if attempts != 2 || desktop.paletteAssetSearch.total != 1 {
		t.Fatalf("retry attempts=%d total=%d; want 2 attempts and one SQLite result", attempts, desktop.paletteAssetSearch.total)
	}
}

func TestNativePaletteSearchRejectsLateResultsAfterRepositorySwitch(t *testing.T) {
	first, _ := loadPaletteWorkspace(t, "First search repo", []paletteWorkspaceAsset{{name: "stale-only.png"}})
	second, _ := loadPaletteWorkspace(t, "Second search repo", []paletteWorkspaceAsset{{name: "current-only.png"}})
	desktop := &Desktop{
		workspace: first, page: canvasPage, generation: 1,
		palette: CommandPaletteState{Open: true, Query: "@"},
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseOld := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseOld)
	oldRowsReady := make(chan []service.LibraryRow, 1)
	oldLoaderDone := make(chan struct{})
	desktop.paletteAssetSearchLoad = func(ctx context.Context, repository string, query service.LibraryQuery) ([]service.LibraryRow, error) {
		if repository == first.Repository.Path {
			close(started)
			defer close(oldLoaderDone)
			<-release // Ignore cancellation, then return the old repository snapshot.
			rows, err := service.ListImagesContext(context.Background(), repository, query)
			oldRowsReady <- rows
			return rows, err
		}
		return service.ListImagesContext(ctx, repository, query)
	}
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Frame()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first repository search did not start")
	}
	oldRequest, oldGeneration, oldRevision := desktop.paletteAssetSearch.requestID,
		desktop.generation, desktop.paletteAssetSearch.contextRevision

	desktop.workspace = second
	desktop.generation++
	desktop.bumpPaletteContextOnUI()
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(second.Assets)
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	currentAssets := append([]PaletteAsset(nil), desktop.paletteAssetSearch.assets...)
	if len(currentAssets) != 1 || currentAssets[0].FileName != "current-only.png" {
		t.Fatalf("new repository search results = %#v", currentAssets)
	}

	releaseOld()
	var oldRows []service.LibraryRow
	select {
	case oldRows = <-oldRowsReady:
	case <-time.After(2 * time.Second):
		t.Fatal("canceled loader did not return its stale snapshot")
	}
	select {
	case <-oldLoaderDone:
	case <-time.After(2 * time.Second):
		t.Fatal("old search worker did not drain")
	}
	oldAssets, oldIDs, oldTotal := rankPaletteAssets(oldRows, "")
	desktop.runOnUI(func() {
		desktop.finishPaletteAssetSearchOnUI(
			oldRequest, first.Repository.Path, oldGeneration, oldRevision, "", oldRows,
			oldAssets, oldIDs, oldTotal, nil,
		)
	})
	if len(desktop.paletteAssetSearch.assets) != 1 || desktop.paletteAssetSearch.assets[0].FileName != "current-only.png" {
		t.Fatalf("late old-repository response replaced current results: %#v", desktop.paletteAssetSearch.assets)
	}
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, second, "current-only.png"), true)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, first, "stale-only.png"), false)
}

func TestNativePaletteSearchReportsTheFullTotalBeforeTheFiftyResultCap(t *testing.T) {
	fixtures := make([]paletteWorkspaceAsset, 0, 54)
	for index := range 53 {
		fixtures = append(fixtures, paletteWorkspaceAsset{name: fmt.Sprintf("asset-%02d.png", index)})
	}
	fixtures = append(fixtures, paletteWorkspaceAsset{name: "excluded-trash.png", trashed: true})
	workspace, _ := loadPaletteWorkspace(t, "Capped search", fixtures)
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette: CommandPaletteState{Open: true},
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Type("@")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	if desktop.paletteAssetSearch.total != 53 || len(desktop.paletteAssetSearch.assets) != paletteAssetDisplayLimit {
		t.Fatalf("search result total=%d shown=%d; want 53 total and %d shown", desktop.paletteAssetSearch.total, len(desktop.paletteAssetSearch.assets), paletteAssetDisplayLimit)
	}
	if !tester.HasText("Showing top 50 of 53 results.") {
		t.Fatalf("full result total is missing from the capped search: %q", tester.Texts())
	}
	assertPaletteAssetListItem(t, tester, PaletteAsset{FileName: "excluded-trash.png", FilePath: filepath.Join(workspace.Repository.Path, "excluded-trash.png")}, false)
}
