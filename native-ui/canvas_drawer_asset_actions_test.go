package nativeui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeCanvasDrawerRowActionsUseExplicitScopeAndConfirmTrash(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	tester.Frame()
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	click("Pin Assets drawer")
	b, cID := fixture.ids["b.png"], fixture.ids["a.png"]
	click(assetListItemLabel(b, "b.png"))
	target := assetListItemLabel(cID, "a.png")
	api := &service.ImageService{}
	for _, key := range []ui.Key{ui.KeyDelete, ui.KeyBackspace} {
		want := []int64{b}
		if key == ui.KeyBackspace {
			row := requirePageButton(t, tester, d, canvasPage, target).Bounds
			testerClickAtWith(tester, ui.Ctrl, ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
			tester.Frame()
			want = append(want, cID)
		}
		tester.Key(0, key)
		tester.Frame()
		confirmation := d.trashConfirmation
		if confirmation == nil || !confirmation.request.menuDrawer || confirmation.request.action != trashAssetsAction ||
			!slices.Equal(confirmation.request.ids, want) || d.assetLifecycleCommandID != 0 {
			t.Fatalf("keyboard did not confirm the exact drawer selection %v", want)
		}
		click("Cancel")
		if d.trashConfirmation != nil || d.selectedID != fixture.ids["c.png"] || !slices.Equal(d.canvasDrawers.assetsSelection, want) {
			t.Fatal("canceling keyboard Trash changed Canvas or drawer selection")
		}
		for _, id := range want {
			image, err := api.GetImage(fixture.path, id)
			if err != nil || image == nil || image.Trashed {
				t.Fatalf("canceling keyboard Trash changed image %d: %+v, %v", id, image, err)
			}
		}
	}
	a = canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	tester.Frame()
	canvasPointerCard(t, tester, fixture, "c.png", true)
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatal("unfocused Assets drawer handled Canvas Delete")
	}
	click(assetListItemLabel(b, "b.png"))
	menu := func() {
		t.Helper()
		if err := tester.RightClick(target); err != nil {
			t.Fatalf("open exact drawer row menu: %v; %q", err, tester.Texts())
		}
		tester.Frame()
	}
	assertSelection := func() {
		t.Helper()
		if d.page != canvasPage || d.selectedID != fixture.ids["c.png"] ||
			!slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) {
			t.Fatalf("row action changed Canvas or drawer selection: canvas=%d drawer=%v", d.selectedID, d.canvasDrawers.assetsSelection)
		}
	}
	menu()
	if _, ok := tester.AccessByRole(ui.RoleMenuItem, "Permanently purge selected assets"); ok {
		t.Fatal("permanent purge appeared outside Trash")
	}
	click("Archive")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetLifecycleCommandID != 0 }, nil, "drawer archive")
	tester.Frame()
	image, err := api.GetImage(fixture.path, cID)
	if err != nil || image == nil || !image.Archived {
		t.Fatalf("explicit drawer row was not archived: %+v, %v", image, err)
	}
	assertSelection()
	click("Filters")
	chooseStatus := func(status string) {
		t.Helper()
		click("Asset status")
		click(status)
	}
	chooseStatus("Archived")
	menu()
	click("Unarchive")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetLifecycleCommandID != 0 }, nil, "drawer unarchive")
	tester.Frame()
	chooseStatus("Active")
	menu()
	click("Trash selected Assets")
	if confirm := d.trashConfirmation; confirm == nil || !confirm.request.menuDrawer ||
		!slices.Equal(confirm.request.ids, []int64{cID}) || d.assetLifecycleCommandID != 0 {
		t.Fatal("Trash must wait for confirmation and target the clicked row only")
	}
	image, err = api.GetImage(fixture.path, cID)
	if err != nil || image == nil || image.Trashed {
		t.Fatal("opening confirmation changed the file")
	}
	click("Move to trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, trashAssetsAction)
	if d.selectedID != fixture.ids["c.png"] || d.page != canvasPage {
		t.Fatal("confirmed drawer Trash disturbed an unrelated Canvas selection")
	}
	chooseStatus("Trash")
	menu()
	if item, ok := tester.AccessByRole(ui.RoleMenuItem, "Permanently purge selected assets"); !ok || item.Disabled {
		t.Fatal("verified row in Trash did not offer its guarded purge")
	}
	click("Restore from trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, restoreAssetsAction)
	image, err = api.GetImage(fixture.path, cID)
	if err != nil || image == nil || image.Trashed || image.Archived || d.selectedID != fixture.ids["c.png"] {
		t.Fatalf("drawer restore did not preserve exact target and Canvas selection: %+v, %v", image, err)
	}
}

func TestNativeCanvasDrawerMovesRegisteredRowToVerifiedParentInEdit(t *testing.T) {
	if !service.InspectorMoveSupported() {
		t.Skip("registered folder move is unavailable on this platform")
	}
	fixture, parent := seedAssetFolderRevealFixture(t)
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	selected := fixture.ids["c.png"]
	card := canvasPointerCard(t, tester, fixture, "c.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	click("Pin Assets drawer")
	click("Folders")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder != nil && d.assetFolder.pending }, nil, "drawer root")
	tester.Frame()
	for _, component := range strings.Split(filepath.ToSlash(parent), "/") {
		click("Folder: " + component)
		awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder != nil && d.assetFolder.pending }, nil, "drawer child")
		tester.Frame()
	}
	id := fixture.ids["a.png"]
	if err := tester.RightClick(assetListItemLabel(id, "a.png")); err != nil {
		t.Fatal(err)
	}
	click("Rename…")
	if dialog := d.assetFolderRename; dialog == nil || !dialog.drawer || dialog.target.ID != id {
		t.Fatal("drawer Rename did not use the shared verified folder dialog")
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("renamed.png")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.assetFolderRename == nil || !d.assetFolderRename.running {
		t.Fatal("drawer Rename was not admitted")
	}
	// Cross the drawer breakpoint before publishing the admitted write.
	tester.Resize(float32(680), float32(800))
	tester.Frame()
	if !d.drawerAssetsVisibleOnUI() {
		t.Fatal("the reference narrow drawer disappeared when it was the only open drawer")
	}
	if d.repositoryHistoryReadyOnUI() {
		t.Fatal("repository history can race the admitted rename")
	}
	d.noOwnerWork.Wait()
	for len(dispatcher.updates) > 0 {
		(<-dispatcher.updates)()
	}
	row, err := (&service.ImageService{}).GetImage(fixture.path, id)
	if err != nil || row == nil || row.FileName != "renamed.png" {
		t.Fatalf("admitted Rename did not update the file: %+v, %v", row, err)
	}
	tester.Resize(float32(1440), float32(960))
	tester.Frame()
	source, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, "renamed.png"))
	if !ok || d.assetFolderRename != nil || d.selectedID != selected {
		t.Fatalf("admitted Rename did not refresh the reopened drawer and preserve the Canvas selection: %q", tester.Texts())
	}
	root, ok := tester.AccessByRole(ui.RoleButton, "Repository root")
	if !ok {
		t.Fatal("root folder target missing")
	}
	x, y := root.Bounds.X+root.Bounds.W/2, root.Bounds.Y+root.Bounds.H/2
	tester.Press(ui.Point{X: source.Bounds.X + source.Bounds.W/2, Y: source.Bounds.Y + source.Bounds.H/2}, 0)
	tester.MoveTo(ui.Point{X: x, Y: y})
	tester.Release(ui.Point{X: x, Y: y})
	tester.Frame()
	if !d.assetFolderMovePendingOnUI() {
		t.Fatal("drawer drop did not reach the existing folder worker")
	}
	awaitRepositoryPhase(t, dispatcher, d.assetFolderMovePendingOnUI, nil, "drawer folder move")
	tester.Frame()
	row, err = (&service.ImageService{}).GetImage(fixture.path, id)
	if err != nil || row == nil || row.FilePath != filepath.Join(d.workspace.Repository.Path, "renamed.png") ||
		d.page != canvasPage || d.selectedID != selected || d.assetFolder == nil || d.assetFolder.path != parent {
		t.Fatalf("drawer folder move targeted wrong file or changed Canvas context: %+v, %v", row, err)
	}
}
