package nativeui

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func (d *Desktop) canvasPointerActionOnUI() func(surfaceInput, []displayedCanvasBox) bool {
	handle, _ := d.canvasPointerInputOnUI()
	scope := d.canvasPointerScopeOnUI()
	return func(event surfaceInput, boxes []displayedCanvasBox) bool {
		return handle(event, canvasFrame{source: scope.canvas, viewport: scope.viewport, boxes: boxes})
	}
}

func openCanvasPointerFixture(t *testing.T) (*Desktop, *queuedDispatcher, *ui.Tester, nativeArrangeFixture) {
	t.Helper()
	input := chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "a", Width: 100, Height: 90},
		{ID: "b", Width: 110, Height: 85},
		{ID: "c", Width: 100, Height: 80},
	}}
	fixture := seedNativeArrangeFixture(t, "Native Pointer Fixture", input, nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	return desktop, dispatcher, tester, fixture
}

func previewCanvasCardForJourney(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	tester.Advance(time.Second)
	card, ok := tester.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatalf("missing visible Canvas card %q", label)
	}
	tester.ClickCount(ui.Point{X: card.Bounds.X + card.Bounds.W/2, Y: card.Bounds.Y + card.Bounds.H/2}, 2)
	tester.Frame()
}

func canvasPointerCard(t *testing.T, tester *ui.Tester, fixture nativeArrangeFixture, fileName string, wantChecked bool) ui.Rect {
	t.Helper()
	name := fmt.Sprintf("%s · %d", fileName, fixture.ids[fileName])
	card, ok := tester.AccessByRole(ui.RoleButton, name)
	if !ok || card.Checked != wantChecked {
		t.Fatalf("Canvas card %q found=%v checked=%v want checked=%v; texts=%q", name, ok, card.Checked, wantChecked, tester.Texts())
	}
	return card.Bounds
}

func TestCanvasPointerMarqueeKeepsAssetsSelectionIndependent(t *testing.T) {
	desktop, _, tester, fixture := openCanvasPointerFixture(t)
	first := canvasPointerCard(t, tester, fixture, "a.png", false)
	second := canvasPointerCard(t, tester, fixture, "b.png", false)
	canvasPointerCard(t, tester, fixture, "c.png", false)

	// Start on the background, cut through the lower half of the first
	// card, and release inside the second. Both only partially intersect.
	x0, y0 := first.X-8, first.Y+first.H/2
	x1, y1 := second.X+second.W/2, second.Y+second.H/2+12
	tester.Press(ui.Point{X: x0, Y: y0}, 0)
	tester.MoveTo(ui.Point{X: x1, Y: y1})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	canvasPointerCard(t, tester, fixture, "b.png", true)
	if desktop.selectedID != 0 {
		t.Fatal("marquee preview committed before the pointer was released")
	}
	tester.Release(ui.Point{X: x1, Y: y1})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	canvasPointerCard(t, tester, fixture, "b.png", true)
	canvasPointerCard(t, tester, fixture, "c.png", false)
	canvasPrimary := desktop.selectedID
	canvasSecondary := slices.Clone(desktop.selectedCanvasIDs)

	clickDrawerPaletteControl(t, tester, "Assets")
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		row, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids[name], name))
		if !ok || row.Checked {
			t.Fatalf("Canvas marquee leaked into Assets row %s: %+v", name, row)
		}
	}
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["c.png"], "c.png"))
	if !desktop.drawerOwnsAssetSelectionOnUI() || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{fixture.ids["c.png"]}) {
		t.Fatalf("Assets row did not acquire its own selection: %v", desktop.canvasDrawers.assetsSelection)
	}
	if desktop.selectedID != canvasPrimary || !slices.Equal(desktop.selectedCanvasIDs, canvasSecondary) {
		t.Fatal("Assets ownership changed the stored Canvas selection")
	}
	canvasPointerCard(t, tester, fixture, "a.png", false)
	canvasPointerCard(t, tester, fixture, "b.png", false)
	canvasPointerCard(t, tester, fixture, "c.png", false)
	closeCatalogDrawer(t, tester)
	canvasPointerCard(t, tester, fixture, "a.png", false)
	canvasPointerCard(t, tester, fixture, "b.png", false)

	tester.Press(ui.Point{X: x0, Y: y0}, 0)
	tester.MoveTo(ui.Point{X: x1, Y: y1})
	tester.CancelPress()
	canvasPointerCard(t, tester, fixture, "a.png", true)
	canvasPointerCard(t, tester, fixture, "b.png", true)
	tester.ClickAt(ui.Point{X: x0, Y: y0})
	tester.Frame()
	canvasPointerCard(t, tester, fixture, "a.png", false)
	canvasPointerCard(t, tester, fixture, "b.png", false)
	if desktop.selectedID != 0 || len(desktop.selectedCanvasIDs) != 0 {
		t.Fatalf("blank click did not clear the Canvas selection: %d + %v", desktop.selectedID, desktop.selectedCanvasIDs)
	}
	clickDrawerPaletteControl(t, tester, "Assets")
	row, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids["c.png"], "c.png"))
	if !ok || !row.Checked {
		t.Fatal("blank Canvas click cleared unrelated Assets selection")
	}
}

