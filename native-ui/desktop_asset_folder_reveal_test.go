package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeFileManagerRevealRejectsStaleSelectionAndRepository(t *testing.T) {
	fixture, _ := seedAssetFolderRevealFixture(t)
	other, _, _ := seedCachedPreviewRepositoryAt(t, filepath.Join(t.TempDir(), "Other repository"))
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	openCatalogDrawer(t, tester)
	b := fixture.ids["b.png"]
	reveal := func() {
		t.Helper()
		rightClickNativeDrawerRow(t, tester, b, "b.png")
		clickDrawerPaletteControl(t, tester, revealFileLabel())
		if d.assetFolderReveal == nil {
			t.Fatal("row action did not start checking the source")
		}
		// Wait for the proof but leave its UI callback queued.
		waitInspectorWorker(t, d)
	}
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	reveal()
	d.runOnUI(func() {
		d.setDrawerAssetSelectionOnUI(nil, 0)
		d.setDrawerAssetSelectionOnUI([]int64{b}, b)
	})
	drainInspectorUpdates(dispatcher)
	tester.Frame()
	if d.assetFolderReveal != nil || d.assetFolder != nil ||
		!slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) || d.revealNotice.Peek().visible() {
		t.Fatal("a stale reveal proof launched a file manager or modified the current drawer")
	}

	reveal()
	d.openRepository(other)
	awaitDesktopLoad(t, d, dispatcher)
	drainInspectorUpdates(dispatcher)
	tester.Frame()
	assertRepositoryPathSameFile(t, other, d.workspace.Repository.Path)
	if d.assetFolderReveal != nil || d.assetFolder != nil || len(d.canvasDrawers.assetsSelection) != 0 || d.revealNotice.Peek().visible() {
		t.Fatal("an older result entered the new repository")
	}
}

func seedAssetFolderRevealFixture(t *testing.T) (nativeArrangeFixture, string) {
	t.Helper()
	fixture := seedNativeArrangeFixture(t, "Reveal Folder Fixture", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 80}, {ID: "b", Width: 110, Height: 85}, {ID: "c", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	parent := filepath.Join("Album", "Nested")
	if _, _, err := (&service.ImageService{}).MoveFile(fixture.path, fixture.ids["a.png"], filepath.Join(parent, "a.png")); err != nil {
		t.Fatal(err)
	}
	return fixture, parent
}

func awaitAssetFolderRevealFixture(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	if d.assetFolderReveal == nil {
		t.Fatal("expected active folder reveal")
	}
	waitInspectorWorker(t, d)
	drainInspectorUpdates(dispatcher)
	tester.Frame()
	if d.assetFolderReveal != nil {
		t.Fatal("folder reveal did not settle")
	}
}

func TestFocusedWorkspaceRevealFailureUsesNotificationAndRestoresRow(t *testing.T) {

	for _, width := range []int{680, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			path, assets := seedAssetSortAssets(t)
			height := 480
			if width == 1200 {
				height = 800
			}
			d, q, tt := openNativeArrangeJourney(t, path, width, height)
			tt.ClickAt(ui.Point{X: 43, Y: 27})
			tt.Frame()
			if err := tt.Click("Asset list view"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			row := assetListItemLabel(assets["tie-a.png"].ID, "tie-a.png")
			asset, _ := lightboxAsset(d.workspace, assets["tie-a.png"].ID)
			if err := os.Remove(asset.FilePath); err != nil {
				t.Fatal(err)
			}
			reveal := func() {
				t.Helper()
				if err := tt.RightClick(row); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if err := tt.Click("Reveal in File Manager"); err != nil {
					t.Fatal(err)
				}
				awaitRepositoryPhase(t, q, func() bool { return d.assetFolderReveal != nil }, tt.Frame, "failed Reveal from Assets")
			}
			reveal()
			info, ok := tt.AccessByRole(ui.RoleAlert, revealErrorTitle)
			if !ok || info.Description != "The source file is no longer available." || !tt.Focused(row) {
				t.Fatalf("expected non-stealing alert with active row: %+v %q", info, tt.Texts())
			}
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
			slot, placed := tt.AccessByRole(ui.RoleGroup, "Action failure")
			bottom := float32(16)
			if width == 680 {
				bottom = 60
			}
			if !placed || slot.Bounds.W != 328 || slot.Bounds.X+slot.Bounds.W != float32(width)-16 ||
				slot.Bounds.Y+slot.Bounds.H != float32(height)-bottom {
				t.Fatalf("notice not contained: %v", slot.Bounds)
			}
			writeScreenshot(t, fmt.Sprintf("workspace-reveal-failure-%dx%d", width, height), tt.Image())
			if _, ok := tt.AccessByRole(ui.RoleButton, "Dismiss notification"); !ok {
				t.Fatal("missing dismiss button")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if d.revealNotice.Peek().visible() || !tt.Focused(row) {
				t.Fatal("Escape outside the alert did not dismiss only the alert")
			}
			reveal()
			if err := tt.Focus("Dismiss notification"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if d.revealNotice.Peek().visible() || !tt.Focused(row) {
				t.Fatal("Escape did not restore the invoking asset row")
			}
		})
	}
}
