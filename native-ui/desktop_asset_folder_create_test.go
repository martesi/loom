package nativeui

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestNativeCreateFolderUpdatesOnlyTheMountedParent(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	album := filepath.Join(fixture.path, "Album")
	if err := os.Mkdir(album, 0o755); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(fixture.path, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	selectedFile := filepath.Join(album, "Selected.png")
	if err := os.WriteFile(selectedFile, original, 0o600); err != nil {
		t.Fatal(err)
	}

	clickCreateFolderFixture(t, tester, "Assets")
	clickCreateFolderFixture(t, tester, "Folders")
	awaitCreateFolderParent(t, d, dispatcher, tester)
	clickCreateFolderFixture(t, tester, "Folder: Album")
	awaitCreateFolderParent(t, d, dispatcher, tester)
	if len(d.assetFolder.rows) != 1 {
		t.Fatalf("mounted folder fixture has wrong rows: %+v", d.assetFolder.rows)
	}
	selected := d.assetFolder.rows[0].ID
	clickAssetListItem(t, tester, d, selected, "Selected.png")
	parent := d.assetFolder

	// New media appears only after the mounted folder has loaded, so a
	// folder refresh by rescanning files would register unwanted media.
	unrelated := filepath.Join(album, "Do not register.png")
	if err := os.WriteFile(unrelated, original, 0o600); err != nil {
		t.Fatal(err)
	}
	openCreateFolderFixture(t, tester, "Child")
	clickCreateFolderFixture(t, tester, "Create folder")
	awaitCreateFolderResult(t, d, dispatcher, tester)
	if d.folderCreate != nil || d.assetFolder != parent || d.selectedID != selected ||
		len(parent.rows) != 1 || parent.rows[0].ID != selected {
		t.Fatal("create did not preserve the exact parent, its rows and selection")
	}
	if !tester.Focused("Workspace page") {
		t.Fatal("create did not return keyboard focus to the mounted page")
	}
	child := filepath.Join(album, "Child")
	if info, err := os.Stat(child); err != nil || !info.IsDir() {
		t.Fatalf("new folder does not exist in the mounted parent: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fixture.path, "Child")); !os.IsNotExist(err) {
		t.Fatalf("create used the repository root instead of Album: %v", err)
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	var count int
	if err := repo.DB.QueryRow("SELECT count(*) FROM images WHERE file_path = ?", unrelated).Scan(&count); err != nil || count != 0 {
		t.Fatalf("create triggered unrelated media discovery: %d (%v)", count, err)
	}
	clickCreateFolderFixture(t, tester, "Folder: Child")
	awaitCreateFolderParent(t, d, dispatcher, tester)
	awaitCreateFolderMountClosed(t, parent.mount)
	if d.assetFolder.path != filepath.Join("Album", "Child") || len(d.assetFolder.rows) != 0 {
		t.Fatalf("new empty folder did not open: %+v", d.assetFolder)
	}
	// Revisiting the parent normally lists and discovers its own media.
	// Remove the extra test file before asking for that separate action.
	if err := os.Remove(unrelated); err != nil {
		t.Fatal(err)
	}
	clickCreateFolderFixture(t, tester, "Folder path: Album")
	awaitCreateFolderParent(t, d, dispatcher, tester)
	if _, found := tester.AccessByRole(ui.RoleButton, "Folder: Child"); !found {
		t.Fatal("created child did not persist after reopening its parent")
	}
}

func TestNativeCreateFolderCancelInvalidConflictAndRoot(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	album := filepath.Join(fixture.path, "Album")
	if err := os.Mkdir(album, 0o755); err != nil {
		t.Fatal(err)
	}
	clickCreateFolderFixture(t, tester, "Assets")
	clickCreateFolderFixture(t, tester, "Folders")
	awaitCreateFolderParent(t, d, dispatcher, tester)

	clickAssetListItem(t, tester, d, fixture.ids["a.png"], "a.png")
	openCreateFolderFixture(t, tester, "Canceled")
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.palette.Open || d.trashConfirmation != nil || d.folderCreate == nil {
		t.Fatal("a window shortcut interrupted the folder modal")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.folderCreate != nil {
		t.Fatal("Escape did not dismiss the create folder modal")
	}
	if _, err := os.Stat(filepath.Join(fixture.path, "Canceled")); !os.IsNotExist(err) {
		t.Fatalf("Escape created a folder: %v", err)
	}

	const invalid = "Enter a folder name without a folder path."
	type rejection struct{ name, message string }
	rejected := []rejection{
		{"../Escaped", invalid},
		{"Album", "A file or folder with that name already exists."},
	}
	if runtime.GOOS == "windows" {
		for _, name := range []string{"New.", "New ", "Album.", "Album ", "NUL.txt", "CoN .txt", "COM1", "bad:name", "bad*name"} {
			rejected = append(rejected, rejection{name, invalid})
		}
	}
	for _, tc := range rejected {
		openCreateFolderFixture(t, tester, tc.name)
		clickCreateFolderFixture(t, tester, "Create folder")
		awaitCreateFolderResult(t, d, dispatcher, tester)
		if !tester.HasText(tc.message) || d.folderCreate == nil {
			t.Fatalf("invalid name or conflict %q did not stay in the dialog: %q", tc.name, tester.Texts())
		}
		clickCreateFolderFixture(t, tester, "Cancel")
	}
	if _, err := os.Stat(filepath.Join(fixture.path, "New")); !os.IsNotExist(err) {
		t.Fatalf("an invalid name created a normalized folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(fixture.path), "Escaped")); !os.IsNotExist(err) {
		t.Fatalf("invalid folder name wrote outside the repository: %v", err)
	}

	openCreateFolderFixture(t, tester, "Root child")
	clickCreateFolderFixture(t, tester, "Create folder")
	awaitCreateFolderResult(t, d, dispatcher, tester)
	if _, found := tester.AccessByRole(ui.RoleButton, "Folder: Root child"); !found {
		t.Fatal("new repository-root folder is not visible")
	}
	if info, err := os.Stat(filepath.Join(fixture.path, "Root child")); err != nil || !info.IsDir() {
		t.Fatalf("repository-root folder does not exist: %v", err)
	}
}

func TestNativeCreateFolderRejectsStaleFolderSelectionAndRepository(t *testing.T) {
	for _, change := range []string{"folder", "selection", "repository", "owner"} {
		t.Run(change, func(t *testing.T) {
			d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
			album := filepath.Join(fixture.path, "Album")
			if err := os.Mkdir(album, 0o755); err != nil {
				t.Fatal(err)
			}
			clickCreateFolderFixture(t, tester, "Assets")
			clickCreateFolderFixture(t, tester, "Folders")
			awaitCreateFolderParent(t, d, dispatcher, tester)
			openCreateFolderFixture(t, tester, "Rejected child")
			stale := d.folderCreate
			var other string
			if change == "repository" {
				other, _, _ = seedCachedPreviewRepositoryAt(t, filepath.Join(t.TempDir(), "Other repository"))
				d.openRepository(other)
			}
			d.runOnUI(func() {
				switch change {
				case "folder":
					d.changeAssetFolderOnUI("Album")
				case "selection":
					d.selectAssetOnUI(fixture.ids["a.png"])
				case "owner":
					d.mediaPickerPending = true
				}
				d.submitAssetFolderCreateOnUI(stale)
			})
			if stale.busy {
				t.Fatal("stale confirmation started a disk operation")
			}
			switch change {
			case "folder":
				awaitCreateFolderParent(t, d, dispatcher, tester)
			case "repository":
				awaitDesktopLoad(t, d, dispatcher)
				assertRepositoryPathSameFile(t, other, d.workspace.Repository.Path)
			}
			tester.Frame()
			if d.folderCreate != nil {
				t.Fatal("stale create dialog stayed open")
			}
			for _, parent := range []string{fixture.path, album, other} {
				if parent == "" {
					continue
				}
				if _, err := os.Stat(filepath.Join(parent, "Rejected child")); !os.IsNotExist(err) {
					t.Fatalf("stale confirmation wrote a child: %v", err)
				}
			}
		})
	}
}

func clickCreateFolderFixture(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	if err := tester.Click(label); err != nil {
		t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
	}
	tester.Frame()
}

func openCreateFolderFixture(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	clickCreateFolderFixture(t, tester, "New folder")
	if _, found := tester.AccessByRole(ui.RoleDialog, "New folder"); !found {
		t.Fatal("new folder dialog did not open")
	}
	tester.Type(name)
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

func awaitCreateFolderResult(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	for d.folderCreate != nil && d.folderCreate.busy {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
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
