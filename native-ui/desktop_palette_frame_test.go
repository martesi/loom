package nativeui

import (
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativePaletteUsesTopAnchoredResponsiveFrame(t *testing.T) {
	for _, size := range [][2]int{{1200, 800}, {680, 480}} {
		width, height := size[0], size[1]
		t.Run(fmt.Sprintf("%dx%d", width, height), func(t *testing.T) {
			isolateConfigDir(t)
			repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
			_, _, tester := openNativeArrangeJourney(t, repo.Path, width, height)
			if err := tester.Click("Show commands"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			dialog, found := tester.AccessByRole(ui.RoleDialog, "Command palette")
			frame := dialog.Bounds
			top := min(140, .18*float32(height))
			wantWidth := min(640, float32(width-24))
			capHeight := min(620, .75*float32(height))
			if !found || absPaletteDimension(frame.Y-top) > 1 || absPaletteDimension(frame.W-wantWidth) > 1 ||
				absPaletteDimension(frame.X-(float32(width)-frame.W)/2) > 1 || frame.H <= 0 || frame.H > capHeight {
				t.Fatalf("palette frame = %+v, want top %.1f, width %.1f, height <= %.1f, horizontally centered", frame, top, wantWidth, capHeight)
			}
			if !tester.Focused("Search commands") {
				t.Fatal("showing the palette did not focus the search input")
			}
			if _, found := tester.AccessByRole(ui.RoleButton, "Close"); found {
				t.Fatal("palette must show an Escape key hint, not a separate Close button")
			}
			for _, hint := range []string{"Navigate", "Run", "Close", "Help", "Esc"} {
				if !tester.HasText(hint) {
					t.Fatalf("palette keyboard footer missing %q: %q", hint, tester.Texts())
				}
			}

			tester.Key(0, ui.KeyEscape)
			if !tester.Focused("Show commands") {
				t.Fatal("dismissing the palette did not restore focus to its opener")
			}
		})
	}
}

func absPaletteDimension(value float32) float32 { return float32(math.Abs(float64(value))) }
