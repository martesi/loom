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
				tester := ui.NewTester(Landing(nil, LandingActions{}), float32(viewport.width), float32(viewport.height))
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
				y := pixelRound(welcome.Y) - 56 - 20
				screen := tester.Image()
				assertMarkSpatialSignature(t, screen, geometry, image.Pt(x, y), 56, 1)
				assertEmptyLandingCardGeometry(t, tester, viewport.width, viewport.height, theme)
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
				}), float32(viewport.width), float32(viewport.height))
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
				assertLandingRecentWailsGeometry(t, tester, repos[0], viewport.width, viewport.height)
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
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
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
	tester.ClickAt(ui.Point{X: float32(click.X), Y: float32(click.Y)})
	tester.Frame()
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != repository.Path || len(desktop.workspace.Assets) != 1 ||
		filepath.Base(desktop.workspace.Assets[0].FilePath) != "portrait.png" {
		t.Fatalf("clicking the recent mark did not open its SQLite workspace: %#v", desktop.workspace)
	}
}

// These bounds mirror landing.tsx's base classes, which stay unchanged at narrow widths.
func assertLandingRecentWailsGeometry(t *testing.T, tester *ui.Tester, repo repoapp.Repository, width, height int) {
	t.Helper()
	rowLabel := fmt.Sprintf("%s, %s, %s, %s", repo.Name, repo.Path, imageCount(repo.ImageCount), repo.OpenedAt)
	row, found := tester.AccessByRole(ui.RoleButton, rowLabel)
	if !found {
		t.Fatalf("Wails recent row %q is missing", rowLabel)
	}
	assertLandingRectInside(t, "recent row", row.Bounds, width, height)
	if absInt(pixelRound(row.Bounds.X)-20) > 1 || absInt(pixelRound(row.Bounds.W)-(width-40)) > 1 ||
		absInt(pixelRound(row.Bounds.H)-66) > 1 {
		t.Fatalf("Wails recent row bounds at %dx%d = %#v, want x=20 width=%d height=66", width, height, row.Bounds, width-40)
	}

	brand := mustFind(t, tester, "Loom")
	headerMarkX := pixelRound(brand.X) - landingHeaderMarkSize - landingHeaderBrandGap
	headerMarkY := pixelRound(brand.Y + brand.H/2 - float32(landingHeaderMarkSize)/2)
	recent := mustFind(t, tester, "RECENT")
	recentInk := landingTextInkBounds(t, tester, "RECENT", landingSubtleText())
	if headerMarkX != 28 || absInt(recentInk.Min.X-28) > 1 {
		t.Fatalf("Wails header/list left inset at %dx%d: mark x=%d Recent ink=%v; want 28px", width, height, headerMarkX, recentInk)
	}
	openFolder, openFound := tester.AccessByRole(ui.RoleButton, "Open Folder")
	newRepo, newFound := tester.AccessByRole(ui.RoleButton, "New Repo")
	if !openFound || !newFound {
		t.Fatalf("Wails header buttons missing: Open Folder=%t New Repo=%t", openFound, newFound)
	}
	assertLandingRectInside(t, "header Open Folder", openFolder.Bounds, width, height)
	assertLandingRectInside(t, "header New Repo", newRepo.Bounds, width, height)
	if absInt(pixelRound(newRepo.Bounds.X+newRepo.Bounds.W)-(width-28)) > 1 ||
		absInt(pixelRound(openFolder.Bounds.X+openFolder.Bounds.W+8)-pixelRound(newRepo.Bounds.X)) > 1 {
		t.Fatalf("Wails header action geometry at %dx%d: open=%#v new=%#v; want 28px edge inset and 8px gap", width, height, openFolder.Bounds, newRepo.Bounds)
	}
	brandCenterY := brand.Y + brand.H/2
	if absInt(pixelRound(float32(headerMarkY)+float32(landingHeaderMarkSize)/2-brandCenterY)) > 1 ||
		absInt(pixelRound(openFolder.Bounds.Y+openFolder.Bounds.H/2-brandCenterY)) > 1 ||
		absInt(pixelRound(newRepo.Bounds.Y+newRepo.Bounds.H/2-brandCenterY)) > 1 {
		t.Fatalf("Wails header items are not vertically centered at %dx%d: brand=%#v open=%#v new=%#v markY=%d",
			width, height, brand, openFolder.Bounds, newRepo.Bounds, headerMarkY)
	}
	headerTop := pixelRound(openFolder.Bounds.Y) - 20 // Wails header uses 20px top padding.
	if headerTop != 0 {
		t.Fatalf("Wails Recent header starts at y=%d at %dx%d, want y=0 (Open Folder bounds=%#v)",
			headerTop, width, height, openFolder.Bounds)
	}
	listGap := row.Bounds.Y - recent.Y - recent.H
	if listGap < 6 || listGap > 14 {
		t.Fatalf("Wails Recent-to-list spacing at %dx%d = %v, want about 8px", width, height, listGap)
	}

	mark := landingRecentMarkOrigin(row.Bounds)
	name := mustFind(t, tester, repo.Name)
	path := mustFind(t, tester, repo.Path)
	count := mustFind(t, tester, imageCount(repo.ImageCount))
	openedAt := mustFind(t, tester, repo.OpenedAt)
	nameRight, pathRight := name.X+name.W, path.X+path.W
	availableTextRight := count.X - 14
	if mark.X != pixelRound(row.Bounds.X)+12 || absInt(pixelRound(name.X)-mark.X-landingRepoMarkSize-14) > 1 ||
		absInt(pixelRound(path.X)-pixelRound(name.X)) > 1 || name.Y >= path.Y ||
		name.W <= 0 || path.W <= 0 || nameRight > availableTextRight+1 || pathRight > availableTextRight+1 {
		t.Fatalf("Wails name/path flex column at %dx%d: mark=%v name=%#v path=%#v count=%#v; text must truncate inside the metadata column",
			width, height, mark, name, path, count)
	}
	if absInt(pixelRound(count.X+count.W+14)-pixelRound(openedAt.X)) > 1 ||
		absInt(pixelRound(openedAt.W)-130) > 1 ||
		absInt(pixelRound(openedAt.X+openedAt.W)-(pixelRound(row.Bounds.X+row.Bounds.W)-12)) > 1 {
		t.Fatalf("Wails inline metadata at %dx%d: count=%#v opened=%#v row=%#v; want 14px gap and a 130px right-aligned timestamp",
			width, height, count, openedAt, row.Bounds)
	}
	rowCenter := row.Bounds.Y + row.Bounds.H/2
	if absInt(pixelRound(count.Y+count.H/2)-pixelRound(rowCenter)) > 1 ||
		absInt(pixelRound(openedAt.Y+openedAt.H/2)-pixelRound(rowCenter)) > 1 {
		t.Fatalf("Wails inline metadata is not vertically centered in row at %dx%d: count=%#v opened=%#v row=%#v",
			width, height, count, openedAt, row.Bounds)
	}
	assertLandingRectInside(t, "repository name", name, width, height)
	assertLandingRectInside(t, "repository path", path, width, height)
	assertLandingRectInside(t, "image count", count, width, height)
	assertLandingRectInside(t, "opened-at metadata", openedAt, width, height)
}

func assertLandingRectInside(t *testing.T, label string, rect ui.Rect, width, height int) {
	t.Helper()
	if rect.W <= 0 || rect.H <= 0 || rect.X < 0 || rect.Y < 0 ||
		rect.X+rect.W > float32(width) || rect.Y+rect.H > float32(height) {
		t.Fatalf("%s bounds %#v exceed %dx%d viewport", label, rect, width, height)
	}
}
