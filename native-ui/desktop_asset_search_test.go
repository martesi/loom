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
	tester.SetSize(680, 800)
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
			asset, ok := tester.Access(assetListItemLabel(tc.want[0], "newest.png"))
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
	d.workspace = &WorkspaceData{}
	row.FileName = "fresh.png"
	if d.assetSearchMatcherOnUI()(row) {
		t.Fatal("new workspace reused another workspace's result")
	}
}
