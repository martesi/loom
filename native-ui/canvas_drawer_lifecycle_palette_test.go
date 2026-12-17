package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"time"

	"loom/internal/service"
)

func TestNativeCanvasDrawerPaletteLifecycleTargetsOnlySelectedAssets(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	openRetainedCatalogDrawer(t, tester)
	click(assetListItemLabel(b, "b.png"))
	runWorkspaceCommand(t, d, tester, "archive-selection")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetLifecycleCommandID != 0 }, nil, "drawer palette archive")
	tester.Frame()
	api := &service.ImageService{}
	assertStates := func(archived, trashed bool) {
		t.Helper()
		canvas, firstErr := api.GetImage(fixture.path, a)
		drawer, secondErr := api.GetImage(fixture.path, b)
		if firstErr != nil || secondErr != nil || canvas == nil || drawer == nil || canvas.Archived || canvas.Trashed ||
			drawer.Archived != archived || drawer.Trashed != trashed || d.page != canvasPage || d.selectedID != a {
			t.Fatalf("drawer palette touched wrong row: Canvas=%+v (%v), drawer=%+v (%v)", canvas, firstErr, drawer, secondErr)
		}
	}
	assertStates(true, false)
	chooseStatus := func(status string) {
		t.Helper()
		openCatalogFilters(t, tester)
		if _, floating := tester.AccessByRole(ui.RoleDialog, "Asset filters"); floating {
			mode, ok := parseAssetStatusMode(status)
			if !ok {
				t.Fatalf("unsupported Assets status %q", status)
			}
			chooseAssetStatusWithKeyboard(t, tester, mode)
		} else {
			click("Asset status")
			click(status)
		}
		click(assetListItemLabel(b, "b.png"))
	}
	chooseStatus("Archived")
	runWorkspaceCommand(t, d, tester, "unarchive-selection")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetLifecycleCommandID != 0 }, nil, "drawer palette unarchive")
	tester.Frame()
	assertStates(false, false)
	chooseStatus("Active")
	runWorkspaceCommand(t, d, tester, trashAssetsAction)
	if confirm := d.trashConfirmation; confirm == nil || !confirm.request.menuDrawer ||
		!slices.Equal(confirm.request.ids, []int64{b}) {
		t.Fatal("drawer palette Trash missed the exact drawer selection")
	}
	click("Move to trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, trashAssetsAction)
	assertStates(false, true)
	chooseStatus("Trash")
	runWorkspaceCommand(t, d, tester, restoreAssetsAction)
	awaitTrashLifecycle(t, d, dispatcher, tester, restoreAssetsAction)
	assertStates(false, false)
}
