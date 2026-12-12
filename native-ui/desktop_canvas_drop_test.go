package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeExternalFileDropMatchesCanvasMode(t *testing.T) {
	for _, mode := range []workspaceToolbarMode{workspaceToolbarEdit, workspaceToolbarView} {
		t.Run(string(mode), func(t *testing.T) {
			desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
			path := fixture.path
			images, settings := &service.ImageService{}, &service.SettingsService{}
			if err := settings.Set(path, settingsImportModeKey, "move"); err != nil {
				t.Fatal(err)
			}
			if err := settings.Set(path, canvasModeSetting, string(mode)); err != nil {
				t.Fatal(err)
			}
			view := service.Viewport{X: 39, Y: 18, Zoom: 1.25}
			if err := images.SetViewport(path, view); err != nil {
				t.Fatal(err)
			}
			desktop.runOnUI(func() {
				desktop.workspace.Mode = string(mode)
				desktop.workspace.Viewport = view
			})
			tester.Frame()

			source, original := nativeFileDropFixture(t, path, "Dropped media.png")
			untouched := filepath.Join(path, "Unselected media.png")
			if err := os.WriteFile(untouched, original, 0o600); err != nil {
				t.Fatal(err)
			}
			bounds := committedCanvasBounds(t, tester)
			if !tester.DropFiles(ui.Point{X: bounds.X + 8, Y: bounds.Y + 8}, source) {
				t.Fatal("the real Canvas drop target did not take a file")
			}
			awaitDesktopLoad(t, desktop, dispatcher)
			tester.Frame()

			id := desktop.selectedID
			if mode == workspaceToolbarView {
				if len(desktop.canvasDrawers.assetsSelection) != 1 || desktop.drawerAssetsVisibleOnUI() {
					t.Fatal("View drop did not queue one Assets selection while keeping the drawer closed")
				}
				id = desktop.canvasDrawers.assetsSelection[0]
			}
			dropped, err := images.GetImage(path, id)
			if err != nil || dropped == nil || dropped.FilePath != filepath.Join(path, filepath.Base(source)) {
				t.Fatalf("drop did not reveal a new repository-root media file: %+v (%v)", dropped, err)
			}
			if mode == workspaceToolbarEdit {
				if desktop.page != canvasPage || !dropped.Placed ||
					dropped.CanvasX != (float64(bounds.W)/2-view.X)/view.Zoom ||
					dropped.CanvasY != (float64(bounds.H)/2-view.Y)/view.Zoom {
					t.Fatalf("editable Canvas did not place at the world center: %+v", dropped)
				}
			} else {
				if desktop.page != canvasPage || dropped.Placed {
					t.Fatalf("View placed geometry instead of revealing an unplaced asset: %+v", dropped)
				}
				tester.Key(ui.Cmd, ui.KeyB)
				tester.Frame()
				row, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(dropped.ID, dropped.FileName))
				if !found || !row.Checked {
					t.Fatalf("View did not select the revealed Assets row: %+v", row)
				}
			}
			before, err := os.Stat(source)
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(dropped.FilePath)
			if err != nil || os.SameFile(before, after) {
				t.Fatalf("drop did not create an independent copy: %v", err)
			}
			for _, file := range []string{source, dropped.FilePath} {
				if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, original) {
					t.Fatalf("drop changed bytes for %q: %v", file, err)
				}
			}
			for _, row := range desktop.workspace.Assets {
				if row.FilePath == untouched {
					t.Fatal("drop discovered an unrelated file")
				}
			}
		})
	}
}

func TestNativeExternalFileDropRejectsNonMediaAndRemotePaths(t *testing.T) {
	desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	source, original := nativeFileDropFixture(t, fixture.path, "Do not import.png")
	unsupported := filepath.Join(t.TempDir(), "Unsupported.txt")
	if err := os.WriteFile(unsupported, original, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{unsupported, "https://example.invalid/media.png", "file://remote.invalid/media.png", "//remote.invalid/share/media.png"} {
		bounds := committedCanvasBounds(t, tester)
		if !tester.DropFiles(ui.Point{X: bounds.X + 8, Y: bounds.Y + 8}, source, bad) {
			t.Fatalf("the Canvas drop target did not validate the fixture: %q", bad)
		}
		awaitDesktopLoad(t, desktop, dispatcher)
		tester.Frame()
		if !strings.Contains(desktop.errorText, "not a local media file") {
			t.Fatalf("invalid drop did not report rejection for %q: %q", bad, desktop.errorText)
		}
		if _, err := os.Stat(filepath.Join(fixture.path, filepath.Base(source))); !os.IsNotExist(err) {
			t.Fatalf("invalid drop imported a valid prefix: %v", err)
		}
	}
}

func TestNativeExternalFileDropYieldsToSurfaceAndRepositoryChanges(t *testing.T) {
	for _, transition := range []string{"Assets", "Picker", "Repository"} {
		t.Run(transition, func(t *testing.T) {
			desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
			source, _ := nativeFileDropFixture(t, fixture.path, "Do not import.png")
			bounds := committedCanvasBounds(t, tester)
			dropX, dropY := bounds.X+8, bounds.Y+8
			generation := desktop.generation
			var other string
			switch transition {
			case "Assets":
				if err := tester.Click("Assets"); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
				drawer, ok := tester.AccessByRole(ui.RoleRegion, "Assets drawer")
				if !ok {
					t.Fatal("Assets drawer did not open")
				}
				dropX, dropY = drawer.Bounds.X+drawer.Bounds.W/2, drawer.Bounds.Y+drawer.Bounds.H/2
			case "Picker":
				// Leave the old Canvas hit target mounted for the native
				// event. The app must recheck its owner before accepting it.
				desktop.runOnUI(func() { desktop.mediaPickerPending = true })
			case "Repository":
				other, _, _ = seedCachedPreviewRepositoryAt(t, filepath.Join(t.TempDir(), "Next repository"))
				desktop.openRepository(other)
			}
			taken := tester.DropFiles(ui.Point{X: dropX, Y: dropY}, source)
			if transition == "Assets" && taken {
				t.Fatal("external file drops reached a non-Canvas surface")
			}
			if transition == "Repository" {
				awaitDesktopLoad(t, desktop, dispatcher)
				assertRepositoryPathSameFile(t, other, desktop.workspace.Repository.Path)
				if desktop.generation != generation+1 {
					t.Fatal("a stale file drop submitted a second repository navigation")
				}
				if _, err := os.Stat(filepath.Join(other, filepath.Base(source))); !os.IsNotExist(err) {
					t.Fatalf("stale drop wrote into the new repository: %v", err)
				}
			} else if desktop.generation != generation || desktop.loading {
				t.Fatal("a blocked file drop submitted a repository navigation")
			}
			if _, err := os.Stat(filepath.Join(fixture.path, filepath.Base(source))); !os.IsNotExist(err) {
				t.Fatalf("blocked drop wrote a file during %s: %v", transition, err)
			}
		})
	}
}

func nativeFileDropFixture(t *testing.T, repoPath, name string) (string, []byte) {
	t.Helper()
	original, err := os.ReadFile(filepath.Join(repoPath, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(source, original, 0o600); err != nil {
		t.Fatal(err)
	}
	return source, original
}
