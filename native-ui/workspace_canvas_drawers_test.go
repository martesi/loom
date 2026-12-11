package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasPinnedDrawersKeepCanvasAndSelection(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	region := func(name string) ui.AccessInfo {
		t.Helper()
		found, ok := tester.AccessByRole(ui.RoleRegion, name)
		if !ok {
			t.Fatalf("missing region %q; texts=%q", name, tester.Texts())
		}
		return found
	}
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	expectInspector := func(name string) {
		t.Helper()
		awaitInspectorReady(t, d, dispatcher, tester)
		inspector := d.inspector
		if inspector == nil || !inspector.docked || len(inspector.records) != 1 || inspector.records[0].image.FileName != name {
			t.Fatalf("pinned Inspector did not follow %q; texts=%q", name, tester.Texts())
		}
	}
	click("Pin Assets")
	if !region("Pinned Assets").Focused {
		t.Fatal("pinning Assets did not focus the drawer")
	}
	click("Pin Inspector")
	if !region("Pinned Inspector").Focused {
		t.Fatal("pinning Inspector did not focus the drawer")
	}
	canvas, assets, inspector := region("Canvas viewport").Bounds, region("Pinned Assets").Bounds, region("Pinned Inspector").Bounds
	if canvas.W < 260 || assets.X+assets.W > canvas.X || canvas.X+canvas.W > inspector.X {
		t.Fatalf("drawers obscure Canvas: assets=%+v canvas=%+v inspector=%+v", assets, canvas, inspector)
	}

	click("Search pinned Assets")
	tester.Type("b.png")
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids["a.png"], "a.png")); ok {
		t.Fatal("pinned Assets still exposes the filtered row")
	}
	click(assetListItemLabel(fixture.ids["b.png"], "b.png"))
	expectInspector("b.png")
	if replace, ok := tester.AccessByRole(ui.RoleButton, "Replace original"); ok && replace.Bounds.X+replace.Bounds.W > inspector.X+inspector.W {
		t.Fatalf("pinned Inspector clips Replace original: button=%+v drawer=%+v", replace.Bounds, inspector)
	}
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(card.X+card.W/2, card.Y+card.H/2)
	tester.Frame()
	expectInspector("a.png")
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Inspector"); ok {
		t.Fatal("pinned Inspector blocked Canvas with a modal")
	}

	tester.SetSize(680, 800)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Pinned Inspector"); ok {
		t.Fatal("pinned Inspector obscures narrow Canvas")
	}
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Pinned Assets"); ok {
		t.Fatal("pinned Assets obscures narrow Canvas")
	}
	if !region("Canvas viewport").Focused {
		t.Fatal("narrow layout did not return focus to Canvas")
	}
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Inspector"); !ok {
		t.Fatal("standard Inspector dialog did not open at narrow width")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	tester.SetSize(1440, 960)
	tester.Frame()
	region("Pinned Assets")
	expectInspector("a.png")
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("unpin assets")
	tester.Frame()
	if option, ok := tester.AccessByRole(ui.RoleListItem, "Unpin Assets drawer"); !ok || option.Disabled {
		t.Fatal("palette cannot unpin the Assets drawer")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Pinned Assets"); ok {
		t.Fatal("unpinning did not remove Assets")
	}
	region("Pinned Inspector")
	click("Unpin Inspector")
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Pinned Inspector"); ok {
		t.Fatal("unpinning did not remove Inspector")
	}
	if !region("Canvas viewport").Focused {
		t.Fatal("unpinning Inspector did not return focus to Canvas")
	}
	click("Assets")
	region("Asset list")
}
