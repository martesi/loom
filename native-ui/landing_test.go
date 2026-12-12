package nativeui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/repoconfig"
)

func TestLandingEmptyStateActionsAndText(t *testing.T) {
	var opened, created int
	actions := LandingActions{
		OpenFolder: func() { opened++ },
		CreateRepo: func() { created++ },
	}
	tester := ui.NewTester(Landing(nil, actions), float32(1200), float32(800))
	assertFound(t, tester, "Welcome to Loom")
	if tester.HasText("Non-editable preview") {
		t.Fatal("Landing shows the workspace preview banner")
	}
	assertFound(t, tester, "Assets browse every file, including unplaced images.")
	assertFound(t, tester, "Canvas organizes selected images and source → derived links.")
	assertFound(t, tester, "Inspector edits metadata for the current selection.")
	assertFound(t, tester, "Open Folder")
	assertFound(t, tester, "Create New Repo")
	assertRenderedText(t, tester.Image(), mustFind(t, tester, "Welcome to Loom"))
	assertLandingButtonAccent(t, tester, "Open Folder", landingTheme(ui.LightTheme()).Accent, true)
	assertLandingButtonAccent(t, tester, "Create New Repo", landingTheme(ui.LightTheme()).Accent, false)
	assertLandingButtonHeight(t, tester, "Open Folder", 34)
	assertLandingButtonHeight(t, tester, "Create New Repo", 34)
	writeScreenshot(t, "empty", tester.Image())
	openBounds := mustFind(t, tester, "Open Folder")
	assertContained(t, tester, "Open Folder", 1200, 800)
	assertRenderedText(t, tester.Image(), openBounds)
	beforeHover := append([]byte(nil), tester.Image().Pix...)
	tester.MoveTo(ui.Point{X: openBounds.X + openBounds.W/2, Y: openBounds.Y + openBounds.H/2})
	tester.Advance(500 * time.Millisecond)
	if bytes.Equal(beforeHover, tester.Image().Pix) {
		t.Fatal("moving over Open Folder did not change the rendered hover state")
	}
	writeScreenshot(t, "empty-open-folder-hover", tester.Image())
	tester.MoveTo(ui.Point{X: 1199, Y: 799})
	tester.SetDark(true)
	tester.Frame()
	assertFound(t, tester, "Welcome to Loom")
	assertLandingButtonAccent(t, tester, "Open Folder", landingTheme(ui.DarkTheme()).Accent, true)
	assertLandingButtonAccent(t, tester, "Create New Repo", landingTheme(ui.DarkTheme()).Accent, false)
	writeScreenshot(t, "empty-dark", tester.Image())

	if err := tester.Click("Open Folder"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Create New Repo"); err != nil {
		t.Fatal(err)
	}
	if opened != 1 || created != 1 {
		t.Fatalf("actions called: open=%d create=%d, want one each", opened, created)
	}

	keyboardTester := ui.NewTester(Landing(nil, actions), float32(360), float32(640))
	keyboardTester.Key(0, ui.KeyTab)
	if !keyboardTester.Focused("Open Folder") {
		t.Fatal("Tab did not focus the Open Folder button")
	}
	keyboardTester.Key(0, ui.KeyEnter)
	if opened != 2 {
		t.Fatalf("Enter activation calls = %d, want 2 after pointer and keyboard activation", opened)
	}
	assertContained(t, keyboardTester, "Welcome to Loom", 360, 640)
	assertContained(t, keyboardTester, "Create New Repo", 360, 640)
	writeScreenshot(t, "empty-narrow", keyboardTester.Image())
}

