package nativeui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeMediaPickerImportsCopyAndLinkToRepositoryRoot(t *testing.T) {
	desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	original, err := os.ReadFile(filepath.Join(fixture.path, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	sourceDirectory := t.TempDir()
	source := func(name string) string {
		t.Helper()
		path := filepath.Join(sourceDirectory, name)
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	copyPath, linkPath := source("Picked copy.png"), source("Picked link.png")
	secondCopy := source("Second picked copy.png")
	album := filepath.Join(fixture.path, "Album")
	if err := os.Mkdir(album, 0o755); err != nil {
		t.Fatal(err)
	}
	var picked []string
	var title string
	desktop.runOnUI(func() {
		desktop.mediaPicker = func(prompt string) ([]string, error) {
			title = prompt
			return picked, nil
		}
	})
	tester.Frame()
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	awaitFolder := func(label string) {
		t.Helper()
		timer := time.NewTimer(4 * time.Second)
		defer timer.Stop()
		for !slices.Contains(tester.Texts(), label) {
			select {
			case update := <-dispatcher.updates:
				update()
				tester.Frame()
			case <-timer.C:
				t.Fatalf("folder did not show %q: %q", label, tester.Texts())
			}
		}
	}
	assertImport := func(path string, linked bool) {
		t.Helper()
		awaitDesktopLoad(t, desktop, dispatcher)
		tester.Frame()
		selection := desktop.canvasDrawers.assetsSelection
		if len(selection) == 0 {
			t.Fatal("picker did not select the imported asset in Assets")
		}
		result, err := (&service.ImageService{}).GetImage(fixture.path, selection[0])
		wantPath := filepath.Join(fixture.path, filepath.Base(path))
		if err != nil || result == nil || result.FilePath != wantPath || result.Placed || desktop.page != canvasPage || desktop.assetFolder != nil {
			t.Fatalf("import did not reveal an unplaced repository-root file: %+v (%v)", result, err)
		}
		row, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(result.ID, result.FileName))
		if !found || !row.Checked {
			t.Fatalf("imported asset is not selected: %+v (%v)", row, found)
		}
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		after, err := os.Stat(wantPath)
		if err != nil || os.SameFile(before, after) != linked {
			t.Fatalf("import did not apply the requested link setting (linked=%t): %v", linked, err)
		}
		for _, file := range []string{path, wantPath} {
			if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, original) {
				t.Fatalf("import did not preserve bytes for %q: %v", file, err)
			}
		}
		repo, err := store.Bootstrap(fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		var pickerCopy bool
		var fingerprint string
		var revision int64
		err = repo.DB.QueryRow(`SELECT o.picker_copy, COALESCE(i.source_fingerprint, ''), i.source_revision
			FROM images i JOIN import_file_ownership o ON i.id = o.image_id WHERE i.id = ?`, result.ID).
			Scan(&pickerCopy, &fingerprint, &revision)
		if closeErr := repo.Close(); err != nil || closeErr != nil || pickerCopy == linked {
			t.Fatalf("mounted picker provenance: Copy=%t linked=%t query=%v close=%v", pickerCopy, linked, err, closeErr)
		}
		if !linked && (fingerprint != fmt.Sprintf("%x", sha256.Sum256(original)) || revision != 1) {
			t.Fatalf("mounted Picker Copy lacks its initial revision/fingerprint: %d / %q", revision, fingerprint)
		}
		if _, err := os.Stat(filepath.Join(album, filepath.Base(path))); !os.IsNotExist(err) {
			t.Fatalf("unexpected import into the mounted album: %v", err)
		}
	}

	click("Assets")
	click("Folders")
	awaitFolder("Folder: Album")
	click("Folder: Album")
	awaitFolder("No image assets in this folder.")
	unselected := filepath.Join(fixture.path, "Unselected picker media.png")
	if err := os.WriteFile(unselected, original, 0o600); err != nil {
		t.Fatal(err)
	}
	picked = []string{copyPath, secondCopy}
	click("Repository actions")
	click("Import media")
	if title != "Import media to "+desktop.workspace.Repository.Name {
		t.Fatalf("picker did not identify the destination: %q", title)
	}
	assertImport(copyPath, false)
	if len(desktop.canvasDrawers.assetsSelection) != 2 {
		t.Fatalf("picker did not select both files: %v", desktop.canvasDrawers.assetsSelection)
	}
	if slices.ContainsFunc(desktop.workspace.Assets, func(row service.LibraryRow) bool { return row.FilePath == unselected }) {
		t.Fatal("picker discovered an unselected file")
	}
	second, err := (&service.ImageService{}).GetImage(fixture.path, desktop.canvasDrawers.assetsSelection[1])
	if err != nil || second.FilePath != filepath.Join(fixture.path, filepath.Base(secondCopy)) {
		t.Fatalf("second picked file was not included in the selection: %+v (%v)", second, err)
	}

	if err := (&service.SettingsService{}).Set(fixture.path, settingsImportModeKey, "link"); err != nil {
		t.Fatal(err)
	}
	picked = []string{linkPath}
	runPickerMenuAction(t, tester)
	assertImport(linkPath, true)

	unsupported := source("Not media.txt")
	valid := source("No partial import.png")
	picked = []string{valid, unsupported}
	runPickerMenuAction(t, tester)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	assertUnifiedActionFailure(t, desktop, tester, "Couldn’t import media", "Check the selected files and try again.")
	if _, err := os.Stat(filepath.Join(fixture.path, filepath.Base(valid))); !os.IsNotExist(err) {
		t.Fatalf("invalid picker batch wrote a valid prefix: %v", err)
	}

	if err := (&service.SettingsService{}).Set(fixture.path, settingsImportModeKey, "move"); err != nil {
		t.Fatal(err)
	}
	picked = []string{valid}
	runPickerMenuAction(t, tester)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	assertUnifiedActionFailure(t, desktop, tester, "Couldn’t import media", "Choose Copy or Link in Settings, then try again.")
	if data, err := os.ReadFile(valid); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("rejected Move changed its source: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fixture.path, filepath.Base(valid))); !os.IsNotExist(err) {
		t.Fatalf("rejected Move silently imported a copy: %v", err)
	}
}

func TestNativeMediaPickerFailureUsesUnifiedNotice(t *testing.T) {
	desktop, _, tester, _ := openCanvasPointerFixture(t)
	generation := desktop.generation
	desktop.runOnUI(func() {
		desktop.mediaPicker = func(string) ([]string, error) { return nil, errors.New("fixture picker failed") }
	})
	tester.Frame()
	runPickerMenuAction(t, tester)
	assertUnifiedActionFailure(t, desktop, tester, "Couldn’t open the file picker", "Try Import media again.")
	if desktop.mediaPickerPending || desktop.loading || desktop.generation != generation {
		t.Fatal("failed picker started a repository import")
	}
}

func TestNativeMediaPickerRejectsStaleOrCanceledReturns(t *testing.T) {
	for _, transition := range []string{"folder", "repository", "Inspector", "Trash confirmation", "Rescan", "cancel"} {
		t.Run(transition, func(t *testing.T) {
			desktop, dispatcher, tester, fixture := openCanvasPointerFixture(t)
			source := filepath.Join(t.TempDir(), "Do not import.png")
			writePNG(t, source, color.RGBA{R: 240, A: 255})
			other, _, _ := seedCachedPreviewRepositoryAt(t, filepath.Join(t.TempDir(), "Other repository"))
			openCatalogDrawer(t, tester)
			selected := fixture.ids["a.png"]
			clickShelfControl(t, tester, assetListItemLabel(selected, "a.png"))
			called := false
			generation := desktop.generation
			desktop.runOnUI(func() {
				desktop.mediaPicker = func(string) ([]string, error) {
					called = true
					switch transition {
					case "folder":
						desktop.runOnUI(func() { desktop.changeAssetFolderOnUI("") })
					case "repository":
						desktop.openRepository(other)
					case "Inspector":
						desktop.runOnUI(func() { desktop.openInspectorOnUI(desktop.inspectorScopeOnUI(), "") })
					case "Trash confirmation":
						desktop.runOnUI(func() {
							if request := desktop.drawerAssetLifecycleRequestOnUI(trashAssetsAction); request != nil {
								desktop.startTrashRequestOnUI(request)
							}
						})
					case "Rescan":
						desktop.runOnUI(func() {
							desktop.paletteRescan = func(ctx context.Context, _ string) (int, error) {
								<-ctx.Done()
								return 0, ctx.Err()
							}
							desktop.startPaletteRescanOnUI("rescan-repository")
						})
					case "cancel":
						return nil, nil
					}
					return []string{source}, nil
				}
			})
			tester.Frame()
			runPickerMenuAction(t, tester)
			if !called || desktop.mediaPickerPending {
				t.Fatal("picker did not complete its deferred return")
			}
			if transition == "repository" {
				awaitDesktopLoad(t, desktop, dispatcher)
				assertRepositoryPathSameFile(t, other, desktop.workspace.Repository.Path)
				if desktop.generation != generation+1 {
					t.Fatal("stale picker return submitted a second repository navigation")
				}
			} else if desktop.generation != generation || desktop.loading {
				t.Fatalf("picker submitted a repository write on %s", transition)
			}
			if transition == "folder" && desktop.assetFolder == nil ||
				transition == "Inspector" && desktop.inspector == nil ||
				transition == "Trash confirmation" && desktop.trashConfirmation == nil ||
				transition == "Rescan" && (!desktop.paletteRescanPending || desktop.paletteRescanCommandID == 0) {
				t.Fatalf("picker interrupted the %s transition", transition)
			}
			if transition == "Inspector" {
				awaitInspectorReady(t, desktop, dispatcher, tester)
			}
			if transition == "cancel" && (desktop.selectedID != 0 || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{selected}) || desktop.errorText != "") {
				t.Fatal("cancel changed selection or reported an error")
			}
			for _, repo := range []string{fixture.path, other} {
				if _, err := os.Stat(filepath.Join(repo, filepath.Base(source))); !os.IsNotExist(err) {
					t.Fatalf("stale picker return wrote into a repository: %v", err)
				}
			}
		})
	}
}

func runPickerMenuAction(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if err := tester.Click("Repository actions"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Import media"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
}
