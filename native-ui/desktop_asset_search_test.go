package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeAssetsSearchToleratesAnAlphabeticTypo(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	d, _, tester := openArchivedAssetBrowser(t, path)
	tester.Resize(680, 800)
	tester.Frame()
	openCatalogDrawer(t, tester)

	for _, tc := range []struct {
		query string
		want  []int64
	}{
		{"newesx", []int64{images["newest.png"].ID}},
		{"newesx png", []int64{images["newest.png"].ID}},
		{"newesx jpeg", nil},
		{"nex", nil},
		{"wes", []int64{images["newest.png"].ID}},
	} {
		if err := tester.Click("Search Assets"); err != nil {
			t.Fatal(err)
		}
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(tc.query)
		tester.Frame()
		if got := d.currentVisibleAssetIDsOnUI(); !slices.Equal(got, tc.want) {
			t.Fatalf("search %q: got %v, want %v", tc.query, got, tc.want)
		}
		if len(tc.want) == 1 {
			if err := tester.Click("Select all results"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if got := d.canvasDrawers.assetsSelection; !slices.Equal(got, tc.want) {
				t.Fatalf("search %q: selected %v, want %v", tc.query, got, tc.want)
			}
			asset, ok := tester.AccessNamed(assetListItemLabel(tc.want[0], "newest.png"))
			if !ok || !asset.Checked {
				t.Fatalf("search %q: newest.png not visibly selected", tc.query)
			}
		}
	}
}

func TestAssetSearchReusesMatchesUntilCatalogChanges(t *testing.T) {
	d := &Desktop{workspace: &WorkspaceData{}, assetSearch: "newesx"}
	row := service.LibraryRow{ID: 42, FileName: "newest.png"}
	if !d.assetSearchMatcherOnUI()(row) {
		t.Fatal("typo search did not match the first catalog")
	}
	row.FileName = "older.png"
	if !d.assetSearchMatcherOnUI()(row) {
		t.Fatal("same catalog revision did not reuse its result")
	}
	d.bumpPaletteContextOnUI()
	if d.assetSearchMatcherOnUI()(row) {
		t.Fatal("catalog update reused a stale result")
	}
	d.assetSearch = "older"
	if !d.assetSearchMatcherOnUI()(row) {
		t.Fatal("new query reused a stale result")
	}
	d.assetStatusVersion++
	row.FileName = "fresh.png"
	if d.assetSearchMatcherOnUI()(row) {
		t.Fatal("status refresh reused a stale result before the palette revision changed")
	}
	d.workspace = &WorkspaceData{}
	row.FileName = "older.png"
	if !d.assetSearchMatcherOnUI()(row) {
		t.Fatal("new workspace reused another workspace's result")
	}
}

func TestAssetSearchLifecyclePrunesHiddenSelection(t *testing.T) {
	d := NewDesktop(nil)
	d.page = canvasPage
	d.assetSearch = "png"
	d.workspace = &WorkspaceData{Assets: []service.LibraryRow{{ID: 42, FileName: "test.png", FilePath: "/tmp/test.png"}}}
	d.canvasDrawers.assetsVisible = true
	d.canvasDrawers.assetsActive = true
	d.canvasDrawers.assetsSelection = []int64{42}
	d.canvasDrawers.assetsAnchor = 42
	if got := d.currentVisibleAssetIDsOnUI(); !slices.Equal(got, []int64{42}) {
		t.Fatalf("before catalog rows=%v", got)
	}
	d.installAssetLifecycleCatalogOnUI(&assetLifecycleCatalog{active: []service.LibraryRow{{ID: 42, FileName: "test.webp", FilePath: "/tmp/test.webp"}}})
	if got := d.currentVisibleAssetIDsOnUI(); len(got) != 0 {
		t.Fatalf("after catalog rows=%v", got)
	}
	if got := d.canvasDrawers.assetsSelection; len(got) != 0 {
		t.Fatalf("after catalog stale selection=%v", got)
	}
}

func TestAssetSearchMemoStopsAt20WithoutDroppingMatches(t *testing.T) {
	filter := newAssetSearchFilter("portrait", "")
	for suffix := 'a'; suffix <= 'z'; suffix++ {
		if !filter.matches(service.LibraryRow{FileName: "portrai" + string(suffix) + ".jpg"}) {
			t.Errorf("match lost after cache filled: suffix %c", suffix)
		}
	}
	if got := len(filter.fuzzy); got != 20 {
		t.Fatalf("fuzzy memo entries = %d, want 20", got)
	}
}
