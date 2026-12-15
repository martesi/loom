package nativeui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAppearanceThemeUpdatesWithoutSnapshotWarnings(t *testing.T) {
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			isolateConfigDir(t)
			f := seedArchivedAssetsFixture(t, "Appearance")
			d, q, v := openPreviewWindowMedia(t, f.path)
			v.Resize(size[0], size[1])
			v.Frame()
			v.Key(ui.Cmd, ui.KeyComma)
			awaitSettingsLoad(t, d, v, q)
			before := len(v.Untracked())
			checkOwnedReads := func() {
				t.Helper()
				for _, at := range v.Untracked()[before:] {
					if strings.Contains(at, "desktop_presentation.go:") {
						t.Errorf("Settings snapshot read outside binding at %s", at)
					}
				}
				before = len(v.Untracked())
			}
			if err := v.Click("Appearance"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			checkOwnedReads()
			clickSettingsSelector(t, v, "Theme")
			if err := v.Click("Dark"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			awaitSettingsSave(t, d, v, q, SettingTheme)
			checkOwnedReads()
			if a, ok := v.AccessByRole(ui.RolePopUpButton, "Theme"); !ok || a.Value != "Dark" {
				t.Fatalf("Theme value %v", a)
			}
			v.Key(0, ui.KeyEscape)
			v.Frame()
			if d.settingsOpen {
				t.Fatal("Settings did not close")
			}
		})
	}
}
