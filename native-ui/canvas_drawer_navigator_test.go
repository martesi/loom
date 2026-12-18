package nativeui

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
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
	click("Pin Assets drawer")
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

func TestNativeCanvasDrawerReusesSearchFoldersAndBrowseControls(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	if err := os.Mkdir(filepath.Join(fixture.path, "album"), 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(fixture.path, "album", "nested.png"), color.RGBA{R: 100, G: 170, B: 60, A: 255})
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
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	click("Pin Assets drawer")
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
	if _, visible := tester.AccessByRole(ui.RoleGroup, "Active asset filters"); !visible {
		t.Fatal("search chip is missing")
	}
	click("Remove search filter: b.png")
	if !tester.HasText("3 assets") || d.assetSearch != "" ||
		!slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["b.png"]}) {
		t.Fatalf("removing search did not expand results and preserve selection: %q", tester.Texts())
	}
	click("Asset gallery view")
	click("Larger gallery cards")
	if !tester.HasText("Size 3") || d.galleryOptions.size != 1 {
		t.Fatal("visible Gallery size controls did not update density")
	}
	click("Folders")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder != nil && d.assetFolder.pending }, nil, "drawer root folder")
	tester.Frame()
	click("Folder: album")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder != nil && d.assetFolder.pending }, nil, "drawer nested folder")
	tester.Frame()
	if d.assetFolder == nil || d.assetFolder.path != "album" || !tester.HasText("nested.png") || d.page != canvasPage {
		t.Fatal("drawer did not navigate the shared folder route while Canvas stayed open")
	}
	if _, gallery := tester.AccessByRole(ui.RoleRegion, "Asset gallery"); gallery {
		t.Fatal("Folders incorrectly kept the Gallery layout")
	}
	if !d.assetGallery {
		t.Fatal("Folders incorrectly changed the saved All Assets layout")
	}
	click("Select all files in folder")
	if !tester.HasText("1 selected") || len(d.canvasDrawers.assetsSelection) != 1 {
		t.Fatalf("Select all files did not select the nested image: %v", d.canvasDrawers.assetsSelection)
	}
	click("All Assets")
	if !d.assetGallery {
		t.Fatal("All Assets did not restore the Gallery layout")
	}
	click("Filters")
	if _, ok := tester.AccessByRole(ui.RolePopUpButton, "Asset sort"); !ok {
		t.Fatal("drawer did not mount the native Assets sort control")
	}
	if _, ok := tester.AccessByRole(ui.RolePopUpButton, "Saved asset view"); !ok && !tester.HasText("Loading saved views…") {
		t.Fatal("drawer did not mount native saved views")
	}
	if d.selectedID != fixture.ids["a.png"] || d.page != canvasPage {
		t.Fatal("Assets search, folder or view routes changed the Canvas selection")
	}
}

func TestNativeCanvasDrawerMenuRevealPreservesSelectionAndSkipsDiscovery(t *testing.T) {
	fixture, parent := seedAssetFolderRevealFixture(t)
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	card := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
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
	click("Pin Assets drawer")
	click(assetListItemLabel(fixture.ids["b.png"], "b.png"))
	unregistered := filepath.Join(fixture.path, parent, "do-not-discover.png")
	writePNG(t, unregistered, color.RGBA{R: 130, A: 255})
	label := assetListItemLabel(fixture.ids["a.png"], "a.png")
	if err := tester.RightClick(label); err != nil {
		t.Fatal(err)
	}
	click("Show in Folders")
	awaitAssetFolderRevealFixture(t, d, dispatcher, tester)
	if d.assetFolder == nil || d.assetFolder.path != parent || !tester.Focused(label) ||
		d.page != canvasPage || d.selectedID != fixture.ids["c.png"] ||
		!slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["b.png"]}) {
		t.Fatal("drawer reveal changed Canvas or drawer selection, or missed the verified row")
	}
	rows, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "all"})
	if err != nil || slices.ContainsFunc(rows, func(row service.LibraryRow) bool { return row.FilePath == unregistered }) {
		t.Fatalf("drawer reveal discovered unrelated media: %v", err)
	}
	tester.Key(ui.Cmd|ui.Shift, ui.Key1)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleList, "Asset gallery"); !ok || d.assetFolder != nil ||
		d.page != canvasPage || d.selectedID != fixture.ids["c.png"] {
		t.Fatal("Gallery shortcut did not use All Assets while staying in Canvas")
	}
}

func TestNativeCanvasDrawerLightboxOnlyFromFolders(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	id := fixture.ids["b.png"]
	label := assetListItemLabel(id, "b.png")
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	doubleClick := func() {
		t.Helper()
		tester.Advance(time.Second)
		bounds, found := tester.Find(label)
		if !found {
			t.Fatalf("missing %q: %q", label, tester.Texts())
		}
		tester.ClickAt(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
		if d.lightbox != nil {
			t.Fatal("single click opened Lightbox")
		}
		tester.ClickCount(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2}, 2)
		tester.Frame()
	}
	doubleClick()
	if d.lightbox != nil || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) {
		t.Fatal("All Assets List did not select the row without preview")
	}
	tester.Advance(time.Second)
	if err := tester.RightClick(label); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleMenuItem, "Open image preview"); ok {
		t.Fatal("Assets row menu still offers native-only Preview")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	clickDrawerPaletteControl(t, tester, "Search Assets")
	tester.Type("b.png")
	tester.Frame()
	clickDrawerPaletteControl(t, tester, "Asset gallery view")
	doubleClick()
	if d.lightbox != nil || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) {
		t.Fatal("All Assets Gallery did not select the row without preview")
	}
	clickDrawerPaletteControl(t, tester, "Folders")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder != nil && d.assetFolder.pending }, nil, "root folder")
	tester.Frame()
	doubleClick()
	if d.lightbox == nil || d.lightbox.position.id != id || d.page != canvasPage {
		t.Fatal("Folders List did not open the exact double-clicked image")
	}
}

func TestNativeCanvasNavigatorCommandsOpenDrawerWithoutLeavingCanvas(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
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
	runWorkspaceCommand(t, d, tester, "show-folders")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder != nil && d.assetFolder.pending }, nil, "drawer root folder")
	tester.Frame()
	assertPage()
	if d.assetFolder == nil || d.assetFolder.path != "" {
		t.Fatal("Show Folders did not open the root")
	}
	runWorkspaceCommand(t, d, tester, "focus-asset-search")
	tester.Frame()
	assertPage()
	if d.assetFolder != nil || !tester.Focused("Search Assets") {
		t.Fatalf("search command did not focus All Assets search: %q", tester.Texts())
	}
}
