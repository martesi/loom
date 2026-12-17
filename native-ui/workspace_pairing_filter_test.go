package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestAssetsPairingFilterUsesLoadedRowsAndKeepsPreviewSelectionSafe(t *testing.T) {
	isolateConfigDir(t)
	path := filepath.Join(t.TempDir(), "Pairing filter")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"first.png", "second.png", "third.png"} {
		writePNG(t, filepath.Join(path, name), color.RGBA{R: uint8(80 + i*30), A: 255})
	}
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	images, err := (&service.LibraryService{}).ListImages(path, service.LibraryQuery{Status: "active"})
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if len(images) != 3 {
		_ = repository.Close()
		t.Fatalf("registered image count = %d, want 3", len(images))
	}
	// The first two active rows have a persisted relationship. The third remains unpaired.
	if _, err := repository.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (?, ?)`, images[0].ID, images[1].ID); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	recentRepository, err := repoapp.New(nil).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	t.Cleanup(desktop.Close)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Frame()
	recentLabel := fmt.Sprintf("Pairing filter, %s, 3 images, Opened just now", recentRepository.Path)
	if err := tester.Click(recentLabel); err != nil {
		t.Fatalf("open the seeded SQLite repository from Recent: %v; text=%v", err, tester.Texts())
	}
	tester.Frame()
	if desktop.workspace == nil || len(desktop.workspace.Assets) != 3 || !desktop.workspace.Assets[0].Paired || !desktop.workspace.Assets[1].Paired || desktop.workspace.Assets[2].Paired {
		t.Fatalf("loaded pairing rows = %#v", desktop.workspace)
	}
	openCatalogFilters(t, tester)
	if _, floating := tester.AccessByRole(ui.RoleDialog, "Asset filters"); floating {
		if _, ok := tester.AccessByRole(ui.RoleGroup, "Relationships"); !ok {
			t.Fatal("Relationships filter group is missing")
		}
		paired, ok := tester.AccessByRole(ui.RoleToggleButton, "Paired")
		if !ok || !paired.Focusable || paired.Checked {
			t.Fatalf("default Paired chip accessibility = %+v, found=%t", paired, ok)
		}
	} else {
		access, ok := tester.AccessNamed("Asset pairing")
		if !ok || access.Role != ui.RolePopUpButton || access.Value != "All" || access.Expanded || access.Expandable || !access.Focusable {
			t.Fatalf("pairing filter accessibility = %#v, found=%v", access, ok)
		}
	}
	if !tester.HasText("3 assets") {
		t.Fatal("all-filter count is not visible")
	}
	choosePairingFilter(t, tester, pairingPaired)
	if desktop.pairingFilter != pairingPaired || !tester.HasText("2 assets") {
		t.Fatalf("paired state/count = %v", desktop.pairingFilter)
	}
	requireDesktopPage(t, desktop, canvasPage)
	for _, row := range desktop.workspace.Assets[:2] {
		label := assetListItemLabel(row.ID, row.FileName)
		if _, found := tester.AccessByRole(ui.RoleButton, label); !found {
			t.Fatalf("paired row %q is not visible", label)
		}
	}
	third := desktop.workspace.Assets[2]
	if _, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(third.ID, third.FileName)); found {
		t.Fatal("unpaired row remains visible in Paired filter")
	}
	choosePairingFilter(t, tester, pairingUnpaired)
	if _, rowFound := tester.AccessByRole(ui.RoleButton, assetListItemLabel(third.ID, third.FileName)); desktop.pairingFilter != pairingUnpaired || !tester.HasText("1 asset") || !rowFound {
		t.Fatalf("unpaired state/count/row incorrect; filter=%v", desktop.pairingFilter)
	}

	// Select a paired drawer row while All is active, then exclude it through the mounted filter.
	choosePairingFilter(t, tester, pairingAll)
	target := desktop.workspace.Assets[0]
	clickDrawerPaletteControl(t, tester, assetListItemLabel(target.ID, target.FileName))
	if len(desktop.canvasDrawers.assetsSelection) != 1 {
		t.Fatal("drawer did not select a paired asset")
	}
	choosePairingFilter(t, tester, pairingUnpaired)
	if desktop.selectedID != 0 || len(desktop.canvasDrawers.assetsSelection) != 0 {
		t.Fatal("filtered row remained selected, or the drawer changed Canvas selection")
	}
	desktop.runOnUI(desktop.clearWorkspaceForRecent)
	if desktop.workspace != nil || desktop.pairingFilter != pairingAll {
		t.Fatalf("Back did not reset pairing filter: workspace=%#v filter=%v", desktop.workspace, desktop.pairingFilter)
	}
}

func TestPairingFilterRejectsStaleGeneration(t *testing.T) {
	rows := []service.LibraryRow{{ID: 1, Paired: true}, {ID: 2}}
	desktop := NewDesktop(nil)
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: "/repo"}, Assets: rows}
	desktop.selectedID = 1
	action := desktop.pairingFilterAction()
	desktop.generation++
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: "/other-repo"}, Assets: []service.LibraryRow{{ID: 1}}}
	action(pairingPaired)
	if desktop.pairingFilter != pairingAll || desktop.selectedID != 1 {
		t.Fatalf("stale action for reused row ID changed state: filter=%v selected=%d", desktop.pairingFilter, desktop.selectedID)
	}

	desktop.page = canvasPage
	tester := ui.NewTester(desktop.View, 800, 500)
	openCatalogFilters(t, tester)
	if _, visible := tester.AccessByRole(ui.RoleGroup, "Relationships"); !visible {
		t.Fatal("pairing filter is missing while repository is ready")
	}
	readyAction := desktop.pairingFilterAction()
	desktop.runOnUI(func() { desktop.loading = true })
	tester.Frame()
	readyAction(pairingPaired)
	if desktop.pairingFilterAction() != nil || desktop.pairingFilter != pairingAll {
		t.Fatal("loading repository accepted pairing actions")
	}
	desktop.runOnUI(func() { desktop.loading = false })
	tester.Frame()
	choosePairingFilter(t, tester, pairingPaired)
	if desktop.pairingFilter != pairingPaired {
		t.Fatal("pairing filter did not resume after loading")
	}
	desktop.Close()
	tester.Frame()
	if desktop.pairingFilter != pairingAll {
		t.Fatal("closing desktop retained its pairing filter")
	}
	if _, visible := tester.AccessByRole(ui.RoleGroup, "Relationships"); visible {
		t.Fatal("pairing filter stayed visible after closing")
	}
}

func TestAssetsPairingFilterKeyboardEscapeAndEmptyMatches(t *testing.T) {
	isolateConfigDir(t)
	repository := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "No paired rows"))
	workspace, err := LoadWorkspace(repository)
	if err != nil {
		t.Fatal(err)
	}
	if len(workspace.Assets) != 1 || workspace.Assets[0].Paired {
		t.Fatalf("empty-match SQLite fixture = %#v", workspace.Assets)
	}
	desktop := NewDesktop(nil)
	desktop.workspace = workspace
	desktop.page = canvasPage
	t.Cleanup(desktop.Close)
	tester := ui.NewTester(desktop.View, float32(900), float32(600))
	tester.Frame()
	openCatalogFilters(t, tester)
	if _, floating := tester.AccessByRole(ui.RoleDialog, "Asset filters"); floating {
		assertFloatingPairingDismissal(t, desktop, tester)
		return
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	if popupTrigger, ok := tester.AccessNamed("Asset pairing"); !ok || popupTrigger.Role != ui.RolePopUpButton || !popupTrigger.Expanded {
		t.Fatalf("open pairing filter accessibility = %#v, found=%v", popupTrigger, ok)
	}
	if _, open := tester.AccessNamed("Paired"); !open {
		t.Fatal("pairing popup did not open before Escape")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if popupTrigger, ok := tester.AccessNamed("Asset pairing"); !ok || popupTrigger.Role != ui.RolePopUpButton || popupTrigger.Expanded || !tester.Focused("Asset pairing") {
		t.Fatalf("Escape did not dismiss filter popup and retain trigger focus: accessibility=%#v found=%v focused=%v", popupTrigger, ok, tester.Focused("Asset pairing"))
	}
	if _, open := tester.AccessNamed("Paired"); open || desktop.pairingFilter != pairingAll {
		t.Fatalf("Escape left popup open or changed the filter: open=%v filter=%v", open, desktop.pairingFilter)
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	if _, open := tester.AccessNamed("Paired"); !open {
		t.Fatal("pairing popup did not open before the outside click")
	}
	// Click outside the measured listbox in the detail pane, without
	// unmounting Assets.
	popup, ok := mountedAssetFilterListBox(tester)
	if !ok || popup.Bounds.W <= 0 || popup.Bounds.H <= 0 {
		t.Fatalf("open pairing popup accessibility bounds = %#v, found=%v", popup, ok)
	}
	const outsideX, outsideY = float32(800), float32(500)
	if outsideX >= popup.Bounds.X && outsideX < popup.Bounds.X+popup.Bounds.W &&
		outsideY >= popup.Bounds.Y && outsideY < popup.Bounds.Y+popup.Bounds.H {
		t.Fatalf("outside click (%v, %v) falls inside popup bounds %#v", outsideX, outsideY, popup.Bounds)
	}
	tester.ClickAt(ui.Point{X: outsideX, Y: outsideY})
	tester.Frame()
	if _, open := tester.AccessNamed("Paired"); open || desktop.pairingFilter != pairingAll || desktop.page != canvasPage {
		t.Fatalf("outside click did not dismiss the popup while Assets stayed mounted: open=%v filter=%v page=%v", open, desktop.pairingFilter, desktop.page)
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	if _, open := tester.AccessNamed("Paired"); !open {
		t.Fatal("pairing popup did not reopen before the Canvas click")
	}
	canvas, ok := tester.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !ok {
		t.Fatal("Canvas surface is missing")
	}
	tester.ClickAt(ui.Point{X: canvas.Bounds.X + canvas.Bounds.W - 60, Y: canvas.Bounds.Y + canvas.Bounds.H - 60})
	tester.Frame()
	if _, open := tester.AccessNamed("Paired"); open || desktop.pairingFilter != pairingAll || !desktop.drawerAssetsVisibleOnUI() {
		t.Fatal("Canvas press should dismiss the popup without changing filter or closing the drawer")
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingPaired || !tester.HasText("0 assets") || !tester.HasText("No paired assets in this repository.") {
		t.Fatalf("empty Paired state/count/message incorrect: filter=%v text=%q", desktop.pairingFilter, tester.Texts())
	}
}

// The shipping surface has one popover for several filter-chip groups;
// pressing Escape or clicking away must never select a chip.
func assertFloatingPairingDismissal(t *testing.T, d *Desktop, tester *ui.Tester) {
	t.Helper()
	open := func() {
		t.Helper()
		openCatalogFilters(t, tester)
		if chip, found := tester.AccessByRole(ui.RoleToggleButton, "Paired"); !found || chip.Checked || !chip.Focusable {
			t.Fatalf("open Paired chip = %+v, found=%t", chip, found)
		}
	}
	closed := func(gesture string) {
		t.Helper()
		if _, shown := tester.AccessByRole(ui.RoleDialog, "Asset filters"); shown ||
			d.pairingFilter != pairingAll || !d.drawerAssetsVisibleOnUI() {
			t.Fatalf("%s left filters open or changed the drawer/filter", gesture)
		}
	}
	open()
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	closed("Escape")
	if !tester.Focused("Filter assets") {
		t.Fatal("Escape did not return focus to the filter trigger")
	}
	open()
	panel, found := tester.AccessByRole(ui.RoleDialog, "Asset filters")
	outside := ui.Point{X: 800, Y: 500}
	if !found || rectContainedBy(ui.Rect{X: outside.X, Y: outside.Y, W: 1, H: 1}, panel.Bounds) {
		t.Fatalf("test point is not outside the open filter popover: %+v", panel.Bounds)
	}
	tester.ClickAt(outside)
	tester.Frame()
	closed("outside click")
	open()
	choosePairingFilter(t, tester, pairingPaired)
	if d.pairingFilter != pairingPaired || !tester.HasText("0 assets") || !tester.HasText("No paired assets in this repository.") {
		t.Fatalf("empty Paired state/count/message incorrect: %q", tester.Texts())
	}
}
