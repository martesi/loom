package nativeui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"loom/internal/repoconfig"
)

func TestNativeBackShowsHealthyRecentRepositories(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fatal bool
	}{
		{name: "partial list"},
		{name: "broken configuration", fatal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desktop, dispatch, tester, fixture := openCanvasPointerFixture(t)
			broken := t.TempDir()
			if err := os.WriteFile(filepath.Join(broken, ".loom"), []byte("not a directory"), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := repoconfig.Load()
			if err != nil {
				t.Fatal(err)
			}
			if err := cfg.TouchRecent(broken); err != nil {
				t.Fatal(err)
			}
			if tc.fatal {
				dir, err := os.UserConfigDir()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "Loom", "config.json"), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			if err := tester.Click("Recent"); err != nil {
				t.Fatal(err)
			}
			id := desktop.activeID
			if id == 0 {
				t.Fatal("Recent did not submit navigation")
			}
			awaitDesktopLoad(t, desktop, dispatch)
			tester.Frame()
			outcome, ok := desktop.owner.Outcome(id)
			if !ok {
				t.Fatal("Recent navigation did not finish")
			}
			if tc.fatal {
				if desktop.workspace == nil || outcome.Status != commandFailed || !strings.Contains(desktop.errorText, "unexpected end of JSON input") {
					t.Fatalf("fatal config error must keep workspace: status=%v error=%q workspace=%v", outcome.Status, desktop.errorText, desktop.workspace != nil)
				}
				return
			}
			if desktop.workspace != nil || outcome.Status != commandSucceeded || desktop.errorText != "" ||
				len(desktop.recent) != 1 || desktop.recent[0].Path != fixture.path ||
				!strings.Contains(desktop.recentWarning, "not a directory") ||
				!tester.HasText("Recent repositories warning:") || !tester.HasText("Native Pointer Fixture") {
				t.Fatalf("partial Recent must show healthy rows and warning: status=%v recent=%v error=%q warning=%q texts=%q",
					outcome.Status, desktop.recent, desktop.errorText, desktop.recentWarning, tester.Texts())
			}
		})
	}
}
