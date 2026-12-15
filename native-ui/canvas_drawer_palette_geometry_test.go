package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasDrawerDisablesPaletteSelectionGeometry(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	a, b := fixture.ids["c.png"], fixture.ids["a.png"]
	clickCanvasAsset(t, tester, d, a, "c.png")
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	clickDrawerPaletteControl(t, tester, "Pin Assets drawer")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "a.png"))
	if d.selectedID != a || !d.drawerOwnsAssetSelectionOnUI() {
		t.Fatal("fixture did not establish independent Canvas and drawer selections")
	}
	expectDrawerPaletteAvailability(t, tester, "Auto-arrange selection", false)
	expectDrawerPaletteAvailability(t, tester, "Fit selection", false)
	expectDrawerPaletteAvailability(t, tester, "Fit all", true)
	expectDrawerPaletteAvailability(t, tester, "Zoom in", true)
	expectDrawerPaletteAvailability(t, tester, "Select all", true)
	card := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Frame()
	canvasPointerCard(t, tester, fixture, "c.png", true)
	if d.drawerOwnsAssetSelectionOnUI() || d.selectedID != a {
		t.Fatal("deliberate Canvas click did not restore Canvas selection ownership")
	}
	expectDrawerPaletteAvailability(t, tester, "Auto-arrange selection", true)
	expectDrawerPaletteAvailability(t, tester, "Fit selection", true)
	if err := testerClickWith(tester, ui.Shift, fmt.Sprintf("b.png · %d", fixture.ids["b.png"])); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	expectDrawerPaletteAvailability(t, tester, "Align horizontally", true)
	expectDrawerPaletteAvailability(t, tester, "Align vertically", true)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "a.png"))
	expectDrawerPaletteAvailability(t, tester, "Align horizontally", false)
	expectDrawerPaletteAvailability(t, tester, "Align vertically", false)
}

func TestNativePreviewCommandAndDoubleClickFollowActiveCanvasSelection(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	canvasID := fixture.ids["c.png"]
	clickCanvasAsset(t, tester, d, canvasID, "c.png")
	expectDrawerPaletteAvailability(t, tester, "Preview", true)
	openPaletteCommand(t, tester, "Preview")
	if d.lightbox == nil || d.lightbox.position.id != canvasID || d.lightbox.folder != nil {
		t.Fatal("the Preview command did not open the selected Canvas card")
	}
	clickDrawerPaletteControl(t, tester, "Close preview")
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	clickDrawerPaletteControl(t, tester, "Pin Assets drawer")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["a.png"], "a.png"))
	if d.selectedID != canvasID || !d.drawerOwnsAssetSelectionOnUI() {
		t.Fatal("Assets interaction did not retain the saved Canvas selection")
	}
	if _, visible := tester.AccessByRole(ui.RoleButton, "Preview"); visible {
		t.Fatal("the Canvas dock still offered Preview while Assets owned selection")
	}
	expectDrawerPaletteAvailability(t, tester, "Preview", false)

	card := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Frame()
	canvasPointerCard(t, tester, fixture, "c.png", true)
	previewCanvasCardForJourney(t, tester, canvasAssetLabel(canvasID, "c.png"))
	if d.lightbox == nil || d.lightbox.position.id != canvasID || d.lightbox.folder != nil {
		t.Fatal("Canvas double-click did not use the same Preview route")
	}
	clickDrawerPaletteControl(t, tester, "Close preview")
	if err := testerClickWith(tester, ui.Shift, canvasAssetLabel(fixture.ids["b.png"], "b.png")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	expectDrawerPaletteAvailability(t, tester, "Preview", false)
}

func TestNativeCanvasDrawerDisablesPaletteRelationshipEdits(t *testing.T) {
	fixture, _ := seedCanvasEdgeSelectionFixture(t)
	recorder := &canvasCurveRecorder{}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	id := canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships[0].ID
	selectPaintedRelationship(t, d, tester, recorder, id)
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	clickDrawerPaletteControl(t, tester, "Pin Assets drawer")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["b.png"], "b.png"))
	if d.singleCanvasEdgeIDOnUI() != id || !d.drawerOwnsAssetSelectionOnUI() {
		t.Fatal("fixture did not preserve the selected edge while Assets took selection ownership")
	}
	labels := []string{"Reverse relationship", "Remove relationship", "Remove selected relationships"}
	for _, label := range labels {
		expectDrawerPaletteAvailability(t, tester, label, false)
	}
	tester.Advance(time.Second)
	curves := recorder.snapshot()
	if len(curves) != 1 {
		t.Fatalf("expected one visible relationship, got %d", len(curves))
	}
	outside := nativeBezierPoint(curves[0].Points, 0.83)
	tester.ClickAt(ui.Point{X: float32(outside.X), Y: float32(outside.Y)})
	tester.Frame()
	if d.drawerOwnsAssetSelectionOnUI() || d.singleCanvasEdgeIDOnUI() != id {
		t.Fatal("uncovered end of the edge did not restore Canvas ownership")
	}
	for _, label := range labels {
		expectDrawerPaletteAvailability(t, tester, label, true)
	}
}

func clickDrawerPaletteControl(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	tester.Advance(time.Second)
	if err := tester.Click(label); err != nil {
		t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
	}
	tester.Frame()
}

func expectDrawerPaletteAvailability(t *testing.T, tester *ui.Tester, label string, available bool) {
	t.Helper()
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	tester.Type(label)
	option, ok := tester.AccessByRole(ui.RoleListItem, label)
	if ok != available || ok && option.Disabled {
		t.Fatalf("palette option %q available=%v want=%v; %q", label, ok && !option.Disabled, available, tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
}
