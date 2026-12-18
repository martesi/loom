package nativeui

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeGalleryOptionsAndSavedViewsRoundTrip(t *testing.T) {
	isolateConfigDir(t)
	path, _ := seedAssetSortAssets(t)
	// A Wails entry with the original schema (no Gallery presentation fields).
	const wailsSaved = `[{"id":"from-wails","name":"My Wails view","search":"newest","status":"active","pairing":"","tagId":0,"sort":"name-desc","layout":"list"}]`
	settings := &service.SettingsService{}
	if err := settings.Set(path, savedAssetViewsKey, wailsSaved); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openArchivedAssetBrowser(t, path)
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}

	wait := func(label string) {
		t.Helper()
		awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetViews.busy }, nil, label)
		tester.Frame()
	}

	openCatalogDrawer(t, tester)
	if _, visible := tester.AccessNamed("Saved asset view"); visible {
		t.Fatal("the floating drawer mounted the retired picker")
	}
	d.runOnUI(d.loadAssetSavedViewsOnUI)
	wait("load saved views")
	applyFixtureSavedView(t, d, tester, "My Wails view")
	if d.assetSort != assetsNameDescending || d.assetGallery || d.assetSearch != "newest" {
		t.Fatal("Wails record did not restore sort, layout and search")
	}
	applyFixtureSavedView(t, d, tester, "Recent")
	d.assetSortAction()(assetsNameDescending)
	click("Asset gallery view")
	d.runOnUI(func() {
		d.changeGallerySizeOnUI(1)
		d.galleryOptions.contain = true
	})
	tester.Frame()
	tester.Key(ui.Cmd|ui.Alt, ui.KeyDown)
	tester.Frame()
	if d.galleryOptions.size != 0 {
		t.Fatal("Gallery size shortcut did not make the cards smaller")
	}
	tester.Key(ui.Cmd|ui.Alt, ui.KeyUp)
	tester.Frame()
	if d.galleryOptions.size != 1 || !d.galleryOptions.contain {
		t.Fatalf("Gallery controls did not reach live view: %#v", d.galleryOptions)
	}
	button, ok := tester.AccessByRole(ui.RoleList, "Asset gallery")
	if !ok || button.Bounds.W <= 0 {
		t.Fatal("changing Gallery presentation lost the grid")
	}
	d.runOnUI(func() {
		d.assetViews.name = "Large and contained"
		d.saveCurrentAssetViewOnUI()
	})
	wait("save view")
	raw, err := settings.Get(path, savedAssetViewsKey)
	if err != nil {
		t.Fatal(err)
	}
	views, err := parseSavedAssetViews(raw)
	if err != nil || len(views) != 2 || views[0].ID != "from-wails" || views[1].Name != "Large and contained" {
		t.Fatalf("saved record lost the Wails preset or the new preset: views=%+v, err=%v", views, err)
	}

	reopened, otherDispatcher, otherTester := openArchivedAssetBrowser(t, path)
	d, dispatcher, tester = reopened, otherDispatcher, otherTester
	openCatalogDrawer(t, tester)
	d.runOnUI(d.loadAssetSavedViewsOnUI)
	wait("reload saved views after restart")
	applyFixtureSavedView(t, d, tester, "Large and contained")
	if !d.assetGallery || d.galleryOptions.size != 1 || !d.galleryOptions.contain || d.assetSort != assetsNameDescending {
		t.Fatalf("Gallery view did not restore after restart: gallery=%t, options=%+v, sort=%v", d.assetGallery, d.galleryOptions, d.assetSort)
	}
	d.runOnUI(d.deleteAssetSavedViewOnUI)
	wait("delete saved view")
	raw, err = settings.Get(path, savedAssetViewsKey)
	if err != nil {
		t.Fatal(err)
	}
	views, err = parseSavedAssetViews(raw)
	if err != nil || len(views) != 1 || views[0].ID != "from-wails" {
		t.Fatalf("delete did not preserve the other Wails view: views=%+v, err=%v", views, err)
	}
}

func TestSavedAssetViewsRejectMalformedRecordsAndMigratePlacement(t *testing.T) {
	const legacy = `[{"id":"old","name":"Older assets","search":"","status":"missing","placement":"placed","tagId":0,"sort":"recent","layout":"gallery"}]`
	views, err := parseSavedAssetViews(legacy)
	if err != nil || len(views) != 1 || views[0].Pairing != "" || views[0].Status != "missing" || views[0].Layout != "gallery" {
		t.Fatalf("legacy view did not retain fields with a neutral pairing filter: views=%+v, err=%v", views, err)
	}
	for _, raw := range []string{
		"null", "{}", "[null]", "[{}]",
		`[{"id":"x","name":"X","search":"","status":"active","pairing":"","tagId":null,"sort":"recent","layout":"list"}]`,
	} {
		if _, err := parseSavedAssetViews(raw); err == nil {
			t.Errorf("accepted malformed saved views: %s", raw)
		}
	}
}

