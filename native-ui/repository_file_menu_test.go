package nativeui

import (
	"fmt"
	"math"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRepositorySettingsScopePaintStaysOnOneLine(t *testing.T) {
	for _, scale := range []float32{1.25, 1.5, 2} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			opened := false
			tester := ui.NewTester(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
					repositoryFileMenu(&WorkspaceData{}, workspaceActions{
						SelectRepository: func(string) {},
						OpenSettings:     func() { opened = true },
					})
				})
			}, float32(184), float32(240))
			tester.SetScale(scale)
			if err := tester.Click("Repository actions"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			row, ok := tester.AccessByRole(ui.RoleMenuItem, "Settings…")
			if !ok || row.Bounds.W < 145 || row.Bounds.W > 170 || !strings.Contains(row.Description, "Repo · App") {
				t.Fatalf("expected a constrained Settings row with its scope description: %+v", row)
			}
			tester.MoveTo(ui.Point{X: row.Bounds.X + 20, Y: row.Bounds.Y + 16})
			tester.Frame()
			img := tester.Image()
			px := func(v float32) int { return int(math.Round(float64(v * scale))) }
			// Count contrasting glyph pixels in the trailing side of the selected
			// row. The stock wrapping bug paints over ~28 DIPs vertically.
			startX, endX := px(row.Bounds.X+row.Bounds.W*.55), px(row.Bounds.X+row.Bounds.W-12)
			startY, endY := px(row.Bounds.Y+2), px(row.Bounds.Y+row.Bounds.H-2)
			bg := img.RGBAAt(px(row.Bounds.X+row.Bounds.W*.5), px(row.Bounds.Y+4))
			first, last := endY, startY
			for y := startY; y < endY; y++ {
				ink := 0
				for x := startX; x < endX; x++ {
					c := img.RGBAAt(x, y)
					difference := absInt(int(c.R)-int(bg.R)) + absInt(int(c.G)-int(bg.G)) + absInt(int(c.B)-int(bg.B))
					if difference > 120 {
						ink++
					}
				}
				if ink >= 2 {
					first, last = min(first, y), y
				}
			}
			if span := float32(last-first+1) / scale; span < 6 || span > 16 {
				t.Fatalf("scope caption did not paint in a single visible line: %.1f DIP span", span)
			}
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if !opened {
				t.Fatal("Enter did not activate the selected Settings item")
			}
		})
	}
}
