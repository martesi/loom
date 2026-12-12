package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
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