func TestLandingRecentStateUsesRepositoryServiceRecords(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "Synthetic Loom Repo")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	repoPath, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	repos, err := repoapp.New(nil).ListRecent()
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].ID != repoPath || repos[0].Name != "Synthetic Loom Repo" || repository.Path != repoPath {
		t.Fatalf("ListRecent() = %#v", repos)
	}

	var selected string
	var opened *repoapp.Repository
	tester := ui.NewTester(Landing(repos, LandingActions{
		SelectRepo: func(path string) {
			selected = path
			var err error
			opened, err = repoapp.New(nil).Open(path)
			if err != nil {
				t.Errorf("OpenRecent(%q): %v", path, err)
			}
		},
	}), float32(1200), float32(800))
	assertFound(t, tester, "RECENT")
	if !tester.HasText("Synthetic Loom Repo") || !tester.HasText(repoPath) {
		t.Fatalf("recent repository text missing: %q", tester.Texts())
	}
	writeScreenshot(t, "recent", tester.Image())
	rowBounds := mustFind(t, tester, "Synthetic Loom Repo, "+repoPath+", 0 images, Opened just now")
	beforeHover := append([]byte(nil), tester.Image().Pix...)
	tester.MoveTo(ui.Point{X: rowBounds.X + rowBounds.W/2, Y: rowBounds.Y + rowBounds.H/2})
	tester.Advance(500 * time.Millisecond)
	if bytes.Equal(beforeHover, tester.Image().Pix) {
		t.Fatal("moving over a recent repository did not change its rendered hover state")
	}
	writeScreenshot(t, "recent-row-hover", tester.Image())

	if err := tester.Click("Synthetic Loom Repo, " + repoPath + ", 0 images, Opened just now"); err != nil {
		t.Fatalf("click recent repository: %v", err)
	}
	if selected != repoPath {
		t.Fatalf("selected path = %q, want %q", selected, repoPath)
	}
	if opened == nil || opened.Path != repoPath || opened.Name != "Synthetic Loom Repo" {
		t.Fatalf("Open result = %#v", opened)
	}
	updated, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Recent) == 0 || updated.Recent[0].Path != repoPath {
		t.Fatalf("OpenRecent did not persist repo at front of recents: %#v", updated.Recent)
	}
}

func TestLandingRecentOpenReportsServiceFailure(t *testing.T) {
	isolateConfigDir(t)
	invalidPath := filepath.Join(t.TempDir(), "invalid repo")
	if err := os.WriteFile(invalidPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	var openErr error
	tester := ui.NewTester(Landing([]repoapp.Repository{{
		ID: invalidPath, Name: "Invalid Repo", Path: invalidPath,
	}}, LandingActions{
		SelectRepo: func(path string) {
			_, openErr = repoapp.New(nil).Open(path)
		},
	}), float32(800), float32(600))
	if err := tester.Click("Invalid Repo, " + invalidPath + ", 0 images, "); err != nil {
		t.Fatalf("click invalid repository: %v", err)
	}
	if openErr == nil || !strings.Contains(openErr.Error(), "open repo at") {
		t.Fatalf("OpenRecent error = %v, want contextual service failure", openErr)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 0 {
		t.Fatalf("failed OpenRecent changed recent list: %#v", cfg.Recent)
	}
}

func TestLandingLongRepositoryDetailsFitNarrowWindow(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), strings.Repeat("parent-", 10), "child", strings.Repeat("repo-", 18))
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	repoPath, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	repos, err := repoapp.New(nil).ListRecent()
	if err != nil {
		t.Fatal(err)
	}
	rows := append(repos, repoapp.Repository{
		ID: "synthetic-second", Name: "Secondary", Path: "/synthetic/secondary",
		ImageCount: 2, OpenedAt: "Opened yesterday",
	})
	tester := ui.NewTester(Landing(rows, LandingActions{}), float32(360), float32(640))
	assertLandingRecentWailsGeometry(t, tester, repos[0], 360, 640)
	secondLabel := "Secondary, /synthetic/secondary, 2 images, Opened yesterday"
	firstRow, firstFound := tester.AccessByRole(ui.RoleButton,
		fmt.Sprintf("%s, %s, %s, %s", repos[0].Name, repos[0].Path, imageCount(repos[0].ImageCount), repos[0].OpenedAt))
	secondRow, secondFound := tester.AccessByRole(ui.RoleButton, secondLabel)
	if !firstFound || !secondFound || absInt(pixelRound(secondRow.Bounds.Y-firstRow.Bounds.Y-firstRow.Bounds.H)-2) > 1 {
		t.Fatalf("Wails recent list gap: first=%#v second=%#v found=%t/%t; want 2px", firstRow.Bounds, secondRow.Bounds, firstFound, secondFound)
	}
	assertContained(t, tester, repoPath, 360, 640)
	assertContained(t, tester, repos[0].Name, 360, 640)
	assertRenderedText(t, tester.Image(), mustFind(t, tester, repos[0].Name))
	assertRenderedText(t, tester.Image(), mustFind(t, tester, repoPath))
	writeScreenshot(t, "recent-narrow-long-path", tester.Image())
}