func TestCanvasPointerModifiedCardClicks(t *testing.T) {
	desktop, _, tester, fixture := openCanvasPointerFixture(t)
	click := func(mods ui.Modifiers, name string, checked bool) {
		// These are distinct gestures, not the two presses of a double click.
		tester.Advance(time.Second)
		card := canvasPointerCard(t, tester, fixture, name, checked)
		testerClickAtWith(tester, mods, ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	}
	check := func(primary string, secondary ...string) {
		t.Helper()
		selected := map[string]bool{primary: true}
		for _, name := range secondary {
			selected[name] = true
		}
		for _, name := range []string{"a.png", "b.png", "c.png"} {
			canvasPointerCard(t, tester, fixture, name, selected[name])
		}
		if desktop.selectedID != fixture.ids[primary] {
			t.Fatalf("primary ID = %d, want %d (%s)", desktop.selectedID, fixture.ids[primary], primary)
		}
	}

	click(0, "a.png", false)
	click(ui.Shift, "b.png", false)
	check("a.png", "b.png")
	click(ui.Ctrl, "b.png", true)
	click(ui.Super, "a.png", true)
	check("a.png", "b.png")
	click(ui.Shift|ui.Ctrl, "a.png", true)
	check("b.png")
	click(ui.Shift, "b.png", true)
	check("")
	click(ui.Shift, "a.png", false)
	click(ui.Shift, "b.png", false)
	click(ui.Ctrl, "c.png", false)
	check("c.png")
	click(ui.Shift, "a.png", false)
	click(0, "a.png", true)
	check("a.png")
	if desktop.lightbox != nil {
		t.Fatal("an independent single click opened the Lightbox")
	}

	tester.Advance(time.Second)
	card := canvasPointerCard(t, tester, fixture, "a.png", true)
	x, y := card.X+card.W/2, card.Y+card.H/2
	tester.ClickCount(ui.Point{X: x, Y: y}, 2)
	if desktop.lightbox == nil || desktop.lightbox.position.id != fixture.ids["a.png"] {
		t.Fatal("unmodified double click did not open the selected Canvas image")
	}
}

func TestCanvasPointerPanAndAnchorPersistAcrossReopen(t *testing.T) {
	desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	tester.SetScale(1.5)
	api := &service.ImageService{}
	host := committedCanvasBounds(t, tester)
	x, y := host.X+80, host.Y+240
	before := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.PressButton(ui.Point{X: x, Y: y}, 2, 1)
	tester.MoveTo(ui.Point{X: x + 72, Y: y + 30})
	preview := canvasPointerCard(t, tester, fixture, "a.png", false)
	if preview.X != before.X+72 || preview.Y != before.Y+30 || desktop.workspace.Viewport != (service.Viewport{Zoom: 1}) {
		t.Fatalf("pan preview must move cards without mutating the saved camera: before=%+v preview=%+v viewport=%+v", before, preview, desktop.workspace.Viewport)
	}
	tester.ReleaseButton(ui.Point{X: x + 72, Y: y + 30}, 2)
	panned := service.Viewport{X: 72, Y: 30, Zoom: 1}
	awaitCurrentCamera(t, desktop, dispatcher, tester, api, panned)

	tester.Wheel(ui.Point{X: x, Y: y}, 0, 30, false, 0)
	scrolled := service.Viewport{X: 72, Y: 15, Zoom: 1}
	awaitCurrentCamera(t, desktop, dispatcher, tester, api, scrolled)

	tester.ClickAt(ui.Point{X: x, Y: y})
	tester.KeyPress(0, ui.KeySpace)
	tester.Wheel(ui.Point{X: x, Y: y}, 0, -120, false, 0)
	tester.KeyRelease(0, ui.KeySpace)
	zoomed := desktop.workspace.Viewport
	if math.Abs(zoomed.Zoom-math.Exp2(120*0.002)) > 1e-9 {
		t.Fatalf("Space+wheel did not match Wails' wheel curve: before=%+v after=%+v", scrolled, zoomed)
	}
	assertCanvasPointerAnchor(t, scrolled, zoomed, x-host.X, y-host.Y)
	awaitCurrentCamera(t, desktop, dispatcher, tester, api, zoomed)

	tester.Pinch(ui.Point{X: x, Y: y}, 1.3)
	pinched := desktop.workspace.Viewport
	if pinched.Zoom <= zoomed.Zoom {
		t.Fatalf("pinch did not zoom: before=%+v after=%+v", zoomed, pinched)
	}
	assertCanvasPointerAnchor(t, zoomed, pinched, x-host.X, y-host.Y)
	awaitCurrentCamera(t, desktop, dispatcher, tester, api, pinched)

	tester.KeyPress(0, ui.KeySpace)
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x + 50, Y: y + 35})
	tester.SetFocused(false)
	tester.SetFocused(true)
	tester.KeyRelease(0, ui.KeySpace)
	if desktop.workspace.Viewport != pinched || desktop.canvasPointer.scope.workspace != nil {
		t.Fatalf("focus loss committed or retained the canceled pan: viewport=%+v gesture=%+v", desktop.workspace.Viewport, desktop.canvasPointer)
	}

	reopened, _, _ := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	if reopened.workspace.Viewport != pinched {
		t.Fatalf("reopened viewport differs from committed camera: got=%+v want=%+v", reopened.workspace.Viewport, pinched)
	}
}

