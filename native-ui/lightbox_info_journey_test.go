package nativeui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

func TestLightboxInfoStaysOpenUntilTheWorkspaceChanges(t *testing.T) {
	isolateConfigDir(t)
	firstPath, first, _, _ := seedLightboxFixture(t)
	otherPath, other, _, _ := seedLightboxFixture(t)
	for _, path := range []string{otherPath, firstPath} {
		if _, err := repoapp.New(nil).Open(path); err != nil {
			t.Fatal(err)
		}
	}
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, 1200, 800)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	assertInfo := func(want bool) {
		t.Helper()
		_, shown := tester.AccessByRole(ui.RoleRegion, "Image info")
		if d.lightbox == nil || shown != want {
			t.Fatalf("expected Image info shown=%t, got region=%t and preview=%t", want, shown, d.lightbox != nil)
		}
	}

	click(filepath.Base(firstPath))
	awaitDesktopWorkspace(t, d, dispatcher)
	tester.Frame()
	openFolderPreviewForID(t, d, dispatcher, tester, first.ID)
	assertInfo(false)
	click("Show info panel")
	assertInfo(true)
	tester.Key(0, ui.KeyEscape)
	openFolderPreviewForID(t, d, dispatcher, tester, first.ID)
	assertInfo(true)

	click("Hide info panel")
	tester.Key(0, ui.KeyEscape)
	openFolderPreviewForID(t, d, dispatcher, tester, first.ID)
	assertInfo(false)
	click("Show info panel")
	tester.Key(0, ui.KeyEscape)

	switchWorkspaceJourneyRepository(t, d, dispatcher, tester, filepath.Base(otherPath), otherPath)
	openFolderPreviewForID(t, d, dispatcher, tester, other.ID)
	assertInfo(false)
}
