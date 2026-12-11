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
		_, shown := tester.AccessByRole(ui.RoleRegion, "Image information")
		if d.lightbox == nil || shown != want {
			t.Fatalf("expected Image info shown=%t, got region=%t and preview=%t", want, shown, d.lightbox != nil)
		}
	}

	click(filepath.Base(firstPath))
	awaitDesktopWorkspace(t, d, dispatcher)
	tester.Frame()
	clickAssetListItem(t, tester, d, first.ID, filepath.Base(first.FilePath))
	click("Open image preview")
	assertInfo(false)
	click("Image info")
	assertInfo(true)
	tester.Key(0, ui.KeyEscape)
	click("Open image preview")
	assertInfo(true)

	click("Image info")
	tester.Key(0, ui.KeyEscape)
	click("Open image preview")
	assertInfo(false)
	click("Image info")
	tester.Key(0, ui.KeyEscape)

	switchWorkspaceJourneyRepository(t, d, dispatcher, tester, filepath.Base(otherPath), otherPath)
	clickAssetListItem(t, tester, d, other.ID, filepath.Base(other.FilePath))
	click("Open image preview")
	assertInfo(false)
}
