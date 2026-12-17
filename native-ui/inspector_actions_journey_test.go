package nativeui

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativePaletteCompressionUsesActiveSelection(t *testing.T) {
	if !service.LightboxExportSupported() {
		t.Skip("Compression is unavailable on this platform")
	}
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	paths := []string{"a.png", "b.png", "c.png"}
	originals := make(map[string][]byte, len(paths))
	for _, name := range paths {
		value, err := os.ReadFile(filepath.Join(fixture.path, name))
		if err != nil {
			t.Fatal(err)
		}
		originals[name] = value
	}
	settings := &service.SettingsService{}
	for key, value := range map[string]string{"mode": "replace", "format": "webp", "max_width": ""} {
		if err := settings.Set(fixture.path, assetCompressionSettingsPrefix+key, value); err != nil {
			t.Fatal(err)
		}
	}
	assertOriginals := func() {
		t.Helper()
		for _, name := range paths {
			value, err := os.ReadFile(filepath.Join(fixture.path, name))
			if err != nil || !bytes.Equal(value, originals[name]) {
				t.Fatalf("original %s changed before an explicit replacement: %v", name, err)
			}
		}
	}
	openCompression := func(want []int64) *assetCompressionDialog {
		t.Helper()
		openPaletteCommand(t, tester, "compress selected assets")
		awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetCompression != nil && d.assetCompression.loading }, nil, "compression settings")
		tester.Frame()
		state := d.assetCompression
		if _, ok := tester.AccessByRole(ui.RoleDialog, "Compress images"); !ok || state == nil || d.inspector != nil {
			t.Fatalf("palette did not open the shared standalone compression dialog: %q", tester.Texts())
		}
		var got []int64
		for _, row := range state.rows {
			got = append(got, row.ID)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("modal scopes to %v, want active surface %v", got, want)
		}
		return state
	}
	canvasID := fixture.ids["c.png"]
	clickCanvasAsset(t, tester, d, canvasID, "c.png")
	openCompression([]int64{canvasID})
	if operation, ok := tester.AccessByRole(ui.RoleButton, "Replace original"); !ok || operation.Disabled {
		t.Fatal("persisted replace mode did not name its explicit action")
	}
	clickDrawerPaletteControl(t, tester, "Close operation")
	assertOriginals()

	openCatalogDrawer(t, tester)
	clickDrawerPaletteControl(t, tester, "Pin Assets drawer")
	a, b := fixture.ids["a.png"], fixture.ids["b.png"]
	clickDrawerPaletteControl(t, tester, assetListItemLabel(a, "a.png"))
	if err := testerClickWith(tester, ui.Cmd, assetListItemLabel(b, "b.png")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	state := openCompression([]int64{a, b})
	if operation, ok := tester.AccessByRole(ui.RoleButton, "Replace originals"); !ok || operation.Disabled {
		t.Fatal("batch replace did not name its explicit action")
	}
	for _, name := range []string{"Maximum width", "Maximum height"} {
		field, ok := tester.AccessNamed(name)
		if !ok || field.Placeholder != "Original" || field.Value != "" {
			t.Fatalf("unchanged size for %q was not blank with Original as its hint: %+v", name, field)
		}
	}
	assertOriginals()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		clickDrawerPaletteControl(t, tester, "Close operation")
		return
	}
	clickDrawerPaletteControl(t, tester, "Compression result")
	clickDrawerPaletteControl(t, tester, "Create compressed copy")
	clickDrawerPaletteControl(t, tester, "Maximum width")
	tester.Type("0")
	clickDrawerPaletteControl(t, tester, "Compress")
	if state.commandID != 0 || !tester.HasText("Enter a whole size from 1 to 65535, or leave it blank to keep the original.") {
		t.Fatalf("zero did not remain an invalid explicit size: command=%d %q", state.commandID, tester.Texts())
	}
	clickDrawerPaletteControl(t, tester, "Maximum width")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("16")
	clickDrawerPaletteControl(t, tester, "Compress")
	awaitRepositoryPhase(t, dispatcher, func() bool { return state.loading || state.commandID != 0 }, nil, "compression results")
	tester.Frame()
	if state.notice != "2 compressed" || state.options.width != 16 || d.selectedID != canvasID || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{a, b}) {
		t.Fatalf("batch changed the selection or did not compress exactly two: Canvas=%d Assets=%v notice=%q",
			d.selectedID, d.canvasDrawers.assetsSelection, state.notice)
	}
	assertOriginals()
	for _, name := range []string{"a.webp", "b.webp"} {
		row := rowForName(d.workspace.Assets, name)
		if row.ID == 0 || row.ID == a || row.ID == b {
			t.Fatalf("copy did not produce independent image %s: %+v", name, row)
		}
	}
	if row := rowForName(d.workspace.Assets, "c.webp"); row.ID != 0 {
		t.Fatalf("batch also copied the unrelated Canvas selection: %+v", row)
	}
}
