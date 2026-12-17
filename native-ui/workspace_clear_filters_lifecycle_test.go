package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestClearAssetFiltersRejectsStaleCallbacksByLifecycle(t *testing.T) {
	for _, transition := range []string{"Back", "SwitchLoading", "SwitchSuccess", "SwitchFailure", "Close"} {
		t.Run(transition, func(t *testing.T) {
			pathA, images, names, _ := seedTagFilterRepository(t)
			pathB, _, _, _ := seedTagFilterRepository(t)
			asset := images["tie-a.png"]
			if cachedPreviewFixtureSupported() {
				seedPreviewCache(t, pathA, asset, canvasPosterTier)
			}
			d, dispatcher, tester := openArchivedAssetBrowser(t, pathA)
			openCatalogDrawer(t, tester)
			// Exercise the versioned catalog callback with its own tag key.
			d.tagFilterAction()(tagFilterKeyForName(t, d.currentAssetTagCatalog(), names["Shared"]))
			choosePairingFilter(t, tester, pairingPaired)
			d.assetSortAction()(assetsNameAscending)
			tester.Frame()
			label := assetListItemLabel(asset.ID, "tie-a.png")
			clickDrawerPaletteControl(t, tester, label)
			key := canvasPosterKey{id: asset.ID}
			if cachedPreviewFixtureSupported() {
				awaitCatalogPoster(t, d, dispatcher, tester, key)
			}
			pixels := snapshotTagFilterPoster(t, tester, label)
			callback := d.clearAssetFiltersAction()
			if callback == nil || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{asset.ID}) || d.selectedID != 0 {
				t.Fatal("initial fixture did not select the drawer row only")
			}
			generation, previous, tag := d.generation, d.workspace, d.currentAssetTagKey()
			assertLoading := func() {
				t.Helper()
				if !d.loading || d.generation <= generation || d.workspace != previous ||
					!slices.Equal(d.canvasDrawers.assetsSelection, []int64{asset.ID}) || d.selectedID != 0 ||
					d.pairingFilter != pairingPaired || d.currentAssetTagKey() != tag ||
					d.assetSort != assetsNameAscending || d.canvasPosterBitmaps[key] != nil {
					t.Fatal("loading changed the current scoped filters or retained stale poster state")
				}
			}
			assertReset := func() {
				t.Helper()
				if len(d.canvasDrawers.assetsSelection) != 0 || d.selectedID != 0 || d.pairingFilter != pairingAll ||
					d.availabilityFilter != availabilityAllActive || d.currentAssetTagKey() != 0 ||
					d.assetSort != assetsNewestFirst || d.canvasPosterBitmaps[key] != nil {
					t.Fatal("successful repository change retained stale drawer state")
				}
			}

			switch transition {
			case "Back":
				d.backToRecent()
				assertLoading()
				awaitRepositoryPhase(t, dispatcher, func() bool { return d.loading }, tester.Frame, "Back")
				tester.Frame()
				if d.workspace != nil {
					t.Fatal("Back left the old workspace mounted")
				}
				assertReset()
			case "SwitchLoading":
				d.switchRecentRepository(pathB)
				assertLoading()
				tester.Frame()
				if _, visible := tester.AccessNamed("Clear filters"); visible {
					t.Fatal("Clear remained interactive during loading")
				}
			case "SwitchSuccess":
				d.switchRecentRepository(pathB)
				awaitDesktopWorkspace(t, d, dispatcher)
				tester.Frame()
				if d.workspace == nil || d.workspace.Repository.Path != pathB || d.generation <= generation || d.loading || d.page != canvasPage {
					t.Fatal("successful switch did not mount the new Canvas")
				}
				assertReset()
			case "SwitchFailure":
				badPath := filepath.Join(t.TempDir(), "not a directory")
				if err := os.WriteFile(badPath, []byte("file"), 0o600); err != nil {
					t.Fatal(err)
				}
				d.switchRecentRepository(badPath)
				assertLoading()
				awaitDesktopWorkspace(t, d, dispatcher)
				tester.Frame()
				if d.workspace != previous || d.loading || d.page != canvasPage ||
					d.pairingFilter != pairingPaired || d.currentAssetTagKey() != tag ||
					d.assetSort != assetsNameAscending || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{asset.ID}) {
					t.Fatal("failed switch did not restore the same drawer filters and selection")
				}
				if cachedPreviewFixtureSupported() {
					awaitCatalogPoster(t, d, dispatcher, tester, key)
				}
				if !bytes.Equal(snapshotTagFilterPoster(t, tester, label), pixels) {
					t.Fatal("failed switch restored different thumbnail pixels")
				}
			case "Close":
				d.Close()
				if !d.closed || d.generation <= generation || d.workspace != previous ||
					d.pairingFilter != pairingAll || d.availabilityFilter != availabilityAllActive ||
					d.currentAssetTagKey() != 0 {
					t.Fatal("Close did not fence the old repository filter state")
				}
			}

			// Ensure no-op is observable even when the transition reset the old filters.
			d.pairingFilter, d.availabilityFilter, d.tagFilterKey = pairingUnpaired, availabilityMissingActive, 1
			snapshot := func() any {
				return struct {
					pair       assetPairingFilter
					missing    assetAvailabilityFilter
					tag        int
					selected   []int64
					canvas     int64
					assetKey   canvasPosterKey
					bitmap     *ui.Bitmap
					demand     []canvasPosterKey
					workspace  *WorkspaceData
					generation uint64
					loading    bool
					closed     bool
					page       workspacePage
					sort       assetSortOrder
				}{
					d.pairingFilter, d.availabilityFilter, d.tagFilterKey, slices.Clone(d.canvasDrawers.assetsSelection),
					d.selectedID, key, d.canvasPosterBitmaps[key], slices.Clone(d.canvasPosterDemand.drawerKeys),
					d.workspace, d.generation, d.loading, d.closed, d.page, d.assetSort,
				}
			}
			before := snapshot()
			callback()
			if !reflect.DeepEqual(snapshot(), before) {
				t.Fatalf("stale Clear callback altered the catalog, mounted drawer, or poster after %s", transition)
			}
		})
	}
}
