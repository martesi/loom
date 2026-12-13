package nativeui

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeAssetsPurgeConfirmsExactTrashAndRejectsRestoredSelection(t *testing.T) {
	fixture := seedNativeArchiveFixture(t)
	path := fixture.path
	target, survivor := fixture.ids["a.png"], fixture.ids["b.png"]
	api := &service.ImageService{}
	if err := api.TrashImages(path, []int64{target, survivor}); err != nil {
		t.Fatal(err)
	}
	desktop, dispatch, tester := openArchivedAssetBrowser(t, path)
	trash := filepath.Join(path, ".loom", "trash")
	targetTrash, survivorTrash := filepath.Join(trash, "a.png"), filepath.Join(trash, "b.png")
	unrelatedTrash := filepath.Join(trash, "untouched.bin")
	if err := os.WriteFile(unrelatedTrash, []byte("unrelated"), 0o600); err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	requireFile := func(path string) {
		t.Helper()
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected fixture file %q: %v", path, err)
		}
	}
	openCatalogDrawer(t, tester)
	// The Wails shortcut must not broaden the native Trash-only safety boundary.
	// Use a live asset in a separate fixture so the checks cannot be vacuous.
	live := seedNativeArchiveFixture(t)
	liveDesktop, _, liveTester := openArchivedAssetBrowser(t, live.path)
	openCatalogDrawer(t, liveTester)
	clickDrawerPaletteControl(t, liveTester, assetListItemLabel(live.ids["a.png"], "a.png"))
	for _, key := range []ui.Key{ui.KeyDelete, ui.KeyBackspace} {
		liveTester.Key(ui.Shift, key)
		liveTester.Frame()
	}
	if liveDesktop.trashConfirmation != nil || liveDesktop.assetLifecycleCommandID != 0 ||
		liveDesktop.drawerAssetLifecycleRequestOnUI(purgeAssetsAction) != nil {
		t.Fatal("permanent purge admitted a live drawer row")
	}
	requireFile(filepath.Join(live.path, "a.png"))

	chooseNativeDrawerTrash(t, tester)
	click(assetListItemLabel(target, "a.png"))
	tester.Key(ui.Shift, ui.KeyDelete)
	tester.Frame()
	if _, found := tester.AccessByRole(ui.RoleDialog, "Permanently delete 1 asset?"); !found ||
		!tester.HasText("Selected items leave Trash without waiting for retention. File cleanup can remain pending. You cannot undo this.") {
		t.Fatalf("missing explicit scoped Purge warning: %q", tester.Texts())
	}
	click("Cancel")
	requireFile(targetTrash)
	requireFile(survivorTrash)
	if desktop.assetLifecycleCommandID != 0 || desktop.trashConfirmation != nil {
		t.Fatal("Cancel accepted a permanent deletion")
	}

	openPaletteCommand(t, tester, "permanently purge selected assets")
	// Simulate the same real repository being changed after the warning
	// is visible, without updating this window's old selected-row snapshot.
	if err := api.RestoreImages(path, []int64{target}); err != nil {
		t.Fatal(err)
	}
	click("Permanently delete")
	for desktop.assetLifecycleCommandID != 0 {
		awaitUpdate(t, dispatch)()
		tester.Frame()
	}
	if !tester.HasText("Nothing deleted. Trash changed. Select the assets and confirm again.") || len(desktop.canvasDrawers.assetsSelection) != 0 {
		t.Fatalf("stale confirmation did not report a safe refusal: %q", tester.Texts())
	}
	requireFile(filepath.Join(path, "a.png"))
	requireFile(survivorTrash)

	unrelatedNew := filepath.Join(path, "do-not-discover.jpg")
	if err := os.WriteFile(unrelatedNew, []byte("unregistered"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Match the bounded wait used by read-only catalog connections during WAL recovery.
	dsn := readOnlySQLiteFileURI(filepath.Join(path, ".loom", "db.sqlite")) + "&_pragma=busy_timeout(5000)"
	observer, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	history := func() string {
		t.Helper()
		var history string
		err := observer.QueryRow(`SELECT json_group_array(json_array(seq,kind,forward,inverse))
			FROM (SELECT seq,kind,forward,inverse FROM operation_log ORDER BY seq)`).Scan(&history)
		if err != nil {
			t.Fatal(err)
		}
		return history
	}
	beforeHistory := history()
	click(assetListItemLabel(survivor, "b.png"))
	tester.Key(ui.Shift, ui.KeyBackspace)
	tester.Frame()
	click("Permanently delete")
	awaitTrashLifecycle(t, desktop, dispatch, tester, purgeAssetsAction)
	if !tester.HasText("Trash is empty.") || len(desktop.canvasDrawers.assetsSelection) != 0 {
		t.Fatalf("committed Purge did not remove the selected row: %q", tester.Texts())
	}
	if _, err := os.Stat(survivorTrash); !os.IsNotExist(err) {
		t.Fatalf("purged file still present: %v", err)
	}
	for _, keep := range []string{filepath.Join(path, "a.png"), unrelatedTrash, unrelatedNew} {
		requireFile(keep)
	}
	var remaining int
	if err := observer.QueryRow("SELECT count(*) FROM images").Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("purge removed unrelated or discovered new rows: count=%d, %v", remaining, err)
	}
	if after := history(); after != beforeHistory {
		t.Fatalf("purge rewrote the operation log: before=%q after=%q", beforeHistory, after)
	}
	assertNativeTrashLayoutCurrent(t, desktop, path)
}

