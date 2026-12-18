package nativeui

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeNarrowInspectorActionsUseTheAssetItShows(t *testing.T) {
	for _, action := range []string{"Archive", "Palette Archive", "Move to trash", "Compress"} {
		t.Run(action, func(t *testing.T) {
			d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
			tester.Resize(float32(680), float32(480))
			tester.Frame()
			canvasID, assetID := fixture.ids["a.png"], fixture.ids["b.png"]
			clickCanvasAsset(t, tester, d, canvasID, "a.png")
			openCatalogDrawer(t, tester)
			clickDrawerPaletteControl(t, tester, assetListItemLabel(assetID, "b.png"))
			tester.Key(ui.Cmd, ui.KeyI)
			awaitInspectorReady(t, d, dispatcher, tester)
			if d.drawerAssetsVisibleOnUI() || d.selectedID != canvasID || d.inspector == nil ||
				len(d.inspector.records) != 1 || d.inspector.records[0].image.ID != assetID {
				t.Fatal("fixture did not preserve independent Canvas and Inspector Assets selection")
			}
			if field, ok := tester.AccessNamed("File path"); !ok || field.Disabled || field.Value != "b.png" {
				t.Fatalf("the Inspector did not offer the exact asset's file path: %+v", field)
			}
			expectWorkspaceActionAvailability(t, d, tester, "Preview", false)
			if action == "Compress" {
				if !service.LightboxExportSupported() {
					t.Skip("Compression is unavailable on this platform")
				}
				runWorkspaceCommand(t, d, tester, "compress-selection")
				if state := d.assetCompression; state == nil || len(state.rows) != 1 || state.rows[0].ID != assetID {
					t.Fatalf("Compression did not capture the exact Inspector asset: %q", tester.Texts())
				}
				clickDrawerPaletteControl(t, tester, "Close operation")
				if d.assetLifecycleCommandID != 0 {
					t.Fatal("closing Compression changed the asset")
				}
				return
			}
			if action == "Palette Archive" {
				runWorkspaceCommand(t, d, tester, "archive-selection")
			} else {
				clickNarrowInspectorAction(t, tester, action)
			}
			if action == "Move to trash" {
				if d.trashConfirmation == nil || !slices.Equal(d.trashConfirmation.request.ids, []int64{assetID}) ||
					!tester.HasText("Move 1 asset to trash?") {
					t.Fatalf("Trash did not ask about only the visible Inspector asset: %q", tester.Texts())
				}
				clickDrawerPaletteControl(t, tester, "Cancel")
				if d.assetLifecycleCommandID != 0 || d.trashConfirmation != nil {
					t.Fatal("Cancel changed the asset before confirmation")
				}
				clickNarrowInspectorAction(t, tester, action)
				clickDrawerPaletteControl(t, tester, "Move to trash")
			}
			if d.assetLifecycleCommandID == 0 {
				t.Fatalf("%s did not start: %q", action, tester.Texts())
			}
			awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetLifecycleCommandID != 0 }, nil, "Inspector lifecycle")
			tester.Frame()
			api := &service.ImageService{}
			canvas, err := api.GetImage(fixture.path, canvasID)
			if err != nil || canvas.Archived || canvas.Trashed {
				t.Fatalf("action changed the unrelated Canvas asset: %+v %v", canvas, err)
			}
			asset, err := api.GetImage(fixture.path, assetID)
			trash := action == "Move to trash"
			if err != nil || asset.Archived != !trash || asset.Trashed != trash {
				t.Fatalf("action did not change only the displayed Inspector asset: %+v %v", asset, err)
			}
		})
	}
}

func clickNarrowInspectorAction(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	for range 12 {
		panel, panelOK := tester.AccessByRole(ui.RoleRegion, "Inspector details")
		if !panelOK {
			t.Fatal("Inspector body is missing")
		}
		button, existing := tester.AccessByRole(ui.RoleButton, label)
		if existing && rectContainedBy(button.Bounds, panel.Bounds) {
			if button.Disabled {
				t.Fatalf("Inspector action %q is disabled", label)
			}
			tester.Advance(time.Second)
			tester.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
			tester.Frame()
			return
		}
		tester.Scroll(ui.Point{X: panel.Bounds.X + panel.Bounds.W/2, Y: panel.Bounds.Y + panel.Bounds.H/2}, 0, 280)
		tester.Frame()
	}
	t.Fatalf("Inspector action %q is not reachable: %q", label, tester.Texts())
}