func assertFound(t *testing.T, tester *ui.Tester, text string) {
	t.Helper()
	if _, ok := tester.Find(text); !ok {
		t.Fatalf("tester could not find %q", text)
	}
}

func assertLandingButtonAccent(t *testing.T, tester *ui.Tester, label string, accent s.Color, wantAccent bool) {
	t.Helper()
	button, found := tester.AccessByRole(ui.RoleButton, label)
	if !found {
		t.Fatalf("landing button %q is missing from the accessibility tree", label)
	}
	image := tester.Image()
	accentFound := false
	for y := max(0, int(button.Bounds.Y)); y < min(image.Bounds().Dy(), int(button.Bounds.Y+button.Bounds.H)) && !accentFound; y++ {
		for x := max(0, int(button.Bounds.X)); x < min(image.Bounds().Dx(), int(button.Bounds.X+button.Bounds.W)); x++ {
			pixel := image.RGBAAt(x, y)
			if pixel.R == accent.R && pixel.G == accent.G && pixel.B == accent.B && pixel.A == 255 {
				accentFound = true
				break
			}
		}
	}
	if accentFound != wantAccent {
		t.Fatalf("landing button %q accent surface present=%t, want=%t", label, accentFound, wantAccent)
	}
}

func assertLandingButtonHeight(t *testing.T, tester *ui.Tester, label string, want float32) {
	t.Helper()
	button, found := tester.AccessByRole(ui.RoleButton, label)
	if !found {
		t.Fatalf("landing button %q is missing from the accessibility tree", label)
	}
	if button.Bounds.H < want-0.5 || button.Bounds.H > want+0.5 {
		t.Fatalf("landing button %q height = %v, want %v", label, button.Bounds.H, want)
	}
}

func assertCenteredLandingSubtitle(t *testing.T, tester *ui.Tester, centerX int, theme *ui.Theme) {
	t.Helper()
	text := "Open an image folder as a local Loom repository. Assets stay on disk, and only the images you place appear on the Canvas."
	box := mustFind(t, tester, text)
	img := tester.Image()
	minX, maxX := img.Bounds().Dx(), -1
	expected := color.RGBA{R: theme.TextMuted.R, G: theme.TextMuted.G, B: theme.TextMuted.B, A: 255}
	for y := max(0, int(box.Y)); y < min(img.Bounds().Dy(), int(box.Y+box.H)); y++ {
		for x := max(0, int(box.X)); x < min(img.Bounds().Dx(), int(box.X+box.W)); x++ {
			if colorDifference(img.RGBAAt(x, y), expected) <= 80 {
				minX = min(minX, x)
				maxX = max(maxX, x)
			}
		}
	}
	if maxX < minX || absInt((minX+maxX)/2-centerX) > 2 {
		t.Fatalf("landing subtitle ink bounds center at %d, want %d; bounds=%d..%d box=%#v",
			(minX+maxX)/2, centerX, minX, maxX, box)
	}
}

