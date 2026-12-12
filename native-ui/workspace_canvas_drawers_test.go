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
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	click("Pin Assets drawer")
	if !region("Pinned Assets").Focused {
		t.Fatal("pinning Assets did not focus the drawer")
	}
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("pin inspector drawer")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !region("Pinned Inspector").Focused {
		t.Fatal("pinning Inspector did not focus the drawer")
	}
	canvas, assets, inspector := region("Canvas viewport").Bounds, region("Pinned Assets").Bounds, region("Pinned Inspector").Bounds
	if assets.X <= canvas.X || inspector.X+inspector.W >= canvas.X+canvas.W || assets.X+assets.W > inspector.X {
		t.Fatalf("drawers must overlay opposite Canvas edges: assets=%+v canvas=%+v inspector=%+v", assets, canvas, inspector)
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
	card := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Frame()
	expectInspector("c.png")
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Inspector"); ok {
		t.Fatal("pinned Inspector blocked Canvas with a modal")
	}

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
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("unpin inspector drawer")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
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
	card := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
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
	if d.selectedID != fixture.ids["c.png"] {
		t.Fatal("first Escape cleared Canvas selection")
	}
	key(ui.Cmd, ui.KeyI)
	region("Inspector drawer", true)
	command("Close Inspector")
	region("Inspector drawer", false)
	key(ui.Cmd, ui.KeyB)
	region("Assets drawer", false)

	tester.Resize(float32(680), float32(800))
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
	region("Inspector drawer", true)
	region("Assets drawer", false)
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Inspector"); ok {
		t.Fatal("narrow Inspector opened as a modal")
	}
	key(0, ui.KeyEscape)
	region("Inspector drawer", false)
	region("Assets drawer", false)
}

func TestNativeFocusDrawerToggleUsesOpenStateNotVisibility(t *testing.T) {
	for _, drawer := range []struct {
		name, pin string
		key       ui.Key
	}{
		{"Assets", "Pin Assets drawer", ui.KeyB},
		{"Inspector", "Pin Inspector drawer", ui.KeyI},
	} {
		t.Run(drawer.name, func(t *testing.T) {
			d, _, tester, _ := openCanvasPointerFixture(t)
			press := func(key ui.Key) {
				t.Helper()
				tester.Advance(time.Second)
				tester.Key(ui.Cmd, key)
				tester.Frame()
			}
			expectDrawerPaletteAvailability(t, tester, drawer.pin, false)
			press(drawer.key)
			if _, found := tester.AccessByRole(ui.RoleRegion, drawer.name+" drawer"); !found {
				t.Fatal("toggle did not open the drawer")
			}
			press(ui.KeyBackslash)
			press(drawer.key)
			if !d.focusCanvas {
				t.Fatal("closing an open but hidden drawer incorrectly exited Focus Canvas")
			}
			press(ui.KeyBackslash)
			if _, found := tester.AccessByRole(ui.RoleRegion, drawer.name+" drawer"); found {
				t.Fatal("restoring the Canvas brought back a drawer closed during Focus mode")
			}
			press(ui.KeyBackslash)
			press(drawer.key)
			if _, found := tester.AccessByRole(ui.RoleRegion, drawer.name+" drawer"); !found || d.focusCanvas {
				t.Fatal("opening a closed drawer did not exit Focus and show the drawer")
			}
		})
	}
}
