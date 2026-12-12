package nativeui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestTagFilterLifecycleResetsOnSuccessAndRetainsFailedSwitch(t *testing.T) {
	pathA, imagesA, names, _ := seedTagFilterRepository(t)
	pathB, imagesB, _, _ := seedTagFilterRepository(t)
	if imagesA["tie-a.png"].ID != imagesB["tie-a.png"].ID || imagesA["tie-a.png"].FilePath == imagesB["tie-a.png"].FilePath {
		t.Fatalf("fixture does not provide same-ID distinct-path rows: A=%+v B=%+v", imagesA["tie-a.png"], imagesB["tie-a.png"])
	}
	if _, err := repoapp.New(nil).Open(pathA); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	if err := tester.Click(filepath.Base(pathA)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	aKey := tagFilterKeyForName(t, desktop.tagFilterCatalog, names["Case"])
	staleAction := desktop.tagFilterAction()
	staleAction(aKey)
	if desktop.tagFilterKey != aKey {
		t.Fatal("current repository A tag action did not update the filter")
	}
	desktop.switchRecentRepository(pathB)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if desktop.workspace.Repository.Path != pathB || desktop.tagFilterKey != 0 {
		t.Fatalf("successful replacement did not reset tag selection: path=%q key=%d", desktop.workspace.Repository.Path, desktop.tagFilterKey)
	}
	var rowB *service.LibraryRow
	for i := range desktop.workspace.Assets {
		if desktop.workspace.Assets[i].ID == imagesA["tie-a.png"].ID {
			rowB = &desktop.workspace.Assets[i]
			break
		}
	}
	if rowB == nil || rowB.ID != imagesB["tie-a.png"].ID || rowB.FilePath != imagesB["tie-a.png"].FilePath ||
		rowB.FilePath == imagesA["tie-a.png"].FilePath || filepath.Clean(filepath.Dir(rowB.FilePath)) != filepath.Clean(pathB) {
		t.Fatalf("same-ID row did not come from repository B: A=%+v B=%+v", imagesA["tie-a.png"], rowB)
	}
	staleAction(tagFilterKeyForName(t, desktop.tagFilterCatalog, names["case"]))
	if desktop.tagFilterKey != 0 {
		t.Fatal("stale repository A action changed repository B's tag filter")
	}
	currentKey := tagFilterKeyForName(t, desktop.tagFilterCatalog, names["case"])
	if action := desktop.tagFilterAction(); action != nil {
		action(currentKey)
	}
	badPath := filepath.Join(t.TempDir(), "not-a-repository")
	if err := os.WriteFile(badPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop.switchRecentRepository(badPath)
	awaitDesktopWorkspace(t, desktop, dispatcher)
	if desktop.workspace.Repository.Path != pathB || desktop.tagFilterKey != currentKey {
		t.Fatalf("failed switch changed current tag selection: path=%q key=%d want %d", desktop.workspace.Repository.Path, desktop.tagFilterKey, currentKey)
	}
	desktop.backToRecent()
	for desktop.loading {
		select {
		case update := <-dispatcher.updates:
			update()
		case <-time.After(3 * time.Second):
			t.Fatal("Back did not finish")
		}
	}
	if desktop.tagFilterKey != 0 || len(desktop.tagFilterCatalog.options) != 0 {
		t.Fatalf("Back retained tag catalog/selection: key=%d options=%d", desktop.tagFilterKey, len(desktop.tagFilterCatalog.options))
	}
	staleAction(aKey)
	if desktop.tagFilterKey != 0 {
		t.Fatal("stale action changed tag state after Back")
	}
	desktop.tagFilterKey = currentKey
	desktop.Close()
	if desktop.tagFilterKey != 0 || len(desktop.tagFilterCatalog.options) != 0 {
		t.Fatalf("Close retained tag state: key=%d options=%d", desktop.tagFilterKey, len(desktop.tagFilterCatalog.options))
	}
}

func TestTagFilterActionRejectsChangedPathLoadingAndClosedState(t *testing.T) {
	desktop := NewDesktop(nil)
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: "/repo-a"}, Assets: []service.LibraryRow{{ID: 1, Tags: []string{"Case"}}}}
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(desktop.workspace.Assets)
	action := desktop.tagFilterAction()
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: "/repo-b"}, Assets: []service.LibraryRow{{ID: 1, Tags: []string{"Case"}}}}
	action(1)
	if desktop.tagFilterKey != 0 {
		t.Fatal("action from another repository path changed the tag filter")
	}

	action = desktop.tagFilterAction()
	desktop.loading = true
	action(1)
	desktop.loading = false
	if desktop.tagFilterKey != 0 {
		t.Fatal("tag action changed state while loading")
	}

	action = desktop.tagFilterAction()
	desktop.Close()
	action(1)
	if desktop.tagFilterKey != 0 {
		t.Fatal("tag action changed state after Close")
	}
}
