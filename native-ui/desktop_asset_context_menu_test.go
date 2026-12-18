package nativeui

import (
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeAssetsDrawerMenuRestoresInvokingRowFocus(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	d, _, tester := openArchivedAssetBrowser(t, path)
	openCatalogDrawer(t, tester)
	tester.Resize(1240, 1000)
	tester.Frame()
	label := func(name string) string { return assetListItemLabel(images[name].ID, name) }

	selected := label("tie-a.png")
	if err := tester.Click(selected); err != nil {
		t.Fatal(err)
	}
	tester.Frame()

	for _, name := range []string{"tie-b.png", "newest.png", "tie-b.png"} {
		if err := tester.Click("Search Assets"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if !tester.Focused("Search Assets") {
			t.Fatal("search field did not get focus")
		}
		if err := tester.RightClick(label(name)); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if _, ok := tester.AccessByRole(ui.RoleMenuItem, "Compress…"); !ok {
			t.Fatal("row context menu did not open")
		}

		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if _, ok := tester.AccessByRole(ui.RoleMenuItem, "Compress…"); ok {
			t.Fatal("Escape did not close the row context menu")
		}
		if !tester.Focused(label(name)) {
			t.Fatalf("Escape did not restore focus to %s", name)
		}
		tester.Type("xyz")
		tester.Frame()
		if search, ok := tester.AccessNamed("Search Assets"); !ok || search.Value != "" {
			t.Fatalf("typing after Escape reached search: %q", search.Value)
		}
		if !slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["tie-a.png"].ID}) {
			t.Fatal("opening and dismissing the context menu changed selection")
		}
	}

	if err := tester.Click("Search Assets"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.RightClick(label("tie-a.png")); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyTab)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleMenuItem, "Compress…"); ok {
		t.Fatal("Tab did not close the row context menu")
	}
	if tester.Focused(label("tie-a.png")) {
		t.Fatal("Tab did not advance focus from the invoking row")
	}
}

