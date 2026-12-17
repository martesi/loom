package nativeui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestNativeBatchTrashFromDrawerSelectionUndoRedo(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	assertUnrelatedState := seedUnrelatedCanvasEditState(t, fixture.path)
	repo, before, files := readNativeBatchTrashFixture(t, fixture)
	openNativeBatchTrashConfirmation(t, tester, fixture)
	assertNativeBatchTrashFiles(t, repo, files, false)

	clickNativeBatchTrashControl(t, tester, "Move to trash")
	awaitTrashLifecycle(t, d, dispatch, tester, trashAssetsAction)
	assertNativeBatchTrashFiles(t, repo, files, true)
	assertNativeBatchTrashAssets(t, tester, fixture, false)
	assertNativeTrashLayoutCurrent(t, d, fixture.path)
	after := readNativeBatchTrashHistory(t, repo)
	if len(after.entries) != len(before.entries)+1 || after.cursor != before.cursor+1 ||
		after.entries[len(after.entries)-1].kind != "set_trashed_batch" {
		t.Fatalf("confirmed batch should append one Trash command: before=%+v after=%+v", before, after)
	}

	// Canvas's mounted Undo and Redo use the real repository history.
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyZ)
	tester.Frame()
	awaitCanvasEdit(t, d, dispatch, tester, "Undo complete.")
	assertUnrelatedState()
	assertNativeBatchTrashFiles(t, repo, files, false)
	canvasPointerCard(t, tester, fixture, "a.png", false)
	canvasPointerCard(t, tester, fixture, "b.png", false)
	undone := readNativeBatchTrashHistory(t, repo)
	if undone.cursor != before.cursor || !reflect.DeepEqual(undone.entries, after.entries) {
		t.Fatalf("Undo changed the history rather than replaying it: %+v", undone)
	}

	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tester.Frame()
	awaitCanvasEdit(t, d, dispatch, tester, "Redo complete.")
	assertUnrelatedState()
	assertNativeBatchTrashFiles(t, repo, files, true)
	if replayed := readNativeBatchTrashHistory(t, repo); !reflect.DeepEqual(replayed, after) {
		t.Fatalf("Redo did not restore the same committed history: %+v", replayed)
	}
	openCatalogDrawer(t, tester)
	assertNativeBatchTrashAssets(t, tester, fixture, false)
	chooseNativeDrawerTrash(t, tester)
	for _, name := range []string{"a.png", "b.png"} {
		if _, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids[name], name)); !ok {
			t.Fatalf("replayed file %q missing from mounted Trash: %q", name, tester.Texts())
		}
	}
}

func TestNativeBatchTrashFailureKeepsFilesRowsAndHistory(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	repo, before, files := readNativeBatchTrashFixture(t, fixture)
	// Reject the second row update: the real service must roll back its
	// transaction and compensate both filesystem moves.
	if _, err := repo.DB.Exec(fmt.Sprintf(`CREATE TRIGGER reject_second_native_trash
		BEFORE UPDATE OF trashed ON images WHEN OLD.id = %d AND NEW.trashed = 1
		BEGIN SELECT RAISE(ABORT, 'fixture rejected the second Trash row'); END`, fixture.ids["b.png"])); err != nil {
		t.Fatal(err)
	}

	openNativeBatchTrashConfirmation(t, tester, fixture)
	clickNativeBatchTrashControl(t, tester, "Move to trash")
	id := d.assetLifecycleCommandID
	if id == 0 {
		t.Fatal("confirmation did not queue the batch")
	}
	awaitCommand(t, d.owner, id)
	outcome, ok := d.owner.Outcome(id)
	if !ok || outcome.Status != commandFailed || outcome.Err == nil ||
		!strings.Contains(outcome.Err.Error(), "fixture rejected the second Trash row") {
		t.Fatalf("expected the second SQLite update to reject the real batch: outcome=%+v found=%v", outcome, ok)
	}
	for range 4 {
		if d.assetLifecycleCommandID == 0 {
			break
		}
		awaitUpdate(t, dispatch)()
		tester.Frame()
	}
	const failure = "Asset update failed. Check the asset state before trying again."
	if d.assetLifecycleCommandID != 0 || !tester.HasText(failure) {
		t.Fatalf("mounted failure did not reconcile: pending=%d texts=%q", d.assetLifecycleCommandID, tester.Texts())
	}
	assertUnifiedActionFailure(t, d, tester, "Couldn’t update assets", failure)
	assertNativeBatchTrashAssets(t, tester, fixture, true)
	assertNativeBatchTrashFiles(t, repo, files, false)
	assertNativeTrashLayoutCurrent(t, d, fixture.path)
	if after := readNativeBatchTrashHistory(t, repo); !reflect.DeepEqual(after, before) {
		t.Fatalf("failed batch changed history: before=%+v after=%+v", before, after)
	}
}

