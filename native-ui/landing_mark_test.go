package nativeui

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

func TestLandingMarkEmbeddingTracksWailsSVG(t *testing.T) {
	wailsMark, err := os.ReadFile(filepath.Join("..", "frontend", "public", "loom-mark.svg"))
	if err != nil {
		t.Fatalf("read Wails Loom mark: %v", err)
	}
	if !bytes.Equal(landingMarkSVG, wailsMark) {
		t.Fatal("embedded native Loom mark drifted from frontend/public/loom-mark.svg")
	}
	if unsupported := landingMark.Unsupported(); len(unsupported) != 0 {
		t.Fatalf("MyGo cannot render Wails Loom SVG features: %v", unsupported)
	}
}

func TestLandingEmptyMarkPlacementAcrossViewportsAndThemes(t *testing.T) {
	mark := loadWailsMark(t)
	for _, viewport := range landingMarkViewports() {
		for _, dark := range []bool{false, true} {
			name := fmt.Sprintf("%s-%s", viewport.name, themeName(dark))
			t.Run(name, func(t *testing.T) {
				tester := ui.NewTester(Landing(nil, LandingActions{}), viewport.width, viewport.height)
				if dark {
					tester.SetDark(true)
					tester.Frame()
				}

				welcome := mustFind(t, tester, "Welcome to Loom")
				x := viewport.width/2 - 56/2
				welcomeGap := 20
				if viewport.width < 480 {
					welcomeGap = 16
				}
				y := pixelRound(welcome.Y) - 56 - welcomeGap
				assertMarkPixelsNear(t, tester.Image(), mark.Image(56, 56, nil), x, y, 3, 3)
				assertLandingMarkIsDecorative(t, tester)
				assertLandingButtonFocusable(t, tester, "Open Folder")
				assertLandingButtonFocusable(t, tester, "Create New Repo")
				writeScreenshot(t, "headless-landing-mark-empty-"+name, tester.Image())
			})
		}
	}
}

func TestLandingRecentMarkPlacementAcrossViewportsAndThemes(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "Synthetic Recent")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatalf("open disposable SQLite repository: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoPath, ".loom", "db.sqlite")); err != nil {
		t.Fatalf("repository SQLite database is missing: %v", err)
	}
	repos, err := repoapp.New(nil).ListRecent()
	if err != nil {
		t.Fatalf("list recent repositories through repoapp: %v", err)
	}
	if len(repos) != 1 || repos[0].Name != "Synthetic Recent" || repos[0].Path != repoPath {
		t.Fatalf("repoapp recent fixture = %#v", repos)
	}

	mark := loadWailsMark(t)
	rowLabel := fmt.Sprintf("%s, %s, %s, %s", repos[0].Name, repos[0].Path, imageCount(repos[0].ImageCount), repos[0].OpenedAt)
	for _, viewport := range landingMarkViewports() {
		for _, dark := range []bool{false, true} {
			name := fmt.Sprintf("%s-%s", viewport.name, themeName(dark))
			t.Run(name, func(t *testing.T) {
				selected := ""
				tester := ui.NewTester(Landing(repos, LandingActions{
					SelectRepo: func(id string) { selected = id },
				}), viewport.width, viewport.height)
				if dark {
					tester.SetDark(true)
					tester.Frame()
				}

				brand := mustFind(t, tester, "Loom")
				assertMarkPixelsNear(
					t, tester.Image(), mark.Image(26, 26, nil),
					pixelRound(brand.X)-26-12, pixelRound(brand.Y)-5, 3, 4,
				)

				nameRect := mustFind(t, tester, repos[0].Name)
				rowGap, rowY := 14, pixelRound(nameRect.Y)-1
				if viewport.width < 560 {
					rowGap, rowY = 12, pixelRound(nameRect.Y)+10
				}
				assertMarkPixelsNear(
					t, tester.Image(), mark.Image(38, 38, nil),
					pixelRound(nameRect.X)-38-rowGap, rowY, 3, 5,
				)
				assertLandingMarkIsDecorative(t, tester)
				assertLandingButtonFocusable(t, tester, "Open Folder")
				assertLandingButtonFocusable(t, tester, "New Repo")
				row, found := tester.AccessByRole(ui.RoleButton, rowLabel)
				if !found || !row.Focusable || row.Bounds.W <= 0 || row.Bounds.H <= 0 {
					t.Fatalf("recent row accessibility target = %#v, found=%v", row, found)
				}
				if row.Bounds.X < 0 || row.Bounds.Y < 0 || row.Bounds.X+row.Bounds.W > float32(viewport.width) || row.Bounds.Y+row.Bounds.H > float32(viewport.height) {
					t.Fatalf("recent row target exceeds %dx%d: %#v", viewport.width, viewport.height, row.Bounds)
				}
				writeScreenshot(t, "headless-landing-mark-recent-"+name, tester.Image())

				if viewport.width == 1200 && !dark {
					for tab := 0; tab < 8 && !tester.Focused(rowLabel); tab++ {
						tester.Key(0, ui.KeyTab)
					}
					if !tester.Focused(rowLabel) {
						t.Fatalf("recent row is not keyboard reachable; accessibility=%#v", tester.AccessAll())
					}
					tester.Key(0, ui.KeyEnter)
				} else if err := tester.Click(rowLabel); err != nil {
					t.Fatalf("click recent repository hit target: %v", err)
				}
				if selected != repos[0].ID {
					t.Fatalf("selected repository = %q, want %q", selected, repos[0].ID)
				}
			})
		}
	}
}

