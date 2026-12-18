package nativeui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFocusedWorkspace(t *testing.T) {
	isolateConfigDir(t)
	path, asset, _ := seedCachedPreviewRepository(t, "focused workspace")
	seedPreviewCache(t, path, asset, canvasPosterTier)
	prev := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prev })
	d, q, v := openPreviewWindowMedia(t, path)
	for _, action := range paletteCatalogSpecs() {
		switch action.ID {
		case "show-commands", "search-assets", "show-folders", "show-in-folders", "move-rename-file":
			t.Errorf("hidden action %s leaked", action.ID)
		}
	}
	for _, width := range []float32{1200, 680} {
		v.Resize(width, 800)
		d.canvasDrawers.inspectorOpen = true
		v.Frame()
		v.Key(ui.Cmd, ui.KeyI)
		v.Frame()
		if d.inspector != nil || d.canvasDrawers.inspectorVisible {
			t.Fatal("unexpected Inspector")
		}
		if _, ok := v.AccessNamed("Inspector"); ok {
			t.Fatal("Inspector still available")
		}
		v.Key(ui.Cmd, ui.KeyK)
		v.Frame()
		if v.HasText("Command palette") {
			t.Fatal("hidden palette opened")
		}
		if err := v.Click("Repository actions"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if _, ok := v.AccessByRole(ui.RoleMenuItem, "Prompt library…"); ok {
			t.Fatal("Prompt library still available in File menu")
		}
		if _, ok := v.AccessByRole(ui.RoleMenuItem, "Import media"); !ok {
			t.Fatal("Import media missing from File menu")
		}
		v.Key(0, ui.KeyEscape)
		v.Frame()
		v.Key(ui.Cmd, ui.KeyB)
		v.Frame()
		if _, ok := v.AccessByRole(ui.RoleGroup, "Asset view"); !ok {
			t.Fatalf("missing layout controls: %q", v.Texts())
		}
		for _, label := range v.Texts() {
			switch label {
			case "All Assets", "Folders", "Prompt", "Show commands":
				t.Errorf("unexpected label %q", label)
			}
		}
		if width == 1200 {
			awaitCanvasPosters(t, d, q, v, 1, 1)
			writeScreenshot(t, "release-assets", v.Image())
			label := assetListItemLabel(asset.ID, filepath.Base(asset.FilePath))
			if err := v.RightClick(label); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if _, ok := v.AccessByRole(ui.RoleMenuItem, "Reveal in File Manager"); !ok {
				t.Fatalf("system reveal missing: %q", v.Texts())
			}
			writeScreenshot(t, "release-menu", v.Image())
			if err := v.Click("Preview"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if d.lightbox == nil {
				t.Fatal("Preview did not open")
			}
			v.Key(0, ui.KeyI)
			v.Frame()
			if _, ok := v.AccessByRole(ui.RoleRegion, "Image info"); !ok {
				t.Fatal("Preview info missing")
			}
			writeScreenshot(t, "release-info", v.Image())
			v.Key(0, ui.KeyEscape)
			v.Frame()
		}
		v.Key(0, ui.KeyEscape)
		v.Frame()
		if d.canvasDrawers.assetsVisible {
			t.Fatal("Escape left Assets open")
		}
	}
}

func TestNativeWorkspaceHasNoCommandPaletteInEitherFeatureMode(t *testing.T) {
	for _, extended := range []bool{false, true} {
		name := "standard"
		if extended {
			name = "extended"
		}
		t.Run(name, func(t *testing.T) {
			isolateConfigDir(t)
			prior := extendedWorkspace
			extendedWorkspace = extended
			t.Cleanup(func() { extendedWorkspace = prior })
			path, _, _ := seedCachedPreviewRepository(t, "palette retired")
			d, dispatcher, tester := openPreviewWindowMedia(t, path)
			tester.Key(ui.Cmd, ui.KeyK)
			tester.Frame()
			if tester.HasText("Command palette") || tester.HasText("Show commands") {
				t.Fatal("retired palette remains available")
			}
			tester.Key(ui.Cmd, ui.KeyComma)
			awaitSettingsLoad(t, d, tester, dispatcher)
			if !d.settingsOpen {
				t.Fatal("removing the palette also disabled the Settings shortcut")
			}
		})
	}
}
