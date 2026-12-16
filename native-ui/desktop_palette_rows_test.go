package nativeui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativePaletteResultsReachKeyboardFooterAtWindowMinimum(t *testing.T) {
	isolateConfigDir(t)
	repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	_, _, tester := openNativeArrangeJourney(t, repo.Path, 680, 480)
	if err := tester.Click("Show commands"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	viewport := mustFind(t, tester, "Palette result viewport")
	footer := mustFind(t, tester, "Navigate")
	if gap := footer.Y - viewport.Y - viewport.H; gap < 0 || gap > 24 {
		t.Fatalf("palette results and fixed footer are separated by %.1f px, want 0 to 24", gap)
	}
}

func TestNativePaletteRowsUseActiveFocusAndPlatformKeycaps(t *testing.T) {
	isolateConfigDir(t)
	repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	_, _, tester := openNativeArrangeJourney(t, repo.Path, 1200, 800)
	if err := tester.Click("Show commands"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	first, found := tester.AccessByRole(ui.RoleListItem, "Appearance settings")
	if !found || !first.Selected && !first.Checked {
		t.Fatalf("first visible palette command must indicate active focus: %+v", first)
	}
	tester.Type("show commands")
	tester.Frame()
	if !tester.HasText("K") || tester.HasText("Mod+K") {
		t.Fatalf("palette leaked the internal modifier name instead of keycaps: %q", tester.Texts())
	}
}

func TestNativeShowCommandsReopensBlankAndLeadsRecent(t *testing.T) {
	isolateConfigDir(t)
	repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	desktop, _, tester := openNativeArrangeJourney(t, repo.Path, 1200, 800)
	if err := tester.Click("Show commands"); err != nil {
		t.Fatal(err)
	}
	if len(desktop.paletteRecentIDs) != 0 {
		t.Fatalf("opening from the toolbar added a Recent command: %v", desktop.paletteRecentIDs)
	}

	tester.Key(0, ui.KeyEscape)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if !desktop.palette.Open || desktop.palette.Query != "" || len(desktop.paletteRecentIDs) != 0 {
		t.Fatal("opening with the shortcut did not show a blank palette without a Recent command")
	}
	tester.Key(0, ui.KeyEscape)
	tester.RightClickAt(ui.Point{X: 1100, Y: 400})
	clickCanvasMenuItem(t, tester, "Show commands")
	if len(desktop.paletteRecentIDs) != 0 {
		t.Fatalf("the Canvas context menu added a Recent command: %v", desktop.paletteRecentIDs)
	}
	if desktop.palette.Open {
		tester.Key(0, ui.KeyEscape)
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("show commands")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	row, found := tester.AccessByRole(ui.RoleListItem, "Show commands")
	if !desktop.palette.Open || desktop.palette.Query != "" || !found || !row.Selected || row.PosInSet != 1 ||
		len(desktop.paletteRecentIDs) != 1 || desktop.paletteRecentIDs[0] != "show-commands" {
		t.Fatalf("Show commands did not reopen blank at the first Recent row: query=%q row=%+v", desktop.palette.Query, row)
	}

	tester.Type(">appearance settings")
	tester.Frame()
	row, found = tester.AccessByRole(ui.RoleListItem, "Appearance settings")
	if desktop.palette.Query != ">appearance settings" || !found || !row.Selected || row.SetSize != 1 {
		t.Fatalf("explicit command search failed or promoted Recent: query=%q row=%+v", desktop.palette.Query, row)
	}
}

func TestNativePaletteArrowKeysStartAtFirstAndClampToVisibleResults(t *testing.T) {
	isolateConfigDir(t)
	repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	_, _, tester := openNativeArrangeJourney(t, repo.Path, 1200, 800)
	if err := tester.Click("Show commands"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query            string
		minimum, maximum int
	}{{"", 2, 128}, {"gallery", 2, 128}, {"larger gallery cards", 1, 1}, {"no such option loombeta", 0, 0}} {
		if tc.query != "" {
			tester.Key(ui.Cmd, ui.KeyA)
			tester.Type(tc.query)
		}
		check := func(want int) {
			t.Helper()
			tester.Frame()
			var total, selection int
			selection = -1
			for _, item := range tester.AccessAll() {
				if item.Role != ui.RoleListItem || item.SetSize == 0 {
					continue
				}
				total++
				if item.Selected {
					selection = item.PosInSet - 1
				}
			}
			if total < tc.minimum || total > tc.maximum {
				t.Fatalf("query %q found %d options, want %d to %d", tc.query, total, tc.minimum, tc.maximum)
			}
			if selection != want {
				t.Fatalf("query %q selected row %d, want %d", tc.query, selection, want)
			}
		}
		first := 0
		if tc.maximum == 0 {
			first = -1
		}
		check(first)
		tester.Key(0, ui.KeyDown)
		next := first
		if tc.minimum == 2 {
			next = 1
		}
		check(next)
		tester.Key(0, ui.KeyUp)
		check(first)
		tester.Key(0, ui.KeyUp)
		check(first)
		if tc.minimum == 2 {
			// Leave a nonzero cursor so the next query must reset it.
			tester.Key(0, ui.KeyDown)
			check(next)
		}
	}
	for _, at := range tester.OwnedWrites() {
		if strings.Contains(at, "command_palette.go:") {
			t.Errorf("keyboard navigation wrote a signal while rendering at %s", at)
		}
	}
	for _, at := range tester.Untracked() {
		if strings.Contains(at, "command_palette.go:") || strings.Contains(at, "desktop_presentation.go:") {
			t.Errorf("palette read a one-time signal outside a binding at %s", at)
		}
	}
}
