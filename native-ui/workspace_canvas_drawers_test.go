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

	click("Search Assets")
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
	region("Assets drawer")
	region("Pinned Inspector")
	click("Unpin Inspector")
	region("Inspector drawer")
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); ok {
		t.Fatal("Escape did not close the unpinned Inspector")
	}
	region("Assets drawer")
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); ok {
		t.Fatal("Escape did not close the unpinned Assets")
	}
	if !region("Canvas viewport").Focused {
		t.Fatal("unpinning Inspector did not return focus to Canvas")
	}
	click("Assets")
	region("Asset list")
}

func TestNativeCanvasTemporaryDrawerCommands(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	key := func(mods ui.Modifiers, key ui.Key) {
		t.Helper()
		tester.Key(mods, key)
		tester.Frame()
	}
	region := func(label string, want bool) {
		t.Helper()
		if _, got := tester.AccessByRole(ui.RoleRegion, label); got != want {
			t.Fatalf("%q visible = %v, want %v; %q", label, got, want, tester.Texts())
		}
	}
	command := func(label string) {
		t.Helper()
		key(ui.Cmd, ui.KeyK)
		tester.Type(label)
		tester.Frame()
		if item, ok := tester.AccessByRole(ui.RoleListItem, label); !ok || item.Disabled {
			t.Fatalf("command %q unavailable: %q", label, tester.Texts())
		}
		key(0, ui.KeyEnter)
	}
	key(ui.Cmd, ui.KeyB)
	region("Assets drawer", true)
	if d.page != canvasPage || d.canvasDrawers.assetsPinned {
		t.Fatal("Mod+B navigated away or pinned the drawer")
	}
	command("Close Assets")
	region("Assets drawer", false)
	command("Open Assets")
	region("Assets drawer", true)
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(card.X+card.W/2, card.Y+card.H/2)
	tester.Frame()
	command("Open Inspector")
	awaitInspectorReady(t, d, dispatcher, tester)
	region("Inspector drawer", true)
	if !d.inspector.docked {
		t.Fatal("wide Inspector blocked Canvas with a modal")
	}
	key(0, ui.KeyEscape)
	region("Inspector drawer", false)
	region("Assets drawer", true)
	if d.selectedID != fixture.ids["a.png"] {
		t.Fatal("first Escape cleared Canvas selection")
	}
	key(ui.Cmd, ui.KeyI)
	region("Inspector drawer", true)
	command("Close Inspector")
	region("Inspector drawer", false)
	key(ui.Cmd, ui.KeyB)
	region("Assets drawer", false)

	tester.SetSize(680, 800)
	tester.Frame()
	before, ok := tester.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !ok {
		t.Fatal("missing narrow Canvas viewport")
	}
	key(ui.Cmd, ui.KeyB)
	region("Assets drawer", true)
	if canvas, _ := tester.AccessByRole(ui.RoleRegion, "Canvas viewport"); canvas.Bounds != before.Bounds {
		t.Fatalf("narrow Assets drawer resized Canvas: %v, want %v", canvas.Bounds, before.Bounds)
	}
	key(ui.Cmd, ui.KeyI)
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Inspector"); !ok {
		t.Fatal("narrow Inspector did not open")
	}
	key(0, ui.KeyEscape)
	region("Assets drawer", false)
}
