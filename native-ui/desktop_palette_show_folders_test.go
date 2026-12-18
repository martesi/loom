package nativeui

import (
	"image/color"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativePaletteShowInFoldersKeepsCanvas(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		width, height int
		inspector     bool
	}{{"closed Inspector", 1200, 800, false}, {"narrow open Inspector", 680, 480, true}} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture, parent := seedAssetFolderRevealFixture(t)
			if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
				t.Fatal(err)
			}
			d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, scenario.width, scenario.height)
			writePNG(t, filepath.Join(fixture.path, parent, "unregistered.png"), color.RGBA{R: 161, A: 255})
			id := fixture.ids["a.png"]
			clickCanvasAsset(t, tester, d, id, "a.png")
			if scenario.inspector {
				tester.Key(ui.Cmd, ui.KeyI)
				awaitInspectorReady(t, d, dispatcher, tester)
			}
			before := committedCanvasBounds(t, tester)
			runWorkspaceCommand(t, d, tester, "show-in-folders")
			awaitAssetFolderRevealFixture(t, d, dispatcher, tester)
			after := committedCanvasBounds(t, tester)
			if before != after || d.page != canvasPage || d.assetFolder == nil || d.assetFolder.path != parent ||
				!d.drawerAssetsVisibleOnUI() || d.selectedID != id || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) {
				t.Fatalf("reveal did not retain the Canvas and select the exact folder row; %q", tester.Texts())
			}
			canvasPointerCard(t, tester, fixture, "a.png", false)
			if scenario.inspector && (d.canvasDrawers.inspectorOpen || d.inspector != nil) {
				t.Fatal("compact Folders did not replace the open Inspector")
			}
			if ids := d.assetFolder.deck; !slices.Equal(ids, []int64{id}) {
				t.Fatalf("reveal admitted an unregistered sibling: %v", ids)
			}
		})
	}
}
