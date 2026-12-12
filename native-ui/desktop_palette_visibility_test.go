package nativeui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativePaletteOmitsActionsThatCannotRun(t *testing.T) {
	isolateConfigDir(t)
	repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	desktop, _, tester := openNativeArrangeJourney(t, repo.Path, 1200, 800)
	if err := tester.Click("Show commands"); err != nil {
		t.Fatal(err)
	}
	tester.Type("fit selection")
	tester.Frame()
	if item, shown := tester.AccessByRole(ui.RoleListItem, "Fit selection"); shown {
		t.Fatalf("unavailable selection action must be absent, not exposed as an inert result: %+v", item)
	}
	dialog, dialogOK := tester.AccessByRole(ui.RoleDialog, "Command palette")
	empty, emptyOK := tester.AccessByRole(ui.RoleStatus, "No matching commands")
	heading, headingOK := tester.Find("Commands")
	if !dialogOK || !emptyOK || !headingOK || empty.Bounds.Y <= heading.Y+heading.H ||
		absPaletteDimension(empty.Bounds.X+empty.Bounds.W/2-(dialog.Bounds.X+dialog.Bounds.W/2)) > 2 {
		t.Fatalf("empty state must be centered below the Commands header: empty=%+v heading=%+v dialog=%+v", empty, heading, dialog)
	}
	tester.Key(0, ui.KeyEnter)
	if !desktop.palette.Open {
		t.Fatal("Enter with no command result dismissed the palette")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.palette.Open || !tester.Focused("Show commands") {
		t.Fatal("Escape did not restore the mounted command trigger")
	}
}
