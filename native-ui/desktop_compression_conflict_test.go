package nativeui

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeCompressionConflictRemembersEveryAction(t *testing.T) {
	if !service.LightboxExportSupported() {
		t.Skip("confined staging requires Linux or Windows")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg is required for the mounted compression journey")
	}
	for _, choice := range []struct {
		label string
		value service.CompressionCopyAction
	}{
		{"Keep both", service.CompressionKeepBoth},
		{"Replace", service.CompressionReplace},
		{"Skip", service.CompressionSkip},
	} {
		t.Run(choice.label, func(t *testing.T) {
			desktop, dispatcher, tester, fixture := openInspectorCompressionFixture(t)
			source := filepath.Join(fixture.path, "a.png")
			original, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(fixture.path, "a.webp")
			old := []byte("prior file")
			if err := os.WriteFile(dest, old, 0600); err != nil {
				t.Fatal(err)
			}
			state := openPhotoCompression(t, desktop, dispatcher, tester, fixture, "copy")
			clickDrawerPaletteControl(t, tester, "Compress")
			awaitRepositoryPhase(t, dispatcher, func() bool { return state.loading }, nil, "file conflict")
			tester.Frame()
			if !tester.HasText("File already exists") || !tester.HasText("a.webp") || state.commandID != 0 {
				t.Fatalf("default Ask did not prompt before compression: %q", tester.Texts())
			}
			if choice.value == service.CompressionReplace {
				tester.Resize(680, 480)
				tester.Frame()
				assertContained(t, tester, "Keep both", 680, 480)
				assertContained(t, tester, "Replace", 680, 480)
				writeScreenshot(t, "compression-copy-conflict", tester.Image())
				tester.Resize(1200, 800)
				tester.Frame()
				clickDrawerPaletteControl(t, tester, "Don’t ask again")
				clickDrawerPaletteControl(t, tester, "Cancel compression conflict")
				if state.commandID != 0 || tester.HasText("File already exists") {
					t.Fatal("Cancel started compression or left the prompt open")
				}
				if got, err := (&service.SettingsService{}).Get(fixture.path, service.CompressionCopyActionSetting); err != nil || got != "" {
					t.Fatalf("Cancel saved a conflict action: %q, %v", got, err)
				}
				clickDrawerPaletteControl(t, tester, "Compress")
				awaitRepositoryPhase(t, dispatcher, func() bool { return state.loading }, nil, "file conflict after Cancel")
				tester.Frame()
			}
			clickDrawerPaletteControl(t, tester, "Don’t ask again")
			clickDrawerPaletteControl(t, tester, choice.label)
			awaitPhotoCompression(t, dispatcher, tester, state)
			settings := &service.SettingsService{}
			if got, err := settings.Get(fixture.path, service.CompressionCopyActionSetting); err != nil || got != string(choice.value) {
				t.Fatalf("remembered action = %q, %v; want %q", got, err, choice.value)
			}
			if got, err := os.ReadFile(source); err != nil || !bytes.Equal(got, original) {
				t.Fatalf("original changed: %v", err)
			}
			if got, err := os.ReadFile(dest); err != nil || bytes.Equal(got, old) == (choice.value == service.CompressionReplace) {
				t.Fatalf("unexpected destination bytes for %s: %v", choice.label, err)
			}
			if choice.value == service.CompressionKeepBoth {
				if _, err := os.Stat(filepath.Join(fixture.path, "a (1).webp")); err != nil {
					t.Fatal(err)
				}
			}
			clickDrawerPaletteControl(t, tester, "Close operation")
			state = openPhotoCompression(t, desktop, dispatcher, tester, fixture, "copy")
			clickDrawerPaletteControl(t, tester, "Compress")
			awaitPhotoCompression(t, dispatcher, tester, state)
			if tester.HasText("File already exists") || state.notice == "" {
				t.Fatalf("remembered action did not run without prompting: %q", tester.Texts())
			}
			clickDrawerPaletteControl(t, tester, "Close operation")
			openPaletteCommand(t, tester, "open settings")
			awaitSettingsLoad(t, desktop, tester, dispatcher)
			const label = "Action when file exists"
			row, ok := tester.AccessByRole(ui.RolePopUpButton, label)
			if !ok || row.Value != choice.label {
				t.Fatalf("Settings did not load %q: %+v", choice.label, row)
			}
			scrollRepositoryActions(t, tester)
			row, ok = tester.AccessByRole(ui.RolePopUpButton, label)
			if !ok {
				t.Fatal("compression behavior selector is missing after scrolling")
			}
			tester.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
			tester.Frame()
			clickDrawerPaletteControl(t, tester, "Ask")
			awaitSettingsSave(t, desktop, tester, dispatcher, SettingCompressionCopyAction)
			if got, err := settings.Get(fixture.path, service.CompressionCopyActionSetting); err != nil || got != "ask" {
				t.Fatalf("Settings did not reset to Ask: %q, %v", got, err)
			}
		})
	}
}
