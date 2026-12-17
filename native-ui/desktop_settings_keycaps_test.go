package nativeui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeSettingsShortcutKeycapsKeepRecordingAndFriendlyLabels(t *testing.T) {
	isolateConfigDir(t)
	repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	desktop, dispatcher, tester := openNativeArrangeJourney(t, repo.Path, 1200, 800)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %s: %v", label, err)
		}
		tester.Frame()
	}
	click("Repository actions")
	click("Settings…")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	click("Keyboard Shortcuts")
	change := "Change shortcut for " + assetsShortcutLabelForTest(t, tester)
	binding, found := tester.AccessByRole(ui.RoleButton, change)
	if !found || !strings.HasSuffix(binding.Description, displayShortcutText("Mod+B")) ||
		!tester.HasText("B") || tester.HasText("Mod+B") {
		t.Fatalf("shortcut binding is not a friendly keycap button: %+v; %q", binding, tester.Texts())
	}
	click(change)
	if !tester.HasText("Press keys…") || !tester.Focused(change) {
		t.Fatal("recording status did not replace the keycaps on the focused button")
	}
	recording, found := tester.AccessByRole(ui.RoleButton, change)
	if !found || recording.Bounds != binding.Bounds || !strings.Contains(recording.Description, "Escape to cancel") {
		t.Fatalf("recording moved the focused button or did not explain how to cancel: %+v", recording)
	}
	click(change)
	if desktop.settingsState.recordingShortcut != "" || tester.HasText("Press keys…") || !tester.HasText("B") {
		t.Fatal("clicking the recording button again did not restore its keycaps unchanged")
	}
	if keys := shortcutKeyLabels("Mod+Shift+ArrowDown", false); len(keys) != 1 || !slices.Equal(keys[0], []string{"Ctrl", "Shift", "↓"}) {
		t.Fatalf("Linux/Windows key labels = %v", keys)
	}
	if keys := shortcutKeyLabels("Mod+Shift+ArrowDown", true); len(keys) != 1 || !slices.Equal(keys[0], []string{"⌘", "⇧", "↓"}) {
		t.Fatalf("macOS key labels = %v", keys)
	}
}