func loadWailsMark(t *testing.T) *ui.SVG {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "frontend", "public", "loom-mark.svg"))
	if err != nil {
		t.Fatalf("read Wails Loom mark: %v", err)
	}
	mark, err := ui.ParseSVG(data)
	if err != nil {
		t.Fatalf("parse Wails Loom mark with MyGo: %v", err)
	}
	if unsupported := mark.Unsupported(); len(unsupported) != 0 {
		t.Fatalf("MyGo cannot render Wails Loom SVG features: %v", unsupported)
	}
	return mark
}

func assertMarkPixelsNear(t *testing.T, screen, expected *image.RGBA, x, y, toleranceX, toleranceY int) {
	t.Helper()
	wantBlue, wantWhite, wantMutedRing := markPixelCounts(expected)
	if wantBlue < 20 || wantWhite < 5 || wantMutedRing < 3 {
		t.Fatalf("source mark has too few diagnostic pixels: blue=%d white=%d muted-ring=%d", wantBlue, wantWhite, wantMutedRing)
	}
	for topY := y - toleranceY; topY <= y+toleranceY; topY++ {
		for topX := x - toleranceX; topX <= x+toleranceX; topX++ {
			bounds := image.Rect(topX, topY, topX+expected.Bounds().Dx(), topY+expected.Bounds().Dy())
			if !bounds.In(screen.Bounds()) {
				continue
			}
			gotBlue, gotWhite, gotMutedRing := markPixelCounts(screen.SubImage(bounds).(*image.RGBA))
			if gotBlue*4 >= wantBlue*3 && gotWhite*4 >= wantWhite*3 && gotMutedRing*4 >= wantMutedRing*3 {
				return
			}
		}
	}
	t.Fatalf("rendered mark pixels missing near (%d,%d), size=%dx%d; wanted at least 75%% of blue=%d, white=%d, and muted-ring=%d", x, y, expected.Bounds().Dx(), expected.Bounds().Dy(), wantBlue, wantWhite, wantMutedRing)
}

func markPixelCounts(img *image.RGBA) (blue, white, mutedRing int) {
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			pixel := img.RGBAAt(x, y)
			if pixel.R <= 8 && pixel.G >= 95 && pixel.G <= 110 && pixel.B >= 185 && pixel.B <= 210 {
				blue++
			}
			if pixel.R >= 245 && pixel.G >= 245 && pixel.B >= 245 {
				white++
			}
			if pixel.R >= 115 && pixel.R <= 165 && pixel.G >= 165 && pixel.G <= 205 && pixel.B >= 210 && pixel.B <= 245 {
				mutedRing++
			}
		}
	}
	return blue, white, mutedRing
}

func assertLandingMarkIsDecorative(t *testing.T, tester *ui.Tester) {
	t.Helper()
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleImage {
			t.Fatalf("decorative Loom mark unexpectedly appears in accessibility tree: %#v", node)
		}
	}
}

func assertLandingButtonFocusable(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	button, found := tester.AccessByRole(ui.RoleButton, label)
	if !found || !button.Focusable || button.Bounds.W <= 0 || button.Bounds.H <= 0 {
		t.Fatalf("landing button %q accessibility target = %#v, found=%v", label, button, found)
	}
}

func landingMarkViewports() []struct {
	name          string
	width, height int
} {
	return []struct {
		name          string
		width, height int
	}{
		{name: "normal", width: 1200, height: 800},
		{name: "narrow", width: 360, height: 640},
	}
}

func themeName(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

func pixelRound(value float32) int { return int(value + 0.5) }