func TestSavedAssetViewAppliesTagWithNoMatchesInSavedStatus(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedArchivedAssetsFixture(t, "saved tag")
	tags, err := (&service.TagService{}).ListTags(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	var tagID int64
	for _, tag := range tags {
		if tag.Name == "Archived only" {
			tagID = tag.ID
		}
	}
	if tagID == 0 {
		t.Fatal("missing archived-only tag")
	}
	views := []assetSavedView{
		{ID: "from-wails", Name: "Filtered active", Search: "active", Status: "active", TagID: tagID, Sort: "name-desc", Layout: "gallery"},
	}
	raw, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, savedAssetViewsKey, string(raw)); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	tester.Resize(float32(680), float32(480))

	openCatalogDrawer(t, tester)
	d.runOnUI(d.loadAssetSavedViewsOnUI)
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetViews.busy }, nil, "load saved views")
	tester.Frame()
	applyFixtureSavedView(t, d, tester, "Filtered active")
	if !d.assetGallery || d.assetStatus != assetStatusActive || d.assetSort != assetsNameDescending || d.assetSearch != "active" {
		t.Fatal("the valid saved view did not apply its controls")
	}
	if !tester.HasText("0 assets") || len(d.currentVisibleAssetIDsOnUI()) != 0 {
		t.Fatalf("the saved tag must filter out all unrelated assets: %q", tester.Texts())
	}
	d.runOnUI(d.saveCurrentAssetViewOnUI)
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetViews.busy }, nil, "save unmatched tag view")
	persisted, err := settings.Get(fixture.path, savedAssetViewsKey)
	if err != nil {
		t.Fatal(err)
	}
	views, err = parseSavedAssetViews(persisted)
	if err != nil || len(views) != 1 || views[0].TagID != tagID {
		t.Fatalf("saving an empty view must preserve its tag ID: %+v, %v", views, err)
	}
	tester.Frame()
	d.clearAssetFiltersAction()()
	tester.Frame()
	if len(d.currentVisibleAssetIDsOnUI()) == 0 {
		t.Fatal("clearing the saved filter did not return active assets")
	}
}

func TestSavedAssetViewKeepsVisibleSelection(t *testing.T) {
	isolateConfigDir(t)
	path, images := seedAssetSortAssets(t)
	const fixture = `[{"id":"ties","name":"Only ties","search":"tie","status":"active","pairing":"","tagId":0,"sort":"name-asc","layout":"gallery"}]`
	if err := (&service.SettingsService{}).Set(path, savedAssetViewsKey, fixture); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openArchivedAssetBrowser(t, path)
	tester.Resize(float32(1200), float32(1000))
	click := func(label string, mods ui.Modifiers) {
		t.Helper()
		tester.Advance(time.Second)
		if err := testerClickWith(tester, mods, label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	label := func(name string) string { return assetListItemLabel(images[name].ID, name) }
	openCatalogDrawer(t, tester)
	click(label("oldest.png"), 0)
	click(label("tie-a.png"), ui.Cmd)
	click(label("tie-b.png"), ui.Cmd)
	if d.selectedID != 0 || len(d.canvasDrawers.assetsSelection) != 3 {
		t.Fatalf("initial selection: %d, %v", d.selectedID, d.canvasDrawers.assetsSelection)
	}
	d.runOnUI(d.loadAssetSavedViewsOnUI)
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetViews.busy }, nil, "load saved views")
	tester.Frame()
	applyFixtureSavedView(t, d, tester, "Only ties")
	if !d.assetGallery {
		t.Fatal("saved view did not switch to Gallery")
	}
	if d.selectedID != 0 || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["tie-a.png"].ID, images["tie-b.png"].ID}) {
		t.Fatalf("saved view lost visible selection or kept a hidden asset: %d, %v", d.selectedID, d.canvasDrawers.assetsSelection)
	}
	for _, name := range []string{"tie-a.png", "tie-b.png"} {
		if !requirePageButton(t, tester, d, canvasPage, label(name)).Checked {
			t.Fatalf("%s lost its selected state", name)
		}
	}
	if _, found := tester.AccessByRole(ui.RoleButton, label("oldest.png")); found {
		t.Fatal("filtered-out asset is still present")
	}
	applyFixtureSavedView(t, d, tester, "Recent")
	if d.assetGallery {
		t.Fatal("Recent did not restore List")
	}
	if d.selectedID != 0 || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["tie-a.png"].ID, images["tie-b.png"].ID}) {
		t.Fatalf("switching back to List lost visible selection: %d, %v", d.selectedID, d.canvasDrawers.assetsSelection)
	}
}

// The floating drawer intentionally has no saved-view picker. Drive the
// retained Wails records through the catalog so compatibility is still checked.
func applyFixtureSavedView(t *testing.T, d *Desktop, tester *ui.Tester, label string) {
	t.Helper()
	views := append(slices.Clone(defaultAssetSavedViews), d.assetViews.views...)
	for _, view := range views {
		if view.Name == label {
			d.runOnUI(func() { d.applyAssetSavedViewOnUI(view) })
			tester.Frame()
			return
		}
	}
	t.Fatalf("saved view %q was not loaded", label)
}
