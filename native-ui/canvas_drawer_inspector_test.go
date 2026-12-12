package nativeui

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeCanvasInspectorFollowsActiveSelectionWithoutChangingOtherSurface(t *testing.T) {
	fixture, _ := seedCanvasEdgeSelectionFixture(t)
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800, recorder)
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	if !tester.HasText("No Selection") || !tester.HasText("Mod+A · Select all on active surface") {
		t.Fatal("empty Inspector did not display selection guidance")
	}
	id := canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships[0].ID
	selectPaintedRelationship(t, d, tester, recorder, id)
	if _, ok := tester.AccessByRole(ui.RoleButton, "Go to source"); !ok {
		t.Fatal("relationship selection did not mount endpoint navigation")
	}
	clickDrawerPaletteControl(t, tester, "Go to source")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.inspector == nil || d.inspector.busy }, func() { tester.Frame() }, "Canvas Inspector details")
	tester.Frame()
	asset := d.inspector.records[0].image
	status := fmt.Sprintf("%d × %d · Placed", asset.Width, asset.Height)
	if asset.ID != a || !tester.HasText(status) {
		t.Fatalf("endpoint navigation did not display the source image and its properties: %+v", asset)
	}
	if _, ok := tester.AccessByRole(ui.RoleImage, "a.png"); !ok {
		t.Fatal("asset Inspector did not mount the image preview")
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.inspector == nil || d.inspector.busy }, func() { tester.Frame() }, "Assets Inspector details")
	tester.Frame()
	if got := d.inspector.records[0].image.ID; got != b || d.selectedID != a {
		t.Fatalf("Inspector targeted %d; Canvas selection %d; want %d/%d", got, d.selectedID, b, a)
	}
	if _, ok := tester.AccessByRole(ui.RoleImage, "b.png"); !ok {
		t.Fatal("Inspector did not switch the image preview to the drawer selection")
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.inspector == nil || d.inspector.busy }, func() { tester.Frame() }, "bulk Inspector details")
	tester.Frame()
	if !tester.HasText("2 assets selected") || d.selectedID != a || len(d.inspector.records) != 2 {
		t.Fatalf("bulk Inspector did not retain independent Canvas selection: %q", tester.Texts())
	}
	if _, ok := tester.AccessByRole(ui.RoleImage, "b.png"); ok {
		t.Fatal("bulk Inspector incorrectly kept the last single-image preview")
	}
}

func TestNativeCanvasInspectorTrashRetainsExactSurface(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	tester.Resize(float32(1360), float32(1080))
	tester.Frame()
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.inspector == nil || d.inspector.busy }, func() { tester.Frame() }, "Canvas Inspector")
	tester.Frame()
	reachState := func() {
		t.Helper()
		bounds, ok := tester.AccessByRole(ui.RoleRegion, "Inspector details")
		if !ok {
			t.Fatal("missing Inspector details")
		}
		tester.Scroll(ui.Point{X: bounds.Bounds.X + bounds.Bounds.W/2, Y: bounds.Bounds.Y + bounds.Bounds.H/2}, 0, 540)
		tester.Frame()
	}
	reachState()
	clickDrawerPaletteControl(t, tester, "Move to trash")
	if confirm := d.trashConfirmation; confirm == nil || confirm.canvasInspector == nil ||
		!slices.Equal(confirm.request.ids, []int64{a}) {
		t.Fatal("Canvas Inspector did not make an exact guarded Trash request")
	}
	clickDrawerPaletteControl(t, tester, "Cancel")
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.inspector == nil || d.inspector.busy }, func() { tester.Frame() }, "Assets Inspector")
	tester.Frame()
	reachState()
	clickDrawerPaletteControl(t, tester, "Move to trash")
	if confirm := d.trashConfirmation; confirm == nil || confirm.assetsInspector != d.inspector || confirm.canvasInspector != nil ||
		len(confirm.request.batchTargets) != 1 || confirm.request.batchTargets[0].ID != b ||
		!slices.Equal(confirm.request.ids, []int64{b}) {
		t.Fatal("drawer Inspector did not make an exact guarded Trash request while Canvas retained its own selection")
	}
	clickDrawerPaletteControl(t, tester, "Move to trash")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetLifecycleCommandID != 0 }, func() { tester.Frame() }, "Inspector Trash publication")
	tester.Frame()
	for name, id := range map[string]int64{"Canvas": a, "drawer": b} {
		image, err := (&service.ImageService{}).GetImage(fixture.path, id)
		if err != nil || image == nil || image.Trashed != (id == b) {
			t.Fatalf("%s image changed incorrectly: %+v %v", name, image, err)
		}
	}
	if d.selectedID != a {
		t.Fatal("Inspector Trash changed independent Canvas selection")
	}
	clickDrawerPaletteControl(t, tester, "Filters")
	clickDrawerPaletteControl(t, tester, "Asset status")
	clickDrawerPaletteControl(t, tester, "Trash")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	clickDrawerPaletteControl(t, tester, "Restore from trash")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetLifecycleCommandID != 0 }, func() { tester.Frame() }, "Inspector Restore publication")
	image, err := (&service.ImageService{}).GetImage(fixture.path, b)
	if err != nil || image == nil || image.Trashed || d.selectedID != a {
		t.Fatalf("Inspector Restore changed the wrong selection: %+v %v", image, err)
	}
}