func TestNativeAssetRowMenuEnterChoosesFirstAction(t *testing.T) {
	for _, surface := range []struct {
		name   string
		drawer bool
	}{
		{name: "Assets page"},
		{name: "Canvas drawer", drawer: true},
	} {
		t.Run(surface.name, func(t *testing.T) {
			path, images := seedAssetSortAssets(t)
			d, _, tester := openArchivedAssetBrowser(t, path)
			if surface.drawer {
				openCatalogDrawer(t, tester)
			} else {
				d.changePage(assetsPage)
			}
			tester.Resize(1240, 900)
			tester.Frame()
			if !surface.drawer {
				if err := tester.Click("Asset list view"); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			const name = "tie-a.png"
			id := images[name].ID
			if err := tester.RightClick(assetListItemLabel(id, name)); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			first := "Preview"
			if !tester.Focused(first) {
				t.Fatalf("the first action %q did not get focus", first)
			}

			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if d.lightbox == nil || d.lightbox.position.id != id {
				t.Fatal("Enter did not preview the clicked row")
			}
			if _, ok := tester.AccessByRole(ui.RoleMenuItem, first); ok {
				t.Fatal("choosing the first action did not close the menu")
			}
		})
	}
}

func TestNativeAssetRowMenuUsesExplicitTargetsWithoutMovingSelection(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	d, dispatcher, tester := openArchivedAssetBrowser(t, path)
	openCatalogDrawer(t, tester)
	tester.Resize(float32(1240), float32(1000))
	tester.Frame()
	clipboard := &fixtureFileClipboard{}
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = t.TempDir()
	})
	label := func(name string) string { return assetListItemLabel(images[name].ID, name) }
	menu := func(name string) {
		t.Helper()
		if err := tester.RightClick(label(name)); err != nil {
			t.Fatalf("open row menu for %q: %v; texts %q", name, err, tester.Texts())
		}
		tester.Frame()
	}
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatalf("click %q: %v; texts %q", name, err, tester.Texts())
		}
		tester.Frame()
	}
	clickFileCopy := func() {
		t.Helper()
		menu, ok := tester.AccessByRole(ui.RoleGroup, "Copy")
		if !ok || menu.Disabled || !menu.Expandable || menu.Expanded || menu.HasPopup != ui.PopupMenu {
			t.Fatalf("missing closed Copy submenu trigger: %+v", menu)
		}
		primary, ok := tester.AccessByRole(ui.RoleButton, "Copy files")
		if !ok || primary.Disabled {
			t.Fatalf("missing direct Copy files action: %+v", primary)
		}

		sequence := d.clipboardCopySequence
		openCopyPathSubmenu(t, tester)
		if !tester.Focused("Copy as Path") || d.clipboardCopySequence != sequence {
			t.Fatal("opening the alternate triggered file Copy or missed its focus")
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if !tester.Focused("Copy") || tester.HasText("Copy as Path") {
			t.Fatal("closing the alternate did not restore the Copy trigger")
		}

		click("Copy files")
		if d.clipboardCopySequence != sequence+1 || tester.HasText("Copy as Path") {
			t.Fatal("the first-level Copy files action did not invoke file Copy directly")
		}
	}
	assertSelection := func() {
		t.Helper()
		if !slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["tie-a.png"].ID, images["tie-b.png"].ID}) ||
			d.canvasDrawers.assetsAnchor != images["tie-b.png"].ID {
			t.Fatalf("item menu changed the range selection: primary=%d extras=%v anchor=%d",
				d.selectedID, d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor)
		}
	}
	click(label("tie-a.png"))
	b := requirePageButton(t, tester, d, canvasPage, label("tie-b.png")).Bounds
	testerClickAtWith(tester, ui.Cmd, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	tester.Frame()
	assertSelection()

	menu("newest.png")
	for _, name := range []string{revealFileLabel(), "Archive", "Trash selected Assets"} {
		if item, ok := tester.AccessByRole(ui.RoleMenuItem, name); !ok || item.Disabled {
			t.Fatalf("missing row command %q: %#v present=%t", name, item, ok)
		}
	}
	assertSelection()
	clickFileCopy()
	awaitFixtureClipboardWrite(t, dispatcher, tester, clipboard)
	files, err := clipboard.ReadFiles()
	if err != nil || len(files) != 1 || filepath.Base(files[0]) != "newest.png" {
		t.Fatalf("the unselected row's copy targeted the wrong files: %v, %v", files, err)
	}
	assertSelection()

	menu("tie-b.png")
	if _, ok := tester.AccessByRole(ui.RoleMenuItem, revealFileLabel()); ok {
		t.Fatal("a selected batch offered a single-file reveal")
	}
	clickFileCopy()
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.clipboardCopyPending }, nil, "context clipboard batch")
	tester.Frame()
	files, err = clipboard.ReadFiles()
	if err != nil || len(files) != 2 {
		t.Fatalf("the selected row's copy lost the batch: %v, %v", files, err)
	}
	names := []string{filepath.Base(files[0]), filepath.Base(files[1])}
	slices.Sort(names)
	if !slices.Equal(names, []string{"tie-a.png", "tie-b.png"}) {
		t.Fatalf("selected-row copy files = %v", names)
	}
	assertSelection()

	menu("newest.png")
	click("Trash selected Assets")
	if d.trashConfirmation == nil || !slices.Equal(d.trashConfirmation.request.ids, []int64{images["newest.png"].ID}) {
		t.Fatal("the unselected row's Trash command targeted the ordinary selection")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.trashConfirmation != nil || !tester.Focused(label("newest.png")) {
		t.Fatalf("Trash dismissal did not return focus to the invoking row: focused=%t", tester.Focused(label("newest.png")))
	}
	assertSelection()

	// The same item actions mount in Gallery. Archiving this unselected row
	// refreshes the view but leaves the unrelated selection and anchor intact.
	click("Asset gallery view")
	menu("newest.png")
	click("Archive")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetLifecycleCommandID != 0 }, nil, "row archive")
	tester.Frame()
	assertSelection()
	archived, err := service.ListImagesContext(t.Context(), path, service.LibraryQuery{Status: "archived"})
	if err != nil || len(archived) != 1 || archived[0].ID != images["newest.png"].ID {
		t.Fatalf("archived rows = %v, err = %v", archived, err)
	}
}

