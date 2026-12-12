package nativeui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeFolderDrawerDoesNotOfferNewFolder(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	for _, name := range []string{"Album", filepath.Join("Album", "Child")} {
		if err := os.Mkdir(filepath.Join(fixture.path, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	openCatalogDrawer(t, tester)
	for _, label := range []string{"Folders", "Folder: Album"} {
		clickCreateFolderFixture(t, tester, label)
		awaitCreateFolderParent(t, d, dispatcher, tester)
		if _, found := tester.AccessNamed("New folder"); found {
			t.Fatalf("%s exposes a New folder action absent from Wails", label)
		}
		if d.folderCreate != nil {
			t.Fatal("navigation opened a folder mutation")
		}
	}
	if _, found := tester.AccessByRole(ui.RoleButton, "Folder: Child"); !found {
		t.Fatal("existing child folder is not available")
	}
}

func clickCreateFolderFixture(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	if err := tester.Click(label); err != nil {
		t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
	}
	tester.Frame()
}

func awaitCreateFolderParent(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	for d.assetFolder != nil && d.assetFolder.pending {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	if d.assetFolder == nil || d.assetFolder.failed || d.assetFolder.mount == nil {
		t.Fatalf("folder did not mount with a stable identity: %q", tester.Texts())
	}
}

func TestNativeCreateFolderMountClosesWithDesktop(t *testing.T) {
	d, dispatcher, tester, _ := openCanvasPointerFixture(t)
	clickCreateFolderFixture(t, tester, "Assets")
	clickCreateFolderFixture(t, tester, "Folders")
	awaitCreateFolderParent(t, d, dispatcher, tester)
	mount := d.assetFolder.mount
	d.Close()
	awaitCreateFolderMountClosed(t, mount)
}

func awaitCreateFolderMountClosed(t *testing.T, mount *os.Root) {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	poll := time.NewTicker(time.Millisecond)
	defer poll.Stop()
	for {
		if _, err := mount.Stat("."); errors.Is(err, os.ErrClosed) {
			return
		}
		select {
		case <-timer.C:
			t.Fatal("mounted folder handle remained open")
		case <-poll.C:
		}
	}
}
