package nativeui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeOpenAndCreateWithBrokenRecentConfig(t *testing.T) {
	for _, action := range []string{"path", "Open Folder", "Create New Repo"} {
		t.Run(action, func(t *testing.T) {
			isolateConfigDir(t)
			target := filepath.Join(t.TempDir(), "Healthy repo")
			if action != "Create New Repo" {
				target = seedRepositoryWithOneImage(t, target).Path
			}
			d := NewDesktop(shellFixturePicker(target))
			q := newQueuedDispatcher()
			d.attachDispatcher(q)
			t.Cleanup(func() { closeDesktopAndWait(t, d) })
			v := ui.NewTester(d.View, 680, 480)
			cfg, err := os.UserConfigDir()
			if err != nil {
				t.Fatal(err)
			}
			config := filepath.Join(cfg, "Loom", "config.json")
			if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
				t.Fatal(err)
			}
			original := "{broken config"
			if err := os.WriteFile(config, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			if action == "path" {
				d.openRepository(target)
			} else if err := v.Click(action); err != nil {
				t.Fatal(err)
			}
			id := d.activeID
			if id == 0 {
				t.Fatal("failed to queue explicit navigation")
			}
			awaitCommand(t, d.owner, id)
			if outcome, ok := d.owner.Outcome(id); !ok || outcome.Status != commandSucceeded {
				t.Fatalf("navigation did not succeed: %+v", outcome)
			}
			awaitDesktopLoad(t, d, q)
			v.Frame()
			if d.workspace == nil || d.workspace.Repository.Path != target || d.errorText != "" ||
				!v.HasText("Could not load or save Open Recent.") {
				t.Fatalf("repository or warning missing: workspace=%v error=%q texts=%v", d.workspace != nil, d.errorText, v.Texts())
			}
			if content, err := os.ReadFile(config); err != nil || string(content) != original {
				t.Fatalf("configuration changed: %q, %v", content, err)
			}
		})
	}
}
