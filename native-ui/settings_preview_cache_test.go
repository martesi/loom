package nativeui

import (
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestSettingsPreviewCacheLimit(t *testing.T) {
	for _, width := range []float32{680, 1000} {
		t.Run(strconv.Itoa(int(width)), func(t *testing.T) {
			snapshot := SettingsSnapshot{PreviewCacheBytes: service.DefaultNativePreviewDiskBudgetBytes}
			var changes []string
			tester := ui.NewTester(SettingsView(&snapshot, SettingsActions{
				OnPreviewCacheChange: func(value string) { changes = append(changes, value) },
			}), width, float32(480))
			if err := tester.Click("App"); err != nil {
				t.Fatal(err)
			}
			if !tester.HasText("Default 2 GB · Saved automatically") || tester.HasText("Invalidate cache") {
				t.Fatalf("wrong App settings: %q", tester.Texts())
			}
			focusPreviewCacheLimit(t, tester)
			replace := func(value string) {
				tester.Key(ui.Cmd, ui.KeyA)
				tester.Type(value)
				tester.Frame()
			}
			replace("0")
			tester.Key(0, ui.KeyEnter)
			if len(changes) != 0 || !tester.HasText("Enter a positive number in GB (for example, 2). Saved limit (2 GB) remains active.") {
				t.Fatalf("invalid limit reached save or lacked feedback: changes %v; %q", changes, tester.Texts())
			}
			replace("1.5")
			if len(changes) != 0 {
				t.Fatal("editing applied an unfinished cache limit")
			}
			tester.Key(0, ui.KeyEnter)
			if len(changes) != 1 || changes[0] != "1.5" {
				t.Fatalf("unexpected saved limits: %v", changes)
			}
		})
	}
}

func TestParsePreviewCacheGB(t *testing.T) {
	for _, invalid := range []string{"", "0", "-1", "NaN", "Inf", "1e20", "0.0000000001", "2 GB"} {
		if _, ok := parsePreviewCacheGB(invalid); ok {
			t.Errorf("accepted invalid cache limit %q", invalid)
		}
	}
	if n, ok := parsePreviewCacheGB(" 1.25 "); !ok || n != 1_250_000_000 || formatPreviewCacheGB(n) != "1.25" {
		t.Fatalf("GB conversion = %d (%v)", n, ok)
	}
}

func focusPreviewCacheLimit(t *testing.T, tester *ui.Tester) {
	t.Helper()
	field, ok := tester.AccessByRole(ui.RoleTextField, "Cache limit")
	if !ok || field.Disabled || !field.Focusable {
		t.Fatalf("cache limit field is unavailable: %+v", field)
	}
	tester.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tester.Frame()
	if active, _ := tester.TextInputActive(); !active {
		t.Fatal("click did not focus the cache limit text input")
	}
}