func assertCanvasPointerAnchor(t *testing.T, before, after service.Viewport, x, y float32) {
	t.Helper()
	for _, axis := range []struct{ point, old, next float64 }{
		{float64(x), before.X, after.X},
		{float64(y), before.Y, after.Y},
	} {
		if delta := (axis.point-axis.old)/before.Zoom - (axis.point-axis.next)/after.Zoom; math.Abs(delta) > 1e-6 {
			t.Fatalf("zoom moved world point under the pointer by %.8f: before=%+v after=%+v", delta, before, after)
		}
	}
}

func TestCanvasPointerPanModifiersRespectNodeAndPane(t *testing.T) {
	desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	var action func(surfaceInput, []displayedCanvasBox) bool
	adapter := ui.NewTester(func() {
		desktop.runOnUI(func() { action = desktop.canvasPointerActionOnUI() })
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	}, float32(300), float32(300))
	adapter.Frame()
	boxes := []displayedCanvasBox{{item: service.ImageInfo{ID: fixture.ids["a.png"]}, bounds: ui.Rect{X: 50, Y: 50, W: 30, H: 40}}}
	for _, down := range []surfaceInput{
		{Kind: ui.InputPointerDown, X: 20, Y: 30, Button: 2, Mods: ui.Shift},
		{Kind: ui.InputPointerDown, X: 20, Y: 30, Button: 1, Mods: ui.Shift},
		{Kind: ui.InputPointerDown, X: 60, Y: 60, Button: 1, Mods: ui.Shift},
		{Kind: ui.InputPointerDown, X: 20, Y: 30, Button: 2, Mods: ui.Ctrl},
		{Kind: ui.InputPointerDown, X: 60, Y: 60, Button: 1, Mods: ui.Ctrl},
	} {
		if action(down, boxes) {
			t.Fatalf("Canvas captured a blocked drag: %+v", down)
		}
		up := down
		up.Kind = ui.InputPointerUp
		if action(up, boxes) || desktop.canvasContextMenu != nil {
			t.Fatalf("blocked press handled a release or opened a Canvas menu: %+v", up)
		}
	}
	down := surfaceInput{Kind: ui.InputPointerDown, X: 60, Y: 60, Button: 2, Mods: ui.Shift}
	up := surfaceInput{Kind: ui.InputPointerUp, X: 100, Y: 80, Button: 2, Mods: ui.Shift}
	if !action(down, boxes) || !action(up, boxes) {
		t.Fatal("Canvas did not accept Shift+middle drag over a node")
	}
	awaitCurrentCamera(t, desktop, dispatcher, tester, &service.ImageService{}, service.Viewport{X: 40, Y: 20, Zoom: 1})
}

