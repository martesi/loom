package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasDrawerDisablesPaletteSelectionGeometry(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	clickDrawerPaletteControl(t, tester, "Pin Assets")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	if d.selectedID != a || !d.drawerOwnsAssetSelectionOnUI() {
		t.Fatal("fixture did not establish independent Canvas and drawer selections")
	}
	expectDrawerPaletteAvailability(t, tester, "Auto-arrange selection", false)
	expectDrawerPaletteAvailability(t, tester, "Fit selection", false)
	expectDrawerPaletteAvailability(t, tester, "Fit all", true)
	expectDrawerPaletteAvailability(t, tester, "Zoom in", true)
	expectDrawerPaletteAvailability(t, tester, "Select all", true)
	card := canvasPointerCard(t, tester, fixture, "a.png", true)
	tester.ClickAt(card.X+card.W/2, card.Y+card.H/2)
	tester.Frame()
	if d.drawerOwnsAssetSelectionOnUI() || d.selectedID != a {
		t.Fatal("deliberate Canvas click did not restore Canvas selection ownership")
	}
	expectDrawerPaletteAvailability(t, tester, "Auto-arrange selection", true)
	expectDrawerPaletteAvailability(t, tester, "Fit selection", true)
	if err := tester.ClickWith(ui.Shift, fmt.Sprintf("c.png · %d", fixture.ids["c.png"])); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	expectDrawerPaletteAvailability(t, tester, "Align horizontally", true)
	expectDrawerPaletteAvailability(t, tester, "Align vertically", true)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
	expectDrawerPaletteAvailability(t, tester, "Align horizontally", false)
	expectDrawerPaletteAvailability(t, tester, "Align vertically", false)
}

func TestNativeCanvasDrawerDisablesPaletteRelationshipEdits(t *testing.T) {
	fixture, _ := seedCanvasEdgeSelectionFixture(t)
	recorder := &canvasCurveRecorder{}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	id := canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships[0].ID
	selectPaintedRelationship(t, d, tester, recorder, id)
	clickDrawerPaletteControl(t, tester, "Pin Assets")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["b.png"], "b.png"))
	if d.singleCanvasEdgeIDOnUI() != id || !d.drawerOwnsAssetSelectionOnUI() {
		t.Fatal("fixture did not preserve the selected edge while Assets took selection ownership")
	}
	labels := []string{"Reverse relationship", "Remove relationship", "Remove selected relationships"}
	for _, label := range labels {
		expectDrawerPaletteAvailability(t, tester, label, false)
	}
	selectPaintedRelationship(t, d, tester, recorder, id)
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
	clickDrawerPaletteControl(t, tester, "Show commands")
	tester.Type(label)
	option, ok := tester.AccessByRole(ui.RoleListItem, label)
	if !ok || option.Disabled == available {
		t.Fatalf("palette option %q available=%v want=%v; %q", label, ok && !option.Disabled, available, tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
}
