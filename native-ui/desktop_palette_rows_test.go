package nativeui

import (
	"path/filepath"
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
	}
}
