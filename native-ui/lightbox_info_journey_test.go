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
	tester := ui.NewTester(d.View, float32(1200), float32(800))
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

func TestLightboxInfoAcceptsUppercaseShortcutAtWindowMinimum(t *testing.T) {
	isolateConfigDir(t)
	path, first, second, _ := lightboxFixture(t, false)
	d, dispatcher, tester := openNativeArrangeJourney(t, path, 680, 480)
	openFolderPreviewForID(t, d, dispatcher, tester, first.ID)

	press := func(mods ui.Modifiers, key ui.Key) {
		t.Helper()
		tester.Key(mods, key)
		tester.Frame()
	}
	assertSlide := func(name string, info bool) {
		t.Helper()
		stage, found := tester.AccessByRole(ui.RoleRegion, "Preview image")
		_, shown := tester.AccessByRole(ui.RoleRegion, "Image info")
		if !found || stage.Description != name || shown != info {
			t.Fatalf("preview=%q, info=%t; want preview=%q and info=%t", stage.Description, shown, name, info)
		}
	}
	firstName, secondName := filepath.Base(first.FilePath), filepath.Base(second.FilePath)
	assertSlide(firstName, false)
	press(ui.Shift, ui.KeyI)
	assertSlide(firstName, true)
	tester.KeyRepeat(ui.Shift, ui.KeyI)
	tester.Frame()
	assertSlide(firstName, true)
	press(0, ui.KeyRight)
	assertSlide(secondName, true)
	if !tester.HasText(secondName) {
		t.Fatal("the open Info panel did not update to the next image")
	}

	press(ui.Shift, ui.KeyI)
	assertSlide(secondName, false)
	for _, mods := range []ui.Modifiers{ui.Cmd, ui.Alt, ui.Shift | ui.Cmd, ui.Shift | ui.Alt} {
		press(mods, ui.KeyI)
		assertSlide(secondName, false)
	}
	press(0, ui.KeyI)
	assertSlide(secondName, true)
	press(0, ui.KeyI)
	assertSlide(secondName, false)
	press(0, ui.KeyEscape)
	press(ui.Cmd, ui.KeyK)
	tester.Type("I")
	tester.Frame()
	if !d.palette.Open || d.palette.Query != "I" || d.lightboxInfoOpen {
		t.Fatal("uppercase input did not stay in the focused command search")
	}
}
