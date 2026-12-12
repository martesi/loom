package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeSettingsActionsReachableAtWindowMinimum(t *testing.T) {
	isolateConfigDir(t)
	repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	width, height := 680, 480 // desktop_window_host.go native minimum
	desktop, dispatcher, tester := openNativeArrangeJourney(t, repo.Path, width, height)
	asset := filepath.Join(repo.Path, "portrait.png")
	original, err := os.ReadFile(asset)
	if err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	click("Repository actions")
	click("Settings…")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	click("Repository")
	for range 4 {
		tester.Scroll(ui.Point{X: float32(width) / 2, Y: float32(height) - 75}, 0, 640)
		tester.Frame()
	}
	for _, label := range []string{"Rescan repository", "Invalidate cache"} {
		button, found := tester.AccessByRole(ui.RoleButton, label)
		y := button.Bounds.Y + button.Bounds.H/2
		if !found || button.Disabled || button.Offscreen || y < 0 || y >= float32(height) {
			t.Fatalf("%s is outside the minimum window after scrolling: %+v", label, button)
		}
	}
	click("Invalidate cache")
	if !tester.HasText("Invalidate generated renditions?") || desktop.cacheInvalidating {
		t.Fatal("cache changed before confirmation")
	}
	click("Cancel")
	if desktop.cacheInvalidating || tester.HasText("Invalidate generated renditions?") {
		t.Fatal("Cancel did not dismiss confirmation without invalidation")
	}
	if after, err := os.ReadFile(asset); err != nil || !bytes.Equal(after, original) {
		t.Fatalf("Cancel changed the source image: %v", err)
	}
}

func TestNativeSettingsSidebarJumpsThroughOneDocument(t *testing.T) {
	isolateConfigDir(t)
	repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	desktop, dispatcher, tester := openNativeArrangeJourney(t, repo.Path, 680, 480)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	click("Repository actions")
	click("Settings…")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	nav, hasNav := tester.AccessByRole(ui.RoleNavigation, "Settings sections")
	appearance, hasAppearance := tester.AccessByRole(ui.RoleButton, "Appearance")
	keyboard, hasKeyboard := tester.AccessByRole(ui.RoleButton, "Keyboard")
	theme, hasTheme := tester.AccessByRole(ui.RolePopUpButton, "Theme")
	if !hasNav || !hasAppearance || !hasKeyboard || appearance.Current != ui.CurrentPage ||
		appearance.Bounds.Y >= keyboard.Bounds.Y || !hasTheme || theme.Offscreen ||
		nav.Bounds.X+nav.Bounds.W >= theme.Bounds.X {
		t.Fatalf("Settings sections must be a sidebar to the left of Appearance at the supported minimum: nav=%+v Appearance=%+v Keyboard=%+v theme=%+v",
			nav, appearance, keyboard, theme)
	}
	click("Repository")
	repository, hasRepository := tester.AccessByRole(ui.RoleButton, "Repository")
	groupSpacing, hasSpacing := tester.AccessByRole(ui.RolePopUpButton, "Group spacing")
	theme, hasTheme = tester.AccessByRole(ui.RolePopUpButton, "Theme")
	if !hasRepository || repository.Current != ui.CurrentPage || !hasSpacing || groupSpacing.Offscreen || !hasTheme || !theme.Offscreen {
		t.Fatalf("sidebar must scroll to Repository without unmounting Appearance: Repository=%+v Group spacing=%+v Theme=%+v",
			repository, groupSpacing, theme)
	}
	click("Appearance")
	if theme, found := tester.AccessByRole(ui.RolePopUpButton, "Theme"); !found || theme.Offscreen {
		t.Fatalf("Appearance did not jump back to its section: %+v", theme)
	}
}
