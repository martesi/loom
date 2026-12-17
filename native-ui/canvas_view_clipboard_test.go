package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeCanvasViewPastesUnplacedMediaAndKeepsDrawerClosed(t *testing.T) {
	for _, route := range []string{"shortcut", "palette"} {
		t.Run(route, func(t *testing.T) {
			fixture, viewport := seedCanvasEdgeSelectionFixture(t)
			if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "view"); err != nil {
				t.Fatal(err)
			}
			d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
			layout := nativeGeometrySnapshot(t, fixture.path)
			source, err := os.ReadFile(filepath.Join(fixture.path, "b.png"))
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "View paste.png")
			if err := os.WriteFile(file, source, 0o600); err != nil {
				t.Fatal(err)
			}
			clipboard := &fixtureFileClipboard{}
			if err := clipboard.WriteFiles(file); err != nil {
				t.Fatal(err)
			}
			read := false
			clipboard.onRead = func() { read = true }
			d.runOnUI(func() { d.fileClipboard = clipboard })
			tester.Frame()
			if d.page != canvasPage || d.currentCanvasMode() != "view" || d.canvasDrawers.assetsVisible {
				t.Fatal("fixture did not start with a View Canvas and a closed Assets drawer")
			}
			if route == "shortcut" {
				tester.Key(ui.Cmd, ui.KeyV)
				tester.Frame()
			} else {
				runWorkspaceCommand(t, d, tester, "paste-media")
			}
			if !read {
				t.Fatal("View paste did not read the clipboard")
			}
			awaitDesktopLoad(t, d, dispatcher)
			tester.Frame()
			after := nativeGeometrySnapshot(t, fixture.path)
			if d.page != canvasPage || d.currentCanvasMode() != "view" || d.canvasDrawers.assetsVisible ||
				d.workspace.Viewport != viewport || !reflect.DeepEqual(after.Relationships, layout.Relationships) {
				t.Fatal("View paste changed the Canvas mode, closed drawer, viewport, or relationships")
			}
			for _, existing := range layout.Images {
				if got := nativeImageByID(t, after, existing.ID); !reflect.DeepEqual(got, existing) {
					t.Fatalf("View paste changed existing Canvas geometry for %d", existing.ID)
				}
			}
			tester.Key(ui.Cmd, ui.KeyB)
			tester.Frame()
			selected := d.canvasDrawers.assetsSelection
			if len(selected) != 1 {
				t.Fatalf("opening Assets did not reveal the imported item: %v", selected)
			}
			imported, err := (&service.ImageService{}).GetImage(fixture.path, selected[0])
			if err != nil || imported == nil || imported.Placed || imported.FileName != filepath.Base(file) {
				t.Fatalf("expected a fresh unplaced asset: %+v (%v)", imported, err)
			}
			geometry := nativeImageByID(t, after, imported.ID).Geometry
			if geometry.X != nil || geometry.Y != nil || geometry.W != nil || geometry.H != nil {
				t.Fatal("View paste wrote Canvas geometry for the new asset")
			}
			if row, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(imported.ID, imported.FileName)); !ok || !row.Checked {
				t.Fatal("opening Assets did not show the imported item selected")
			}
			if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, source) {
				t.Fatalf("clipboard original changed: %v", err)
			}
		})
	}
}
