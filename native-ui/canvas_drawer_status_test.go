package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeCanvasDrawerStatusChoicesPreserveCanvasOwnership(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Drawer status scope", chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "a", Width: 100, Height: 90},
		{ID: "b", Width: 100, Height: 90},
		{ID: "c", Width: 100, Height: 90},
		{ID: "d", Width: 100, Height: 90},
	}}, nativeArrangeFixtureOptions{})
	api := &service.ImageService{}
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := api.SetArchived(fixture.path, fixture.ids["b.png"], true); err != nil {
		t.Fatal(err)
	}
	if err := api.TrashImages(fixture.path, []int64{fixture.ids["c.png"]}); err != nil {
		t.Fatal(err)
	}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 980)
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatalf("click %q: %v; %q", name, err, tester.Texts())
		}
		tester.Frame()
	}
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	click("Pin Assets drawer")
	click("Filters")
	status := func(index int, want assetStatusMode) {
		t.Helper()
		click("Asset status")
		tester.Key(0, ui.KeyHome)
		for range index {
			tester.Key(0, ui.KeyDown)
		}
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		if d.page != canvasPage || d.assetStatus != want || d.selectedID != fixture.ids["a.png"] || len(d.selectedCanvasIDs) != 0 {
			t.Fatalf("status %v moved Canvas selection or changed the page: page=%v status=%v selection=%d/%v", want, d.page, d.assetStatus, d.selectedID, d.selectedCanvasIDs)
		}
	}
	check := func(shown map[string]bool) {
		t.Helper()
		for _, name := range []string{"a.png", "b.png", "c.png", "d.png"} {
			if _, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids[name], name)); found != shown[name] {
				t.Fatalf("%q visible=%t, expected %t; %q", name, found, shown[name], tester.Texts())
			}
		}
	}
	active := map[string]bool{"a.png": true, "d.png": true}
	check(active)
	status(1, assetStatusArchived)
	check(map[string]bool{"b.png": true})
	status(3, assetStatusTrashed)
	check(map[string]bool{"c.png": true})
	status(2, assetStatusAll)
	check(map[string]bool{"a.png": true, "b.png": true, "c.png": true, "d.png": true})
	status(4, assetStatusAll)
	check(map[string]bool{})
	click("Remove asset state filter: Missing")
	check(active)
	status(3, assetStatusTrashed)
	click("Clear filters")
	check(active)
}
