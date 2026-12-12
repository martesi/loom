package nativeui

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeFolderBreadcrumbsNavigateAndDropToAncestors(t *testing.T) {
	isolateConfigDir(t)
	path := filepath.Join(t.TempDir(), "Asset breadcrumb repository")
	seedRepositoryWithOneImage(t, path)
	deepest := filepath.Join("First", "Second", "Third")
	if err := os.MkdirAll(filepath.Join(path, deepest), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"move-to-first.png", "move-to-root.png"} {
		writePNG(t, filepath.Join(path, deepest, name), color.RGBA{R: 90, G: 145, B: 75, A: 255})
	}
	d, dispatcher, tester := openArchivedAssetBrowser(t, path)
	openCatalogDrawer(t, tester)
	tester.Resize(float32(1240), float32(1040))
	tester.Frame()
	open := func(label, target string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
		awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder != nil && d.assetFolder.pending }, nil, "breadcrumb folder")
		tester.Frame()
		if d.assetFolder == nil || d.assetFolder.failed || d.assetFolder.path != target {
			t.Fatalf("%q opened %+v, want %q", label, d.assetFolder, target)
		}
	}
	open("Folders", "")
	open("Folder: First", "First")
	open("Folder: Second", filepath.Join("First", "Second"))
	open("Folder: Third", deepest)
	for _, name := range []string{"Repository root", "Folder path: First", "Folder path: First/Second"} {
		if button, ok := tester.AccessByRole(ui.RoleButton, name); !ok || button.Disabled {
			t.Fatalf("ancestor %q is not available: %+v present=%t", name, button, ok)
		}
	}

	if service.InspectorMoveSupported() {
		drop := func(name, target, targetDir string) {
			t.Helper()
			tester.Advance(time.Second)
			row := rowForName(d.assetFolder.rows, name)
			src := requirePageButton(t, tester, d, canvasPage, assetListItemLabel(row.ID, name)).Bounds
			dst := requirePageButton(t, tester, d, canvasPage, target).Bounds
			x, y := dst.X+dst.W/2, dst.Y+dst.H/2
			tester.Press(ui.Point{X: src.X + src.W/2, Y: src.Y + src.H/2}, 0)
			tester.MoveTo(ui.Point{X: x, Y: y})
			tester.Release(ui.Point{X: x, Y: y})
			tester.Frame()
			if !d.assetFolderMovePendingOnUI() {
				t.Fatalf("%s drop did not start: %q", target, tester.Texts())
			}
			awaitRepositoryPhase(t, dispatcher, d.assetFolderMovePendingOnUI, nil, "ancestor drop")
			tester.Frame()
			image, err := (&service.ImageService{}).GetImage(path, row.ID)
			want := filepath.Join(d.workspace.Repository.Path, targetDir, name)
			if err != nil || image == nil || image.FilePath != want {
				t.Fatalf("drop on %q saved %v, want %q: %v", target, image, want, err)
			}
			if d.assetFolder.path != deepest {
				t.Fatalf("dropping should not navigate: %q", d.assetFolder.path)
			}
		}
		drop("move-to-first.png", "Folder path: First", "First")
		drop("move-to-root.png", "Repository root", "")
	}
	open("Folder path: First", "First")
	open("Repository root", "")
}