func TestLandingUsesWailsPaletteInLightAndDarkThemes(t *testing.T) {
	for _, test := range []struct {
		name string
		dark bool
		base *ui.Theme
	}{
		{name: "light", base: ui.LightTheme()},
		{name: "dark", dark: true, base: ui.DarkTheme()},
	} {
		t.Run(test.name, func(t *testing.T) {
			tester := ui.NewTester(Landing(nil, LandingActions{}), float32(1200), float32(800))
			if test.dark {
				tester.SetDark(true)
				tester.Frame()
			}
			theme := landingTheme(test.base)
			screenshot := tester.Image()
			assertLandingPixelColor(t, screenshot, image.Pt(2, 200), theme.Background)

			welcome := mustFind(t, tester, "Welcome to Loom")
			cardOrigin := image.Pt(screenshot.Bounds().Dx()/2-420/2, int(welcome.Y)-120)
			assertLandingPixelColor(t, screenshot, cardOrigin.Add(image.Pt(16, 85)), theme.Surface)

			assetLabel := mustFind(t, tester, "Assets browse every file, including unplaced images.")
			assertLandingPixelColor(t, screenshot, image.Pt(int(assetLabel.X)-5, int(assetLabel.Y+assetLabel.H/2)), theme.Background)
		})
	}
}

func assertLandingPixelColor(t *testing.T, image *image.RGBA, point image.Point, want s.Color) {
	t.Helper()
	got := image.RGBAAt(point.X, point.Y)
	if got.R != want.R || got.G != want.G || got.B != want.B || got.A != 255 {
		t.Fatalf("landing pixel at %v = %#v, want opaque %v", point, got, want)
	}
}

func landingTextInkBounds(t *testing.T, tester *ui.Tester, text string, foreground s.Color) image.Rectangle {
	t.Helper()
	box := mustFind(t, tester, text)
	screen := tester.Image()
	want := color.RGBA{R: foreground.R, G: foreground.G, B: foreground.B, A: 255}
	ink := image.Rectangle{Min: image.Pt(screen.Bounds().Dx(), screen.Bounds().Dy()), Max: image.Pt(-1, -1)}
	for y := max(0, int(box.Y)); y < min(screen.Bounds().Dy(), int(box.Y+box.H)); y++ {
		for x := max(0, int(box.X)); x < min(screen.Bounds().Dx(), int(box.X+box.W)); x++ {
			if colorDifference(screen.RGBAAt(x, y), want) > 80 {
				continue
			}
			ink.Min.X, ink.Min.Y = min(ink.Min.X, x), min(ink.Min.Y, y)
			ink.Max.X, ink.Max.Y = max(ink.Max.X, x), max(ink.Max.Y, y)
		}
	}
	if ink.Max.X < ink.Min.X || ink.Max.Y < ink.Min.Y {
		t.Fatalf("text %q has no visible ink in bounds %#v", text, box)
	}
	ink.Max.X++
	ink.Max.Y++
	return ink
}

