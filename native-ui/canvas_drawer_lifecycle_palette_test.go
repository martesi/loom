package nativeui

import (
	"slices"
	"testing"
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
	click("Pin Assets")
	click(assetListItemLabel(b, "b.png"))
	openPaletteCommand(t, tester, "archive")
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
	click("Browse controls")
	chooseStatus := func(status string) {
		click("Asset status")
		click(status)
		click(assetListItemLabel(b, "b.png"))
	}
	chooseStatus("Archived")
	openPaletteCommand(t, tester, "unarchive")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetLifecycleCommandID != 0 }, nil, "drawer palette unarchive")
	tester.Frame()
	assertStates(false, false)
	chooseStatus("Active")
	openPaletteCommand(t, tester, "trash selected assets")
	if confirm := d.trashConfirmation; confirm == nil || !confirm.request.menuDrawer ||
		!slices.Equal(confirm.request.ids, []int64{b}) {
		t.Fatal("drawer palette Trash missed the exact drawer selection")
	}
	click("Move to trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, trashAssetsAction)
	assertStates(false, true)
	chooseStatus("Trash")
	openPaletteCommand(t, tester, "restore from trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, restoreAssetsAction)
	assertStates(false, false)
}
