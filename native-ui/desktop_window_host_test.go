package nativeui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWorkspaceHeaderOpensAnotherWindowWithoutReplacingSource(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Source Project"))
	second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Target Project"))
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	d.openRepository(first.Path)
	awaitDesktopLoad(t, d, dispatcher)
	tester := ui.NewTester(d.View, 1200, 800)
	clickAssetListItem(t, tester, d, 1, "portrait.png")
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	d.pairingFilter = pairingPaired
	source, generation := d.workspace, d.generation
	var requested []string
	d.openRepositoryWindow = func(path string) { requested = append(requested, path) }

	for range 2 {
		if err := tester.Click("Switch repository"); err != nil {
			t.Fatal(err)
		}
		if err := tester.Click(second.Name); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	d.switchRecentRepository(first.Path)
	if len(requested) != 2 || requested[0] != second.Path || requested[1] != second.Path {
		t.Fatalf("header requests = %q, want only the two requests for %s", requested, second.Path)
	}
	if d.workspace != source || d.generation != generation || d.loading || d.selectedID != 1 ||
		d.page != canvasPage || d.pairingFilter != pairingPaired {
		t.Fatalf("source state changed: loading %v; selection %d; page %v; pairing %v",
			d.loading, d.selectedID, d.page, d.pairingFilter)
	}
}