func TestNativeAssetRowMenuRevealPreservesOutsideSelection(t *testing.T) {
	fixture, parent := seedAssetFolderRevealFixture(t)
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	openCatalogDrawer(t, tester)
	tester.Resize(float32(1240), float32(1000))
	tester.Frame()
	clickDrawerPaletteControl(t, tester, assetListItemLabel(fixture.ids["b.png"], "b.png"))
	asset := assetListItemLabel(fixture.ids["a.png"], "a.png")
	if err := tester.RightClick(asset); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(fixture.path, parent, "a.png")
	writePNG(t, filepath.Join(fixture.path, parent, "unregistered.png"), color.RGBA{R: 120, A: 255})
	api := &service.ImageService{}
	before, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	handoff := ""
	if runtime.GOOS == "linux" {
		bin := t.TempDir()
		handoff = filepath.Join(bin, "handoff")
		t.Setenv("LOOM_REVEAL_TEST", handoff)
		t.Setenv("PATH", bin)
		if err := os.WriteFile(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\nprintf '%s' \"$1\" > \"$LOOM_REVEAL_TEST\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	} else if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	clickDrawerPaletteControl(t, tester, revealFileLabel())
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolderReveal != nil }, tester.Frame, "reveal unselected row")
	if !tester.Focused(asset) || d.assetFolder != nil ||
		!slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["b.png"]}) || d.canvasDrawers.assetsAnchor != fixture.ids["b.png"] {
		t.Fatal("file-manager reveal changed the drawer or its selection")
	}
	if runtime.GOOS == "linux" {
		if got, err := os.ReadFile(handoff); err != nil || string(got) != filepath.Dir(original) {
			t.Fatalf("file-manager handoff = %q, err=%v; want %q", got, err, filepath.Dir(original))
		}
	} else if notice := d.revealNotice.Peek(); !notice.visible() {
		t.Fatal("missing original did not surface a reveal failure")
	}
	rows, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "all"})
	if err != nil || len(rows) != len(fixture.ids) {
		t.Fatalf("reveal changed the catalog: %d rows, err=%v", len(rows), err)
	}
	after, err := api.GetLayoutSnapshot(fixture.path)
	if err != nil || !reflect.DeepEqual(before, after) || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatalf("reveal changed layout or history: %v", err)
	}
}

func TestNativeAssetRowMenuRestoresOneVerifiedTrashRow(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	d, dispatcher, tester := openArchivedAssetBrowser(t, path)
	openCatalogDrawer(t, tester)
	tester.Resize(float32(1240), float32(1000))
	tester.Frame()
	image := images["newest.png"]
	label := assetListItemLabel(image.ID, "newest.png")
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatalf("click %q: %v; texts %q", name, err, tester.Texts())
		}
		tester.Frame()
	}
	openMenu := func() {
		t.Helper()
		if err := tester.RightClick(label); err != nil {
			t.Fatalf("open %q context menu: %v; texts %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	openMenu()
	click("Trash selected Assets")
	click("Move to trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, trashAssetsAction)
	api := &service.ImageService{}
	trashed, err := api.GetImage(path, image.ID)
	if err != nil || trashed == nil || !trashed.Trashed || trashed.FilePath == image.FilePath {
		t.Fatalf("Trash did not move the exact file: %+v, %v", trashed, err)
	}
	chooseNativeDrawerTrash(t, tester)
	openMenu()
	if _, ok := tester.AccessByRole(ui.RoleMenuItem, "Trash selected Assets"); ok {
		t.Fatal("an already-trashed row offered Trash")
	}
	click("Restore from trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, restoreAssetsAction)
	restored, err := api.GetImage(path, image.ID)
	if err != nil || restored == nil || restored.Trashed || restored.FilePath != image.FilePath {
		t.Fatalf("Restore did not recover the original identity and path: %+v, %v", restored, err)
	}
	if _, err := os.Stat(image.FilePath); err != nil {
		t.Fatalf("restored original is unavailable: %v", err)
	}
	if _, err := os.Stat(trashed.FilePath); !os.IsNotExist(err) {
		t.Fatalf("Restore left the trashed copy behind: %v", err)
	}
}
