package nativeui

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestNativeClipboardPasteShowsColdPNG(t *testing.T) {
	report := requireColdPNGEncoder(t)
	isolateConfigDir(t)
	root := t.TempDir()
	const sourceName = "clipboard-source.png"
	const pastedName = "clipboard-source (1).png"
	const width, height = 250, 180
	pixels := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(color.RGBA{G: 245, A: 255}), image.Point{}, draw.Src)
	var want bytes.Buffer
	if err := png.Encode(&want, pixels); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, sourceName), want.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	d, dispatcher, tester := openNativeArrangeJourney(t, root, 680, 480)
	clipboard := &fixtureFileClipboard{}
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = t.TempDir()
	})
	original := rowForName(d.workspace.Assets, sourceName)
	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(original.ID, sourceName))
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, d, dispatcher, tester)
	if d.drawerAssetsVisibleOnUI() || !d.inspector.docked || !d.inspector.scope.drawer {
		t.Fatal("the compact Inspector did not retain the closed Assets drawer's selection")
	}
	tester.Key(ui.Cmd, ui.KeyC)
	awaitFixtureClipboardWrite(t, dispatcher, tester, clipboard)
	tester.Key(ui.Cmd, ui.KeyV)
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()

	pasted := rowForName(d.workspace.Assets, pastedName)
	if pasted.ID <= 0 || pasted.ID == original.ID {
		t.Fatalf("Paste did not select a distinct published Asset: %+v", pasted)
	}
	repo, err := store.OpenReadOnly(t.Context(), d.workspace.Repository.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	var gotWidth, gotHeight int
	var gotBytes int64
	var placed bool
	err = repo.DB.QueryRowContext(t.Context(), `SELECT COALESCE(width, 0), COALESCE(height, 0),
		COALESCE(file_size, 0), canvas_x IS NOT NULL OR canvas_y IS NOT NULL OR canvas_w IS NOT NULL OR canvas_h IS NOT NULL
		FROM images WHERE id = ?`, pasted.ID).Scan(&gotWidth, &gotHeight, &gotBytes, &placed)
	if err != nil {
		t.Fatal(err)
	}
	if gotWidth != width || gotHeight != height || gotBytes != int64(want.Len()) || placed {
		t.Errorf("without a rescan, pasted row is %d × %d, %d bytes, placed=%t; want %d × %d, %d bytes, unplaced",
			gotWidth, gotHeight, gotBytes, placed, width, height, want.Len())
	}
	for _, name := range []string{sourceName, pastedName} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !bytes.Equal(got, want.Bytes()) {
			t.Errorf("%q does not contain the exact synthetic PNG bytes: %v", name, err)
		}
	}

	key := canvasPosterKey{id: pasted.ID}
	awaitRepositoryPhase(t, dispatcher, func() bool {
		d.preview.mu.Lock()
		defer d.preview.mu.Unlock()
		return !d.preview.canvasPosters.done[key]
	}, tester.Frame, "pasted PNG preview")
	if d.canvasPosterBitmaps[key] == nil {
		t.Fatal("settled pasted Assets row has a blank thumbnail")
	}
	tester.Frame()
	image, visible := tester.AccessByRole(ui.RoleImage, pastedName)
	if !visible || !canvasPosterHasFixturePixels(tester.Image(), image.Bounds) {
		t.Fatalf("compact Inspector did not paint the pasted PNG: %+v", image)
	}
	if !tester.HasText("250 × 180 · Unplaced") {
		t.Fatal("compact Inspector did not show the pasted PNG dimensions and placement")
	}
	if _, err := os.Lstat(report); !os.IsNotExist(err) {
		t.Fatalf("preview retained inherited FFREPORT: %v", err)
	}
}