func TestNativeCommittedPurgeCleanupWaitsForExplicitRetryAfterReopen(t *testing.T) {
	fixture := seedNativeArchiveFixture(t)
	path, id := fixture.path, fixture.ids["a.png"]
	if err := (&service.ImageService{}).TrashImages(path, []int64{id}); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(path, ".loom", "thumbs", fmt.Sprintf("%d-640-0123456789abcdef.webp", id))
	if err := os.Mkdir(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	occupant := filepath.Join(blocked, "untouched")
	if err := os.WriteFile(occupant, []byte("unrelated"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, dispatch, tester := openArchivedAssetBrowser(t, path)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	await := func() {
		t.Helper()
		if d.assetLifecycleCommandID == 0 {
			t.Fatalf("no confirmed owner command: %q", tester.Texts())
		}
		for d.assetLifecycleCommandID != 0 {
			awaitUpdate(t, dispatch)()
			tester.Frame()
		}
	}
	chooseNativeDrawerTrash(t, tester)
	click(assetListItemLabel(id, "a.png"))
	rightClickNativeDrawerRow(t, tester, id, "a.png")
	click("Permanently purge selected assets")
	click("Permanently delete")
	await()
	if !tester.HasText("Assets removed from Loom. File cleanup or refresh did not finish.") ||
		!tester.HasText("Trash is empty.") || len(d.workspace.PendingTrashCleanup) != 1 {
		t.Fatalf("mounted Purge did not distinguish committed cleanup failure: %q", tester.Texts())
	}
	if err := os.Remove(occupant); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("regular cached preview"), 0o600); err != nil {
		t.Fatal(err)
	}
	closeDesktopAndWait(t, d)
	d, dispatch, tester = openArchivedAssetBrowser(t, path)
	chooseNativeDrawerTrash(t, tester)
	if _, err := os.Stat(blocked); err != nil || len(d.workspace.PendingTrashCleanup) != 1 {
		t.Fatalf("reopen ran cleanup without authorization: pending=%v error=%v", d.workspace.PendingTrashCleanup, err)
	}
	if _, found := tester.AccessNamed("Retry previous cleanup"); found {
		t.Fatal("the drawer exposed an extra cleanup control absent from Wails")
	}
	// Exercise the retained explicit recovery controller, not a fabricated drawer control.
	d.runOnUI(func() { d.page = assetsPage })
	d.palette.Open = true
	d.requestTrashCleanupOnUI()
	if d.trashConfirmation != nil {
		t.Fatal("retry admitted while the command palette was open")
	}
	d.palette.Open = false
	d.requestTrashCleanupOnUI()
	if d.trashConfirmation == nil {
		t.Fatal("retry did not admit the same mounted Trash scope")
	}
	d.inspector = &inspectorState{}
	if d.trashConfirmationValidOnUI(d.trashConfirmation) {
		t.Fatal("retry kept its authorization after Inspector took the modal scope")
	}
	d.inspector = nil
	d.folderCreate = &assetFolderCreate{}
	if d.trashConfirmationValidOnUI(d.trashConfirmation) {
		t.Fatal("retry kept its authorization after New Folder took the modal scope")
	}
	d.trashConfirmation = nil
	d.requestTrashCleanupOnUI()
	if d.trashConfirmation != nil {
		t.Fatal("retry admitted while New Folder held the modal scope")
	}
	d.folderCreate = nil
	if _, err := os.Stat(blocked); err != nil || d.assetLifecycleCommandID != 0 {
		t.Fatalf("competing modal ran cleanup: command=%d, error=%v", d.assetLifecycleCommandID, err)
	}
	d.runOnUI(d.requestTrashCleanupOnUI)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleDialog, "Finish cleanup for 1 asset?"); !ok {
		t.Fatalf("missing scoped retry confirmation: %q", tester.Texts())
	}
	click("Cancel")
	if _, err := os.Stat(blocked); err != nil || d.assetLifecycleCommandID != 0 {
		t.Fatalf("Cancel ran a cleanup: command=%d, error=%v", d.assetLifecycleCommandID, err)
	}
	d.runOnUI(d.requestTrashCleanupOnUI)
	tester.Frame()
	click("Finish cleanup")
	await()
	if _, err := os.Stat(blocked); !os.IsNotExist(err) || len(d.workspace.PendingTrashCleanup) != 0 {
		t.Fatalf("authorized retry did not complete: pending=%v error=%v", d.workspace.PendingTrashCleanup, err)
	}
}
