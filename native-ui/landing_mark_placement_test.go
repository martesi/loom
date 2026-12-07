package nativeui

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

func landingRecentMarkOrigin(rowBounds ui.Rect) image.Point {
	// The button adds 12px padding and centers its fixed-size mark vertically.
	return image.Pt(
		pixelRound(rowBounds.X)+12,
		pixelRound(rowBounds.Y+rowBounds.H/2-float32(landingRepoMarkSize)/2),
	)
}

func TestLandingEmptyMarkPlacementAcrossViewportsAndThemes(t *testing.T) {
	geometry := loadLandingMarkGeometry(t)
	for _, viewport := range landingMarkViewports() {
		for _, dark := range []bool{false, true} {
			name := fmt.Sprintf("%s-%s", viewport.name, themeName(dark))
			t.Run(name, func(t *testing.T) {
				tester := ui.NewTester(Landing(nil, LandingActions{}), viewport.width, viewport.height)
				if dark {
					tester.SetDark(true)
					tester.Frame()
				}

				theme := landingTheme(ui.LightTheme())
				if dark {
					theme = landingTheme(ui.DarkTheme())
				}
				assertCenteredLandingSubtitle(t, tester, viewport.width/2, theme)
				welcome := mustFind(t, tester, "Welcome to Loom")
				x := viewport.width/2 - 56/2
				welcomeGap := 20
				if viewport.width < 480 {
					welcomeGap = 16
				}
				y := pixelRound(welcome.Y) - 56 - welcomeGap
				screen := tester.Image()
				assertMarkSpatialSignature(t, screen, geometry, image.Pt(x, y), 56, 1)
				assertLandingMarkIsDecorative(t, tester)
				assertLandingButtonFocusable(t, tester, "Open Folder")
				assertLandingButtonFocusable(t, tester, "Create New Repo")
				assertContained(t, tester, "Open Folder", viewport.width, viewport.height)
				assertContained(t, tester, "Create New Repo", viewport.width, viewport.height)
				assertLandingButtonAccent(t, tester, "Open Folder", theme.Accent, true)
				assertLandingButtonAccent(t, tester, "Create New Repo", theme.Accent, false)
				assertLandingButtonHeight(t, tester, "Open Folder", 34)
				assertLandingButtonHeight(t, tester, "Create New Repo", 34)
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
	var err error
	repoPath, err = filepath.EvalSymlinks(repoPath)
	if err != nil {
		t.Fatalf("resolve disposable repository path: %v", err)
	}
	opened, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatalf("open disposable SQLite repository: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoPath, ".loom", "db.sqlite")); err != nil {
		t.Fatalf("repository SQLite database is missing: %v", err)
	}
	repos, err := repoapp.New(nil).ListRecent()
	if err != nil {
		t.Fatalf("list recent repositories through repoapp: %v", err)
	}
	if opened.Path != repoPath || len(repos) != 1 || repos[0].Name != "Synthetic Recent" || repos[0].Path != opened.Path {
		t.Fatalf("repoapp recent fixture = %#v", repos)
	}

	geometry := loadLandingMarkGeometry(t)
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
				theme := landingTheme(ui.LightTheme())
				if dark {
					theme = landingTheme(ui.DarkTheme())
				}

				row, found := tester.AccessByRole(ui.RoleButton, rowLabel)
				if !found || !row.Focusable || row.Bounds.W <= 0 || row.Bounds.H <= 0 {
					t.Fatalf("recent row accessibility target = %#v, found=%v", row, found)
				}
				brand := mustFind(t, tester, "Loom")
				screen := tester.Image()
				headerX := pixelRound(brand.X) - landingHeaderMarkSize - landingHeaderBrandGap
				headerY := pixelRound(brand.Y + brand.H/2 - 26.0/2)
				assertMarkSpatialSignature(t, screen, geometry, image.Pt(headerX, headerY), landingHeaderMarkSize, 1)

				rowOrigin := landingRecentMarkOrigin(row.Bounds)
				assertMarkSpatialSignature(t, screen, geometry, rowOrigin, 38, 1)
				assertLandingMarkIsDecorative(t, tester)
				assertLandingButtonFocusable(t, tester, "Open Folder")
				assertLandingButtonFocusable(t, tester, "New Repo")
				assertLandingButtonAccent(t, tester, "Open Folder", theme.Accent, false)
				assertLandingButtonAccent(t, tester, "New Repo", theme.Accent, true)
				assertLandingButtonHeight(t, tester, "Open Folder", 32)
				assertLandingButtonHeight(t, tester, "New Repo", 32)
				assertContained(t, tester, "Open Folder", viewport.width, viewport.height)
				assertContained(t, tester, "New Repo", viewport.width, viewport.height)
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

func TestLandingRecentMarkSymlinkedPathCanonicalization(t *testing.T) {
	isolateConfigDir(t)
	tempRoot := t.TempDir()
	realRoot := filepath.Join(tempRoot, "real recent root")
	if err := os.MkdirAll(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	aliasRoot := filepath.Join(tempRoot, "recent root alias")
	if err := os.Symlink(realRoot, aliasRoot); err != nil {
		t.Skipf("directory symlinks are not supported here: %v", err)
	}
	aliasPath := filepath.Join(aliasRoot, "Synthetic Recent")
	if err := os.MkdirAll(aliasPath, 0o755); err != nil {
		t.Fatal(err)
	}
	canonicalPath, err := filepath.EvalSymlinks(aliasPath)
	if err != nil {
		t.Fatalf("resolve symlinked recent path: %v", err)
	}
	opened, err := repoapp.New(nil).Open(aliasPath)
	if err != nil {
		t.Fatalf("open repository through symlink: %v", err)
	}
	recent, err := repoapp.New(nil).ListRecent()
	if err != nil {
		t.Fatalf("list repository opened through symlink: %v", err)
	}
	aliasInfo, aliasErr := os.Stat(aliasPath)
	canonicalInfo, canonicalErr := os.Stat(canonicalPath)
	if aliasErr != nil || canonicalErr != nil || !os.SameFile(aliasInfo, canonicalInfo) {
		t.Fatalf("symlink and resolved paths do not identify the same repository: aliasErr=%v canonicalErr=%v", aliasErr, canonicalErr)
	}
	if opened.Path != canonicalPath || len(recent) != 1 || recent[0].Path != opened.Path {
		t.Fatalf("symlinked repository identity: opened=%q recent=%#v want canonical=%q", opened.Path, recent, canonicalPath)
	}
}

func TestLandingMarkPointerOpensSQLiteDesktopWorkspace(t *testing.T) {
	isolateConfigDir(t)
	repository := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Synthetic Mark Workspace"))
	if _, err := os.Stat(filepath.Join(repository.Path, ".loom", "db.sqlite")); err != nil {
		t.Fatalf("SQLite-backed recent repository is missing: %v", err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()

	rowLabel := fmt.Sprintf("%s, %s, %s, %s", repository.Name, repository.Path, imageCount(repository.ImageCount), repository.OpenedAt)
	row, found := tester.AccessByRole(ui.RoleButton, rowLabel)
	if !found || row.Name != rowLabel || !row.Focusable || row.Bounds.W <= 0 || row.Bounds.H <= 0 {
		t.Fatalf("recent row accessible name/target = %#v, found=%v; want unchanged name %q", row, found, rowLabel)
	}
	assertLandingMarkIsDecorative(t, tester)

	expectedMarkOrigin := landingRecentMarkOrigin(row.Bounds)
	geometry := loadLandingMarkGeometry(t)
	screen := tester.Image()
	markOrigin := assertMarkSpatialSignature(t, screen, geometry, expectedMarkOrigin, landingRepoMarkSize, 1)
	markRect := image.Rect(markOrigin.X, markOrigin.Y, markOrigin.X+landingRepoMarkSize, markOrigin.Y+landingRepoMarkSize)
	click := image.Pt(markRect.Min.X+landingRepoMarkSize/2, markRect.Min.Y+landingRepoMarkSize/2)
	if !click.In(markRect) || float32(click.X) < row.Bounds.X || float32(click.Y) < row.Bounds.Y ||
		float32(click.X) >= row.Bounds.X+row.Bounds.W || float32(click.Y) >= row.Bounds.Y+row.Bounds.H {
		t.Fatalf("mark click point %v is not inside both rendered mark bounds %v and recent target %#v", click, markRect, row.Bounds)
	}
	tester.ClickAt(float32(click.X), float32(click.Y))
	tester.Frame()
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != repository.Path || len(desktop.workspace.Assets) != 1 ||
		filepath.Base(desktop.workspace.Assets[0].FilePath) != "portrait.png" {
		t.Fatalf("clicking the recent mark did not open its SQLite workspace: %#v", desktop.workspace)
	}
}
