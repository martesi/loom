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
	tester.ClickAt(a.X+a.W/2, a.Y+a.H/2)
	tester.Frame()
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	click("Pin Assets")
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
		if ok && row.Bounds.Y+row.Bounds.H/2 < gallery.Bounds.Y+gallery.Bounds.H {
			click(label)
			galleryChoice = fixture.ids[name]
			break
		}
	}
	if galleryChoice == 0 || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{galleryChoice}) {
		t.Fatal("visible Gallery card did not update the shared navigator selection")
	}
	a = canvasPointerCard(t, tester, fixture, "a.png", true)
	tester.ClickAt(a.X+a.W/2, a.Y+a.H/2)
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
	tester.ClickAt(card.X+card.W/2, card.Y+card.H/2)
	tester.Frame()
	click("Pin Assets")
	click("Search Assets")
	tester.Type("b.png")
	tester.Frame()
	if _, got := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids["c.png"], "c.png")); got {
		t.Fatal("drawer search did not filter Assets")
	}
	if _, got := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids["b.png"], "b.png")); !got {
		t.Fatal("drawer search removed the matching asset")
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
	click("All assets")
	click("Browse controls")
	if _, ok := tester.AccessByRole(ui.RolePopUpButton, "Asset sort"); !ok {
		t.Fatal("drawer did not mount the native Assets sort control")
	}
	if !tester.HasText("Saved views") {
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
	tester.ClickAt(card.X+card.W/2, card.Y+card.H/2)
	tester.Frame()
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	click("Pin Assets")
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
