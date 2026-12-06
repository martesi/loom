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
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Frame()
	recentLabel := fmt.Sprintf("Pairing filter, %s, 3 images, Opened just now", recentRepository.Path)
	if err := tester.Click(recentLabel); err != nil {
		t.Fatalf("open the seeded SQLite repository from Recent: %v; text=%v", err, tester.Texts())
	}
	tester.Frame()
	if desktop.workspace == nil || len(desktop.workspace.Assets) != 3 || !desktop.workspace.Assets[0].Paired || !desktop.workspace.Assets[1].Paired || desktop.workspace.Assets[2].Paired {
		t.Fatalf("loaded pairing rows = %#v", desktop.workspace)
	}
	access, ok := tester.Access("Asset pairing")
	if !ok || access.Role != ui.RolePopUpButton || access.HasPopup != ui.PopupListBox || access.Value != "All" || access.Expanded || access.Expandable {
		t.Fatalf("pairing filter accessibility = %#v, found=%v", access, ok)
	}
	if !access.Focusable {
		t.Fatal("pairing filter is not keyboard focusable")
	}
	if !tester.HasText("3 shown of 3 active") {
		t.Fatal("all-filter count is not visible")
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingPaired || !tester.HasText("2 shown of 3 active") {
		t.Fatalf("paired state/count = %v", desktop.pairingFilter)
	}
	requireDesktopPage(t, desktop, assetsPage)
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
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if _, rowFound := tester.AccessByRole(ui.RoleButton, assetListItemLabel(third.ID, third.FileName)); desktop.pairingFilter != pairingUnpaired || !tester.HasText("1 shown of 3 active") || !rowFound {
		t.Fatalf("unpaired state/count/row incorrect; filter=%v", desktop.pairingFilter)
	}

	// A selected row that is filtered out is cleared through the normal selection path.
	desktop.selectAsset(desktop.workspace.Assets[0].ID)
	desktop.ensurePreviewBitmap()
	desktop.previewPixels.Set(0, 0, color.RGBA{R: 255, A: 255})
	setFilter := desktop.pairingFilterAction()
	setFilter(pairingUnpaired) // selecting the already-active filter preserves the matching selection only
	if desktop.selectedID != 0 || desktop.previewStatus.Kind != previewViewIdle || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatalf("filtered selection was not cleared safely: selected=%d status=%v pixel=%v", desktop.selectedID, desktop.previewStatus.Kind, desktop.previewPixels.RGBAAt(0, 0))
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("return to Recent: %v", err)
	}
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

	tester := ui.NewTester(desktop.View, 800, 500)
	tester.Frame()
	if _, visible := tester.Access("Asset pairing"); !visible {
		t.Fatal("pairing filter is missing while repository is ready")
	}
	desktop.loading = true
	tester.Frame()
	if _, visible := tester.Access("Asset pairing"); visible {
		t.Fatal("pairing control remained visible while loading")
	}
	desktop.loading = false
	tester.Frame()
	if _, visible := tester.Access("Asset pairing"); !visible {
		t.Fatal("pairing filter did not return after loading")
	}
	desktop.pairingFilter = pairingPaired
	desktop.Close()
	tester.Frame()
	if desktop.pairingFilter != pairingAll {
		t.Fatalf("closing desktop retained filter %v", desktop.pairingFilter)
	}
	if _, visible := tester.Access("Asset pairing"); visible {
		t.Fatal("pairing control remained visible after close")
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
	t.Cleanup(desktop.Close)
	tester := ui.NewTester(desktop.View, 900, 600)
	tester.Frame()
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	if popupTrigger, ok := tester.Access("Asset pairing"); !ok || popupTrigger.HasPopup != ui.PopupListBox || !popupTrigger.Expanded {
		t.Fatalf("open pairing filter accessibility = %#v, found=%v", popupTrigger, ok)
	}
	if _, open := tester.Access("Paired"); !open {
		t.Fatal("pairing popup did not open before Escape")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if popupTrigger, ok := tester.Access("Asset pairing"); !ok || popupTrigger.HasPopup != ui.PopupListBox || popupTrigger.Expanded || !tester.Focused("Asset pairing") {
		t.Fatalf("Escape did not dismiss filter popup and retain trigger focus: accessibility=%#v found=%v focused=%v", popupTrigger, ok, tester.Focused("Asset pairing"))
	}
	if _, open := tester.Access("Paired"); open || desktop.pairingFilter != pairingAll {
		t.Fatalf("Escape left popup open or changed the filter: open=%v filter=%v", open, desktop.pairingFilter)
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	if _, open := tester.Access("Paired"); !open {
		t.Fatal("pairing popup did not open before the outside click")
	}
	// Click outside the measured listbox in the detail pane, without
	// unmounting Assets.
	popup, ok := tester.AccessByRole(ui.RoleListBox, "")
	if !ok || popup.Bounds.W <= 0 || popup.Bounds.H <= 0 {
		t.Fatalf("open pairing popup accessibility bounds = %#v, found=%v", popup, ok)
	}
	const outsideX, outsideY = float32(800), float32(500)
	if outsideX >= popup.Bounds.X && outsideX < popup.Bounds.X+popup.Bounds.W &&
		outsideY >= popup.Bounds.Y && outsideY < popup.Bounds.Y+popup.Bounds.H {
		t.Fatalf("outside click (%v, %v) falls inside popup bounds %#v", outsideX, outsideY, popup.Bounds)
	}
	tester.ClickAt(outsideX, outsideY)
	tester.Frame()
	if _, open := tester.Access("Paired"); open || desktop.pairingFilter != pairingAll || desktop.page != assetsPage {
		t.Fatalf("outside click did not dismiss the popup while Assets stayed mounted: open=%v filter=%v page=%v", open, desktop.pairingFilter, desktop.page)
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	if _, open := tester.Access("Paired"); !open {
		t.Fatal("pairing popup did not reopen before the Canvas click")
	}
	canvas, ok := tester.Access("Canvas")
	if !ok {
		t.Fatal("Canvas page control is missing")
	}
	tester.ClickAt(canvas.Bounds.X+canvas.Bounds.W/2, canvas.Bounds.Y+canvas.Bounds.H/2)
	tester.Frame()
	if _, open := tester.Access("Paired"); open || desktop.pairingFilter != pairingAll || desktop.page != assetsPage {
		t.Fatalf("outside click on Canvas did not dismiss the popup while Assets stayed mounted: open=%v filter=%v page=%v", open, desktop.pairingFilter, desktop.page)
	}
	if err := tester.Click("Canvas"); err != nil {
		t.Fatalf("navigate to Canvas after popup dismissal: %v", err)
	}
	if desktop.page != canvasPage {
		t.Fatalf("Canvas click did not navigate after popup dismissal: page=%v", desktop.page)
	}
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingPaired || !tester.HasText("0 shown of 1 active") || !tester.HasText("No paired assets in this repository.") {
		t.Fatalf("empty Paired state/count/message incorrect: filter=%v text=%q", desktop.pairingFilter, tester.Texts())
	}
}