func clickNativeBatchTrashControl(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	if err := tester.Click(label); err != nil {
		t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
	}
	tester.Frame()
}

func openNativeBatchTrashConfirmation(t *testing.T, tester *ui.Tester, fixture nativeArrangeFixture) {
	t.Helper()
	c := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: c.X + c.W/2, Y: c.Y + c.H/2})
	openCatalogDrawer(t, tester)
	clickNativeBatchTrashControl(t, tester, assetListItemLabel(fixture.ids["a.png"], "a.png"))
	if err := testerClickWith(tester, ui.Cmd, assetListItemLabel(fixture.ids["b.png"], "b.png")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		row, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids[name], name))
		if !ok || row.Checked != (name != "c.png") {
			t.Fatalf("mounted Assets selection for %q: found=%v checked=%v", name, ok, row.Checked)
		}
	}
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Move 2 assets to trash?"); !ok {
		t.Fatalf("missing exact two-item confirmation: %q", tester.Texts())
	}
}

type nativeBatchTrashFile struct {
	id            int64
	source, trash string
	contents      []byte
	selected      bool
}

type nativeBatchTrashEntry struct {
	seq                             int64
	kind, forward, inverse, created string
}

type nativeBatchTrashHistory struct {
	entries []nativeBatchTrashEntry
	cursor  int64
}

func readNativeBatchTrashFixture(t *testing.T, fixture nativeArrangeFixture) (*store.Repo, nativeBatchTrashHistory, []nativeBatchTrashFile) {
	t.Helper()
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	var files []nativeBatchTrashFile
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		file := nativeBatchTrashFile{
			id: fixture.ids[name], source: filepath.Join(repo.Path, name),
			trash:    filepath.Join(repo.Path, ".loom", "trash", name),
			selected: name != "c.png",
		}
		file.contents, err = os.ReadFile(file.source)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	return repo, readNativeBatchTrashHistory(t, repo), files
}

func readNativeBatchTrashHistory(t *testing.T, repo *store.Repo) nativeBatchTrashHistory {
	t.Helper()
	cursor, err := repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := nativeBatchTrashHistory{cursor: cursor}
	rows, err := repo.DB.Query(`SELECT seq, kind, forward, inverse, created_at FROM operation_log ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var entry nativeBatchTrashEntry
		if err := rows.Scan(&entry.seq, &entry.kind, &entry.forward, &entry.inverse, &entry.created); err != nil {
			t.Fatal(err)
		}
		snapshot.entries = append(snapshot.entries, entry)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func assertNativeBatchTrashAssets(t *testing.T, tester *ui.Tester, fixture nativeArrangeFixture, selectedFilesVisible bool) {
	t.Helper()
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		_, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(fixture.ids[name], name))
		if found != (selectedFilesVisible || name == "c.png") {
			t.Fatalf("unexpected Active Assets visibility for %q: found=%v texts=%q", name, found, tester.Texts())
		}
	}
}

func assertNativeBatchTrashFiles(t *testing.T, repo *store.Repo, files []nativeBatchTrashFile, trashed bool) {
	t.Helper()
	for _, file := range files {
		wantTrashed := trashed && file.selected
		present, absent := file.source, file.trash
		if wantTrashed {
			present, absent = absent, present
		}
		row, err := repo.GetImageByID(file.id)
		if err != nil || row.FilePath != present || row.Trashed != wantTrashed {
			t.Fatalf("image %d: path=%q trashed=%v err=%v; want %q trashed=%v",
				file.id, row.FilePath, row.Trashed, err, present, wantTrashed)
		}
		got, err := os.ReadFile(present)
		if err != nil || !bytes.Equal(got, file.contents) {
			t.Fatalf("image %d: file bytes differ at %q: %v", file.id, present, err)
		}
		if _, err := os.Lstat(absent); !os.IsNotExist(err) {
			t.Fatalf("image %d: unexpected file at %q: %v", file.id, absent, err)
		}
	}
}
