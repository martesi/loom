package nativeui

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestFocusedWorkspace(t *testing.T) {
	isolateConfigDir(t)
	path, asset, _ := seedCachedPreviewRepository(t, "focused workspace")
	seedPreviewCache(t, path, asset, canvasPosterTier)
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = true })
	d, _, v := openPreviewWindowMedia(t, path)
	for _, action := range paletteCatalogSpecs() {
		switch action.ID {
		case "show-commands", "search-assets", "show-folders", "show-in-folders", "move-rename-file", "save-prompt", "open-prompt-library":
			t.Errorf("hidden action %s leaked", action.ID)
		}
	}
	for i := 0; i < 2; i++ {
		v.Key(ui.Cmd, ui.KeyK)
		v.Frame()
		if d.palette.Open {
			t.Fatal("hidden palette opened")
		}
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
		v.Key(ui.Cmd, ui.KeyB)
		v.Frame()
	}
}
