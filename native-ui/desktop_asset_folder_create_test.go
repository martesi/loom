package nativeui

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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
	openCatalogDrawer(t, tester)
	for _, label := range []string{"Folders", "New folder", "Folder path"} {
		if _, available := tester.AccessNamed(label); available {
			t.Fatalf("Assets exposes retired folder controls: %q", label)
		}
	}
	// Exercise resource cleanup directly rather than reenabling the removed UI.
	d.runOnUI(func() { d.changeAssetFolderOnUI("") })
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