// Wails uses p-10/gap-5; the native width clamp keeps that spacing without overflow.
func assertEmptyLandingCardGeometry(t *testing.T, tester *ui.Tester, width, height int, theme *ui.Theme) {
	t.Helper()
	cardWidth := min(420, max(240, width-32))
	horizontalPadding := 40
	if cardWidth < 420 {
		horizontalPadding = 20
	}
	cardLeft := (width - cardWidth) / 2
	image := tester.Image()
	welcome := mustFind(t, tester, "Welcome to Loom")
	surfaceY := int(welcome.Y) - 10 // The Wails 20px mark-to-heading gap is empty card surface.
	wantSurface := color.RGBA{R: theme.Surface.R, G: theme.Surface.G, B: theme.Surface.B, A: 255}
	left, right := -1, -1
	for x := 0; x < width; x++ {
		if image.RGBAAt(x, surfaceY) == wantSurface {
			if left == -1 {
				left = x
			}
			right = x
		}
	}
	if left == -1 || right < left {
		t.Fatalf("welcome card surface not found at y=%d in %dx%d image", surfaceY, width, height)
	}
	if absInt(left-(cardLeft+1)) > 1 || absInt(right-(cardLeft+cardWidth-2)) > 1 {
		t.Fatalf("welcome card surface bounds at %dx%d = %d..%d, want card x=%d width=%d",
			width, height, left, right, cardLeft, cardWidth)
	}
	cardEdgeX := cardLeft + 10 // Ten pixels clears the rounded corner and the one-pixel border.
	top, bottom := -1, -1
	for y := 0; y < height; y++ {
		if image.RGBAAt(cardEdgeX, y) == wantSurface {
			if top == -1 {
				top = y
			}
			bottom = y
		}
	}
	markTop := int(welcome.Y) - landingWelcomeMarkSize - 20
	if top == -1 || absInt(markTop-top-40) > 1 {
		t.Fatalf("welcome card top padding at %dx%d: surface top=%d mark top=%d; want 40px", width, height, top, markTop)
	}
	if absInt(top+bottom-(height-1)) > 1 {
		t.Fatalf("welcome card surface is not vertically centered at %dx%d: surface top=%d bottom=%d; want viewport center",
			width, height, top, bottom)
	}
	featureLine := mustFind(t, tester, "Assets browse every file, including unplaced images.")
	featureInset := horizontalPadding + 14 // Card padding, then the panel's 12px padding and border.
	if absInt(pixelRound(featureLine.X)-(cardLeft+featureInset)) > 1 ||
		absInt(pixelRound(featureLine.X+featureLine.W)-(cardLeft+cardWidth-featureInset)) > 1 {
		t.Fatalf("welcome feature panel content at %dx%d = %#v, want %dpx card and 12px panel insets", width, height, featureLine, horizontalPadding)
	}

	var buttonBottom float32
	for _, label := range []string{"Open Folder", "Create New Repo"} {
		button, found := tester.AccessByRole(ui.RoleButton, label)
		if !found || button.Bounds.X <= float32(cardLeft) || button.Bounds.X+button.Bounds.W >= float32(cardLeft+cardWidth) {
			t.Fatalf("welcome card button %q bounds %#v exceed card x=%d width=%d", label, button.Bounds, cardLeft, cardWidth)
		}
		buttonBottom = max(buttonBottom, button.Bounds.Y+button.Bounds.H)
		assertLandingRectInside(t, "welcome card button "+label, button.Bounds, width, height)
	}
	if bottom == -1 || bottom-pixelRound(buttonBottom) < 38 || bottom-pixelRound(buttonBottom) > 41 {
		t.Fatalf("welcome card bottom padding at %dx%d: surface bottom=%d button bottom=%v; want 40px", width, height, bottom, buttonBottom)
	}
}

func mustFind(t *testing.T, tester *ui.Tester, text string) ui.Rect {
	t.Helper()
	rect, ok := tester.Find(text)
	if !ok {
		t.Fatalf("tester could not find %q", text)
	}
	return rect
}

func assertContained(t *testing.T, tester *ui.Tester, text string, width, height int) {
	t.Helper()
	rect := mustFind(t, tester, text)
	if rect.W <= 0 || rect.H <= 0 || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > float32(width) || rect.Y+rect.H > float32(height) {
		t.Fatalf("%q bounds %#v exceed %dx%d viewport", text, rect, width, height)
	}
}

func assertRenderedText(t *testing.T, img *image.RGBA, rect ui.Rect) {
	t.Helper()
	left, top := max(0, int(rect.X)), max(0, int(rect.Y))
	right, bottom := min(img.Bounds().Dx(), int(rect.X+rect.W)), min(img.Bounds().Dy(), int(rect.Y+rect.H))
	background := img.RGBAAt(left, top)
	changed := 0
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			if img.RGBAAt(x, y) != background {
				changed++
			}
		}
	}
	if changed < 5 {
		t.Fatalf("text bounds %#v contain only %d non-background pixels", rect, changed)
	}
}

func writeScreenshot(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	if img.Bounds().Empty() {
		t.Fatal("tester returned an empty image")
	}
	path := filepath.Join("..", ".cache", "native-landing", name+".png")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func isolateConfigDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("HOME", dir)
}