func TestCanvasPointerBatchedWheelAccumulatesBeforeNextFrame(t *testing.T) {
	desktop, dispatcher, tester, _ := openCanvasPointerFixture(t)
	var action func(surfaceInput, []displayedCanvasBox) bool
	adapter := ui.NewTester(func() {
		desktop.runOnUI(func() { action = desktop.canvasPointerActionOnUI() })
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	}, float32(300), float32(300))
	adapter.Frame()
	wheel := surfaceInput{Kind: inputScroll, X: 40, Y: 60, DY: 30}
	if !action(wheel, nil) || !action(wheel, nil) {
		t.Fatal("one Canvas callback did not accept both wheel events")
	}
	want := service.Viewport{Y: -30, Zoom: 1}
	if desktop.workspace.Viewport != want {
		t.Fatalf("batched wheel lost a delta: viewport=%+v want=%+v", desktop.workspace.Viewport, want)
	}
	awaitCurrentCamera(t, desktop, dispatcher, tester, &service.ImageService{}, want)
	desktop.changePage(assetsPage)
	if action(wheel, nil) {
		t.Fatal("an old Canvas callback handled wheel input after navigation")
	}
}

func TestCanvasPointerReleaseCannotChangeSelectionBehindLightbox(t *testing.T) {
	desktop, _, tester, fixture := openCanvasPointerFixture(t)
	first, second := fixture.ids["a.png"], fixture.ids["b.png"]
	if err := tester.Click(fmt.Sprintf("a.png · %d", first)); err != nil {
		t.Fatal(err)
	}

	var action func(surfaceInput, []displayedCanvasBox) bool
	adapter := ui.NewTester(func() {
		desktop.runOnUI(func() { action = desktop.canvasPointerActionOnUI() })
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	}, float32(300), float32(300))
	adapter.Frame()
	boxes := []displayedCanvasBox{{item: service.ImageInfo{ID: second}, bounds: ui.Rect{X: 48, Y: 50, W: 30, H: 40}}}
	if !action(surfaceInput{Kind: ui.InputPointerDown, X: 20, Y: 30}, boxes) {
		t.Fatal("Canvas gesture did not start")
	}
	desktop.runOnUI(func() {
		if !desktop.openLightboxOnUI(first) {
			t.Fatal("Lightbox did not open for the placed image")
		}
	})
	if action(surfaceInput{Kind: ui.InputPointerUp, X: 70, Y: 70}, boxes) {
		t.Fatal("Canvas handled a release behind the Lightbox")
	}
	if desktop.canvasPointer.scope.workspace != nil || desktop.selectedID != first || len(desktop.selectedCanvasIDs) != 0 {
		t.Fatalf("modal open/release changed the Canvas selection: id=%d ids=%v", desktop.selectedID, desktop.selectedCanvasIDs)
	}
}

func TestCanvasPointerModifiedMarqueeAndStaleScope(t *testing.T) {
	desktop, _, tester, fixture := openCanvasPointerFixture(t)
	if err := tester.Click(fmt.Sprintf("a.png · %d", fixture.ids["a.png"])); err != nil {
		t.Fatal(err)
	}
	// MyGo Tester offers modified clicks but not a modified pointer-down
	// held across moves. Exercise that input sequence through its canvas
	// callback; plain pointer drags are covered by the Tester journey.
	var action func(surfaceInput, []displayedCanvasBox) bool
	adapter := ui.NewTester(func() {
		desktop.runOnUI(func() { action = desktop.canvasPointerActionOnUI() })
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	}, float32(300), float32(300))
	adapter.Frame()
	boxes := []displayedCanvasBox{
		{item: service.ImageInfo{ID: fixture.ids["b.png"]}, bounds: ui.Rect{X: 48, Y: 50, W: 30, H: 40}},
	}
	down := surfaceInput{Kind: ui.InputPointerDown, Button: 0, Mods: ui.Ctrl, X: 20, Y: 30}
	up := surfaceInput{Kind: ui.InputPointerUp, Button: 0, Mods: ui.Ctrl, X: 70, Y: 70}
	if !action(down, boxes) || !action(up, boxes) {
		t.Fatal("modified background gesture was not captured")
	}
	tester.Frame()
	canvasPointerCard(t, tester, fixture, "a.png", true)
	canvasPointerCard(t, tester, fixture, "b.png", true)

	if !action(down, boxes) {
		t.Fatal("second gesture was not captured")
	}
	desktop.changePage(assetsPage)
	if action(up, boxes) {
		t.Fatal("an ended Canvas scope accepted a stale pointer release")
	}
	if desktop.selectedID != fixture.ids["a.png"] || len(desktop.selectedCanvasIDs) != 1 {
		t.Fatalf("stale release rewrote selection: primary=%d secondary=%v", desktop.selectedID, desktop.selectedCanvasIDs)
	}
}

