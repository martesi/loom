package nativeui

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasDrawerNavigatorOwnsSelectionAndKeyboard(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	tester.Frame()
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	click("Asset list view")
	click(assetListItemLabel(fixture.ids["b.png"], "b.png"))
	if d.selectedID != fixture.ids["a.png"] || len(d.selectedCanvasIDs) != 0 {
		t.Fatalf("drawer click changed Canvas selection to %d/%v", d.selectedID, d.selectedCanvasIDs)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	if d.selectedID != fixture.ids["a.png"] || len(d.selectedCanvasIDs) != 0 {
		t.Fatalf("drawer Select All changed Canvas selection to %d/%v", d.selectedID, d.selectedCanvasIDs)
	}
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		row, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids[name], name))
		if !ok || !row.Checked {
			t.Fatalf("drawer Select All omitted %q", name)
		}
	}
	tester.Key(ui.Cmd|ui.Shift, ui.Key1)
	tester.Frame()
	if d.page != canvasPage {
		t.Fatal("Gallery shortcut left Canvas")
	}
	if _, ok := tester.AccessByRole(ui.RoleList, "Asset gallery"); !ok {
		t.Fatal("Gallery shortcut did not change the drawer layout")
	}
	gallery, _ := tester.AccessByRole(ui.RoleList, "Asset gallery")
	var galleryChoice int64
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		label := assetListItemLabel(fixture.ids[name], name)
		row, ok := tester.AccessByRole(ui.RoleButton, label)
		if ok && row.Bounds.W > 0 && row.Bounds.H > 0 && rectContainedBy(row.Bounds, gallery.Bounds) {
			tester.ClickAt(row.Bounds.Center())
			tester.Frame()
			galleryChoice = fixture.ids[name]
			break
		}
	}
	if galleryChoice == 0 || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{galleryChoice}) {
		t.Fatal("visible Gallery card did not update the shared navigator selection")
	}
	outside := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: outside.X + outside.W/2, Y: outside.Y + outside.H/2})
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	if 1+len(d.selectedCanvasIDs) != 3 || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{galleryChoice}) {
		t.Fatalf("returning to Canvas did not restore its target: Canvas=%v Assets=%v", d.selectedCanvasIDs, d.canvasDrawers.assetsSelection)
	}
}

func TestNativeCanvasDrawerSearchSharesSelectionAndLayout(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Frame()
	openCatalogDrawer(t, tester)
	click("Search Assets")
	tester.Type("b.png")
	tester.Frame()
	if _, got := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids["c.png"], "c.png")); got {
		t.Fatal("drawer search did not filter Assets")
	}
	if _, got := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids["b.png"], "b.png")); !got {
		t.Fatal("drawer search removed the matching asset")
	}
	if !tester.HasText("1 asset") || !tester.HasText("0 selected") {
		t.Fatalf("search count not shown: %v", tester.Texts())
	}
	click("Select all results")
	if !tester.HasText("1 selected") || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["b.png"]}) {
		t.Fatalf("Select all results did not select only the filtered asset: %v", d.canvasDrawers.assetsSelection)
	}
	click("Asset gallery view")
	if !tester.HasText("1 asset") || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["b.png"]}) {
		t.Fatal("Gallery lost the shared search or selected match")
	}
	click("Search Assets")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Key(0, ui.KeyBackspace)
	tester.Frame()
	if !tester.HasText("3 assets") || d.assetSearch != "" ||
		!slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["b.png"]}) ||
		d.selectedID != fixture.ids["a.png"] || d.page != canvasPage {
		t.Fatalf("clearing search did not restore results or preserve both selections: %q", tester.Texts())
	}
}

func TestNativeCanvasNavigatorCommandsOpenDrawerWithoutLeavingCanvas(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Frame()
	host := committedCanvasBounds(t, tester)
	assertPage := func() {
		t.Helper()
		if _, found := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); !found ||
			d.page != canvasPage || d.selectedID != fixture.ids["a.png"] || committedCanvasBounds(t, tester) != host {
			t.Fatalf("navigator command left Canvas, lost its selection, or reflowed it: %q", tester.Texts())
		}
	}
	tester.Key(ui.Cmd|ui.Shift, ui.Key1)
	tester.Frame()
	assertPage()
	if _, found := tester.AccessByRole(ui.RoleList, "Asset gallery"); !found {
		t.Fatal("Gallery shortcut did not open All Assets Gallery")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	runWorkspaceCommand(t, d, tester, "focus-asset-search")
	tester.Frame()
	assertPage()
	if d.assetFolder != nil || !tester.Focused("Search Assets") {
		t.Fatalf("search command did not focus All Assets search: %q", tester.Texts())
	}
}