func TestNativeCanvasInspectorConfirmsOnlyOneRelationshipInMultiSelection(t *testing.T) {
	fixture, origin := seedCanvasMultiEdgeFixture(t)
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	original := canvasRelationshipFixtureSnapshot(t, fixture.path)
	aToB, bToC := original.Relationships[0], original.Relationships[1]
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, bToC.ID, 0)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, aToB.ID, ui.Shift)
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	if !tester.HasText("2 relationships") {
		t.Fatal("Inspector did not list both selected relationships")
	}
	label := "Remove relationship from a.png to b.png"
	clickDrawerPaletteControl(t, tester, label)
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Remove relationship?"); !ok {
		t.Fatal("Remove relationship did not request confirmation")
	}
	clickDrawerPaletteControl(t, tester, "Cancel")
	if !reflect.DeepEqual(canvasRelationshipFixtureSnapshot(t, fixture.path), original) || d.arrangeCommandID != 0 {
		t.Fatal("cancel made a repository write")
	}
	clickDrawerPaletteControl(t, tester, label)
	clickDrawerPaletteControl(t, tester, "Remove relationship")
	awaitCanvasEdit(t, d, dispatcher, tester, "Unlink relationship complete.")
	checkCanvasRelationshipState(t, d, fixture.path, original, []service.RelationshipInfo{bToC}, origin)
}

func TestNativeCanvasInspectorRevealsExactEndpointInFolders(t *testing.T) {
	fixture, _ := seedCanvasEdgeSelectionFixture(t)
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1360, 1040)
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.inspector == nil || d.inspector.busy }, func() { tester.Frame() }, "Inspector endpoint controls")
	tester.Frame()
	if bounds, ok := tester.AccessByRole(ui.RoleRegion, "Inspector details"); ok {
		tester.Scroll(ui.Point{X: bounds.Bounds.X + bounds.Bounds.W/2, Y: bounds.Bounds.Y + bounds.Bounds.H/2}, 0, 840)
		tester.Frame()
	}
	clickDrawerPaletteControl(t, tester, "Reveal derived asset b.png in Folders")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolderReveal != nil }, func() { tester.Frame() }, "related folder reveal")
	tester.Frame()
	label := assetListItemLabel(b, "b.png")
	if d.assetFolder == nil || d.assetFolder.path != "" || !tester.Focused(label) || d.selectedID != a ||
		!slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) {
		t.Fatalf("Reveal did not select/focus only related asset while preserving Canvas: %q", tester.Texts())
	}
}

func TestNativeCanvasInspectorOneFilePathRenamesSelectedAsset(t *testing.T) {
	fixture, _ := seedCanvasEdgeSelectionFixture(t)
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 950)
	id := fixture.ids["a.png"]
	clickCanvasAsset(t, tester, d, id, "a.png")
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.inspector == nil || d.inspector.busy }, func() { tester.Frame() }, "Inspector file path")
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleButton, "Compress copy"); ok {
		t.Fatal("plain Inspector has an unsupported inline Compress action")
	}
	clickDrawerPaletteControl(t, tester, "File path")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("renamed.png")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.inspector != nil && d.inspector.busy }, func() { tester.Frame() }, "same-folder file rename")
	image, err := (&service.ImageService{}).GetImage(fixture.path, id)
	if err != nil || image == nil || image.FileName != "renamed.png" || d.selectedID != id {
		t.Fatalf("single relative File path did not rename just its selected image: %+v %v", image, err)
	}
	clickDrawerPaletteControl(t, tester, "Show in Folders")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolderReveal != nil }, func() { tester.Frame() }, "renamed asset folder reveal")
	tester.Frame()
	label := assetListItemLabel(id, "renamed.png")
	if d.page != canvasPage || d.selectedID != id || !d.canvasDrawers.assetsOpen || !d.canvasDrawers.inspectorOpen || !tester.Focused(label) {
		t.Fatalf("Show in Folders replaced Canvas or lost the exact changed source: %q", tester.Texts())
	}
}
