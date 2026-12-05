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
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	t.Cleanup(desktop.Close)
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Frame()
	recentLabel := fmt.Sprintf("Pairing filter, %s, 3 images, Opened just now", path)
	if err := tester.Click(recentLabel); err != nil {
		t.Fatalf("open the seeded SQLite repository from Recent: %v; text=%v", err, tester.Texts())
	}
	tester.Frame()
	if desktop.workspace == nil || len(desktop.workspace.Assets) != 3 || !desktop.workspace.Assets[0].Paired || !desktop.workspace.Assets[1].Paired || desktop.workspace.Assets[2].Paired {
		t.Fatalf("loaded pairing rows = %#v", desktop.workspace)
	}
	if access, ok := tester.Access("Asset pairing"); !ok || access.Role != ui.RoleComboBox {
		t.Fatalf("pairing filter accessibility = %#v, found=%v", access, ok)
	}
	if access, _ := tester.Access("Asset pairing"); !access.Focusable {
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
	for _, row := range desktop.workspace.Assets[:2] {
		label := fmt.Sprintf("%s · %d", row.FileName, row.ID)
		if !tester.HasText(label) {
			t.Fatalf("paired row %q is not visible", label)
		}
	}
	third := desktop.workspace.Assets[2]
	if tester.HasText(fmt.Sprintf("%s · %d", third.FileName, third.ID)) {
		t.Fatal("unpaired row remains visible in Paired filter")
	}
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingUnpaired || !tester.HasText("1 shown of 3 active") || !tester.HasText(fmt.Sprintf("%s · %d", third.FileName, third.ID)) {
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
}

func TestPairingFilterRejectsStaleGeneration(t *testing.T) {
	rows := []service.LibraryRow{{ID: 1, Paired: true}, {ID: 2}}
	desktop := NewDesktop(nil)
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: "/repo"}, Assets: rows}
	action := desktop.pairingFilterAction()
	desktop.generation++
	action(pairingPaired)
	if desktop.pairingFilter != pairingAll {
		t.Fatalf("stale action changed filter to %v", desktop.pairingFilter)
	}
	desktop.Close()
}