func TestCanvasPointerSecondPressOverFloatingToolbarCancelsPan(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	tester.SetScale(1.5)
	host := committedCanvasBounds(t, tester)
	x, y := host.X+430, host.Y+240
	before := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.PressButton(ui.Point{X: x, Y: y}, 2, 1)
	tester.MoveTo(ui.Point{X: x + 45, Y: y + 25})
	preview := canvasPointerCard(t, tester, fixture, "a.png", false)
	if preview.X != before.X+45 || preview.Y != before.Y+25 {
		t.Fatalf("pan did not preview in DIPs: before=%+v preview=%+v", before, preview)
	}

	// A second physical button press on a sibling takes MyGo's retained
	// pointer target without sending the Canvas a release.
	toolbar, ok := tester.AccessByRole(ui.RoleToggleButton, "Assets")
	tx, ty := toolbar.Bounds.X+toolbar.Bounds.W/2, toolbar.Bounds.Y+toolbar.Bounds.H/2
	if !ok || !pointInsideCanvasRect(host, ui.Point{X: tx, Y: ty}) {
		t.Fatalf("missing floating Assets button over Canvas: %+v", toolbar)
	}
	tester.Press(ui.Point{X: tx, Y: ty}, 0)
	if d.canvasPointer.scope.workspace != nil {
		t.Fatal("second press over the floating toolbar left a stale Canvas gesture")
	}
	tester.CancelPress()
	tester.ReleaseButton(ui.Point{X: tx, Y: ty}, 2)
	if d.page != canvasPage || d.workspace.Viewport != (service.Viewport{Zoom: 1}) || d.cameraCommandID != 0 {
		t.Fatalf("canceled pan changed page or camera: page=%v viewport=%+v", d.page, d.workspace.Viewport)
	}
	if restored := canvasPointerCard(t, tester, fixture, "a.png", false); restored != before {
		t.Fatalf("canceled pan retained its preview: before=%+v restored=%+v", before, restored)
	}

	// The same chord inside the viewport must not start a fresh marquee.
	tester.PressButton(ui.Point{X: x, Y: y}, 2, 1)
	tester.MoveTo(ui.Point{X: x + 30, Y: y + 20})
	tester.Press(ui.Point{X: x + 30, Y: y + 20}, 0)
	tester.MoveTo(ui.Point{X: x + 50, Y: y + 45})
	tester.Release(ui.Point{X: x + 50, Y: y + 45})
	tester.ReleaseButton(ui.Point{X: x + 50, Y: y + 45}, 2)
	if d.canvasPointer.scope.workspace != nil || d.selectedID != 0 || d.cameraCommandID != 0 {
		t.Fatal("interrupted pan started another Canvas gesture")
	}

	// After both cancellations, a fresh single-button grab still saves
	// when released over a floating control.
	end := ui.Point{X: tx, Y: ty}
	tester.PressButton(ui.Point{X: x, Y: y}, 2, 1)
	if !d.canvasPointer.pan {
		t.Fatal("canceling the chording gestures prevented a fresh pan")
	}
	tester.MoveTo(end)
	tester.ReleaseButton(end, 2)
	panned := service.Viewport{X: float64(end.X - x), Y: float64(end.Y - y), Zoom: 1}
	awaitCurrentCamera(t, d, dispatch, tester, &service.ImageService{}, panned)
}
