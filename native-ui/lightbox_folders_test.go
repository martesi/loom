package nativeui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestLightboxFolderNavigationUsesFilenameOrder(t *testing.T) {
	isolateConfigDir(t)
	path := t.TempDir()
	album := filepath.Join(path, "album")
	if err := os.Mkdir(album, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(path, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	const root = "lightbox-alpha.png"
	const delta = "lightbox-delta.png"
	const epsilon = "lightbox-epsilon.png"
	const zeta = "lightbox-zeta.png"
	pixel := color.RGBA{R: 80, A: 255}
	writePNG(t, filepath.Join(path, root), pixel)
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]int64)
	for i, name := range []string{zeta, epsilon, delta} {
		// Register in reverse filename order and give Zeta the newest timestamp.
		writePNG(t, filepath.Join(album, name), pixel)
		listing, err := repo.ListDirectory("album")
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range listing.Files {
			if filepath.Base(file.FilePath) != name {
				continue
			}
			ids[name] = file.ID
			if _, err := repo.DB.Exec("UPDATE images SET created_at = ? WHERE id = ?", fmt.Sprintf("2025-01-0%dT00:00:00Z", 3-i), file.ID); err != nil {
				t.Fatal(err)
			}
		}
		if ids[name] == 0 {
			t.Fatalf("folder did not register %q", name)
		}
	}
	listing, err := repo.ListDirectory("")
	if err != nil || len(listing.Files) != 1 {
		t.Fatalf("root fixture: %+v (%v)", listing, err)
	}
	ids[root] = listing.Files[0].ID
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	// Open the workspace before creating the next file.
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	awaitFolder := func(displayed string) {
		t.Helper()
		timer := time.NewTimer(4 * time.Second)
		defer timer.Stop()
		for !slices.Contains(tester.Texts(), displayed) {
			select {
			case update := <-dispatcher.updates:
				update()
				tester.Frame()
			case <-timer.C:
				t.Fatalf("folder text %q missing: %q", displayed, tester.Texts())
			}
		}
	}
	row := func(name string, want bool) ui.AccessInfo {
		t.Helper()
		got, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(ids[name], name))
		if found != want {
			t.Fatalf("asset %q visible = %t, want %t: %q", name, found, want, tester.Texts())
		}
		return got
	}

	writePNG(t, filepath.Join(path, "empty", "newly-added.png"), pixel)
	click("Folders")
	awaitFolder(root)
	row(root, true)
	row(delta, false)
	click("Folder: album")
	awaitFolder(delta)
	if !(row(zeta, true).Bounds.Y < row(epsilon, true).Bounds.Y && row(epsilon, true).Bounds.Y < row(delta, true).Bounds.Y) {
		t.Fatal("folder list did not use recency independently of carousel order")
	}
	row(root, false)
	if _, found := tester.Access("Asset sort"); found {
		t.Fatal("the All assets sort control remained visible in folder view")
	}

	label := assetListItemLabel(ids[delta], delta)
	click(label)
	if desktop.selectedID != ids[delta] || desktop.lightbox != nil {
		t.Fatal("single click did not select without opening a preview")
	}
	click(label)
	if _, found := tester.AccessByRole(ui.RoleDialog, "Image preview"); !found {
		t.Fatal("folder row double click did not open the preview")
	}
	assertSlide := func(name string) {
		t.Helper()
		if desktop.lightbox == nil || desktop.lightbox.position.id != ids[name] ||
			!slices.Contains(tester.Texts(), name) {
			t.Fatalf("expected slide %q: %q", name, tester.Texts())
		}
	}
	assertSlide(delta)
	click("Image info")
	for _, name := range []string{epsilon, zeta, delta} {
		click("Next image")
		assertSlide(name)
	}
	click("Previous image")
	assertSlide(zeta)
	click("Close preview")
	if _, found := tester.AccessByRole(ui.RoleDialog, "Image preview"); found {
		t.Fatal("Close did not dismiss the folder preview")
	}
	row(zeta, true)
	row(root, false)

	click("Parent folder")
	awaitFolder(root)
	row(root, true)
	click("Folder: empty")
	awaitFolder("newly-added.png")
	click("All assets")
	row(root, true)
	row(delta, true)
	if _, found := tester.Access("Asset sort"); !found {
		t.Fatal("leaving Folders did not restore All assets filters")
	}
}
