package nativeui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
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
	scrollRepositoryActions(t, tester)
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

// The fixed-size Settings B dialog scrolls its content, not the rail or header.
func scrollRepositoryActions(t *testing.T, tester *ui.Tester) {
	t.Helper()
	page, ok := tester.AccessNamed("Settings content")
	if !ok || page.Bounds.H == 0 {
		t.Fatal("missing settings scroll area")
	}
	b := page.Bounds
	for range 4 {
		tester.Scroll(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H - 50}, 0, 640)
		tester.Frame()
	}
}

func TestNativeSettingsScopesAndHeader(t *testing.T) {
	for _, size := range []struct{ width, height int }{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size.width), func(t *testing.T) {
			isolateConfigDir(t)
			repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
			d, dispatcher, tester := openNativeArrangeJourney(t, repo.Path, size.width, size.height)
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			click("Repository actions")
			click("Settings…")
			awaitSettingsLoad(t, d, tester, dispatcher)
			button := func(name string) ui.AccessInfo {
				t.Helper()
				b, ok := tester.AccessByRole(ui.RoleButton, name)
				if !ok || !b.Focusable || b.Offscreen {
					t.Fatalf("missing %s: %+v", name, b)
				}
				return b
			}
			nav, found := tester.AccessByRole(ui.RoleNavigation, "Settings sections")
			key := button("Keyboard Shortcuts")
			repository, appearance := button("Repository"), button("Appearance")
			if !found || nav.Bounds.W != 176 || key.Bounds.Y+key.Bounds.H > nav.Bounds.Y || repository.Bounds.Y >= appearance.Bounds.Y || repository.Current != ui.CurrentPage || !tester.HasText("Applies only to the open repository.") || tester.HasText("Theme") {
				t.Fatalf("unexpected Settings navigation: %+v %+v %+v %+v", nav, key, repository, appearance)
			}
			capture := func(page string) { writeScreenshot(t, fmt.Sprintf("settings-%d-%s", size.width, page), tester.Image()) }
			capture("Repository")
			scrollRepositoryActions(t, tester)
			if button("Repository").Bounds != repository.Bounds || button("Keyboard Shortcuts").Bounds != key.Bounds {
				t.Fatal("scroll moved header or rail")
			}
			button("Invalidate cache")
			click("Appearance")
			if button("Appearance").Current != ui.CurrentPage || !tester.HasText("Saved for your user account on this device. Applies across repositories.") || !tester.HasText("Theme") || tester.HasText("Import files as") {
				t.Fatal("Appearance scope is not isolated")
			}
			if _, found := tester.AccessByRole(ui.RolePopUpButton, "Density"); found || tester.HasText("Density") {
				t.Fatal("Appearance contains the retired Density field")
			}
			capture("Appearance")
			for range 3 {
				tester.Key(ui.Shift, ui.KeyTab)
				tester.Frame()
			}
			if !tester.Focused("Keyboard Shortcuts") {
				t.Fatal("Shift+Tab did not reach header")
			}
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if button("Keyboard Shortcuts").Current != ui.CurrentPage || button("Appearance").Current == ui.CurrentPage || !tester.HasText("Open Settings") || tester.HasText("Theme") {
				t.Fatalf("keyboard page: %v", tester.Texts())
			}
			capture("Keyboard")
			close := button("Close settings")
			if close.Bounds.W != 28 || close.Bounds.H != 28 {
				t.Fatalf("Settings close target = %+v, want 28×28 DIP", close.Bounds)
			}
			tester.MoveTo(close.Bounds.Center())
			tester.Advance(time.Second)
			if hint, ok := tester.AccessByRole(ui.RoleText, "Close"); ok && !hint.Offscreen {
				t.Fatalf("the keyboard page exposes a text Close label on hover: %+v", hint)
			}
			tester.Key(0, ui.KeyTab)
			tester.Frame()
			if !tester.Focused("Close settings") {
				t.Fatal("Tab from Keyboard Shortcuts did not reach the close icon")
			}
			click("Repository")
			if v, ok := tester.AccessByRole(ui.RolePopUpButton, "Import files as"); !ok || v.Offscreen {
				t.Fatal("repository page did not return at its own origin")
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if !tester.Focused("Repository actions") {
				t.Fatal("Escape did not restore focus")
			}
		})
	}
}

func TestNativeSettingsSaveOnlyUpdatesOpenRepository(t *testing.T) {
	isolateConfigDir(t)
	a := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	b := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Beta"))
	s := &service.SettingsService{}
	if err := s.Set(b.Path, settingsViewWidthKey, "1800"); err != nil {
		t.Fatal(err)
	}
	d, disp, tr := openNativeArrangeJourney(t, a.Path, 1200, 800)
	if err := tr.Focus("Canvas viewport"); err != nil {
		t.Fatal(err)
	}
	tr.Frame()
	tr.Key(ui.Cmd, ui.KeyComma)
	tr.Frame()
	awaitSettingsLoad(t, d, tr, disp)
	if err := tr.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	tr.Frame()
	v, ok := tr.AccessByRole(ui.RolePopUpButton, "View layout width")
	if !ok || v.Offscreen {
		t.Fatal(v)
	}
	tr.ClickAt(ui.Point{X: v.Bounds.X + v.Bounds.W/2, Y: v.Bounds.Y + v.Bounds.H/2})
	tr.Frame()
	if err := tr.Click("2400"); err != nil {
		t.Fatal(err)
	}
	tr.Frame()
	awaitSettingsSave(t, d, tr, disp, SettingViewLayoutWidth)
	for p, val := range map[string]string{a.Path: "2400", b.Path: "1800"} {
		if got, err := s.Get(p, settingsViewWidthKey); err != nil || got != val {
			t.Fatalf("width=%s want %s: %v", got, val, err)
		}
	}
	tr.Key(0, ui.KeyEscape)
	tr.Frame()
	if !tr.Focused("Canvas viewport") {
		t.Fatal("lost focus")
	}
}
