package nativeui

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeAssetsGalleryUsesSharedBrowseState(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	if err := os.Remove(images["tie-b.png"].FilePath); err != nil {
		t.Fatal(err)
	}
	d, _, tester := openArchivedAssetBrowser(t, path)
	tester.SetSize(680, 800)
	tester.Frame()
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	card := func(name string) ui.AccessInfo {
		t.Helper()
		return requirePageButton(t, tester, d, assetsPage, assetListItemLabel(images[name].ID, name))
	}
	click("Asset gallery view")
	gallery, found := tester.AccessByRole(ui.RoleList, "Asset gallery")
	if !found {
		t.Fatal("the Gallery choice did not mount a browsable grid")
	}
	if _, found := tester.AccessByRole(ui.RoleRegion, "Asset list"); found {
		t.Fatal("the list was still mounted after switching to Gallery")
	}

	click("Browse controls")
	click("Asset sort")
	click("Name A to Z")
	a, b := card("newest.png").Bounds, card("oldest.png").Bounds
	if a.Y != b.Y || a.X >= b.X || a.X < gallery.Bounds.X || b.X+b.W > gallery.Bounds.X+gallery.Bounds.W {
		t.Fatalf("first two sorted items do not fit side by side at 680 px: gallery=%+v, cards=%+v %+v", gallery.Bounds, a, b)
	}
	click("Source availability")
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !card("tie-b.png").Focusable {
		t.Fatal("the only missing asset in Gallery is not focusable")
	}
	if _, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(images["newest.png"].ID, "newest.png")); found {
		t.Fatal("Gallery retained a card excluded by the shared availability filter")
	}
	click("Clear asset filters")
	click("Browse controls")

	// Tab into the GridView itself and use its keyboard path across cards.
	click("Asset gallery view")
	for step := 0; step < 12; step++ {
		if node, ok := tester.AccessByRole(ui.RoleList, "Asset gallery"); ok && node.Focused {
			break
		}
		tester.Key(0, ui.KeyTab)
		tester.Frame()
	}
	if node, _ := tester.AccessByRole(ui.RoleList, "Asset gallery"); !node.Focused {
		t.Fatal("Tab could not reach the Gallery")
	}
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyRight)
	tester.Frame()
	if d.selectedID != images["oldest.png"].ID {
		t.Fatalf("Gallery keyboard selected %d, want %d", d.selectedID, images["oldest.png"].ID)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.lightbox == nil || d.lightbox.position.id != images["oldest.png"].ID {
		t.Fatal("Gallery keyboard activation did not open the selected image")
	}
	tester.Advance(time.Second)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.lightbox != nil {
		t.Fatal("the first Escape did not dismiss the keyboard-opened Gallery Lightbox")
	}
	tester.Advance(time.Second)
	box := card("oldest.png").Bounds
	for range 2 {
		tester.ClickAt(box.X+box.W/2, box.Y+box.H/2)
	}
	tester.Frame()
	if d.lightbox == nil || d.lightbox.position.id != images["oldest.png"].ID {
		t.Fatal("Gallery double-click did not open the pointed image")
	}
	tester.Key(0, ui.KeyEscape)

	tester.Advance(time.Second)
	if err := tester.ClickWith(ui.Ctrl, assetListItemLabel(images["newest.png"].ID, "newest.png")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !card("newest.png").Checked || !card("oldest.png").Checked {
		t.Fatal("Gallery did not retain modifier selection")
	}
	click("Asset list view")
	if !card("newest.png").Checked || !card("oldest.png").Checked {
		t.Fatal("switching to List lost the shared selection")
	}
	click(assetListItemLabel(images["newest.png"].ID, "newest.png"))
	click("Open image preview")
	if d.lightbox == nil || d.lightbox.position.id != images["newest.png"].ID {
		t.Fatal("List did not open the selected image")
	}
}

func TestAssetsGalleryBoundsPreviewDemandDuringScroll(t *testing.T) {
	const assetCount = 100
	var assets [assetCount]service.LibraryRow
	var indices [assetCount]int
	for i := range assets {
		name := fmt.Sprintf("%03d-%s.png", i, strings.Repeat("long-name-", 20))
		assets[i] = service.LibraryRow{ID: int64(i + 1), FileName: name, FilePath: name}
		indices[i] = i
	}
	var demanded []canvasPosterKey
	actions := workspaceActions{
		SetAssetsPosters: func(keys []canvasPosterKey) {
			if len(keys) > canvasPosterLimit {
				t.Fatalf("gallery requested %d previews, limit %d", len(keys), canvasPosterLimit)
			}
			demanded = slices.Clone(keys)
		},
		AssetsPoster: func(canvasPosterKey) *ui.Bitmap { return nil },
	}
	tester := ui.NewTester(func(c *ui.Context) {
		renderAssetGallery(c, assets[:], slices.Values(indices[:]), 0, actions, c.Theme(), previewPane{})
	}, 680, 530)
	tester.Frame()
	gallery, found := tester.AccessByRole(ui.RoleList, "Asset gallery")
	if !found {
		t.Fatal("missing gallery")
	}
	label := assetListItemLabel(assets[0].ID, assets[0].FileName)
	card, found := tester.AccessByRole(ui.RoleButton, label)
	if !found || card.Bounds.W >= gallery.Bounds.W || card.Bounds.X+card.Bounds.W > gallery.Bounds.X+gallery.Bounds.W {
		t.Fatalf("long filename changed the width of its gallery column: card=%+v gallery=%+v", card.Bounds, gallery.Bounds)
	}
	first := assetPosterKey(assets[0])
	if len(demanded) < 2 || !slices.Contains(demanded, first) || slices.Contains(demanded, assetPosterKey(assets[assetCount-1])) {
		t.Fatalf("gallery demand does not match initial viewport: %v", demanded)
	}
	tester.Scroll(gallery.Bounds.X+gallery.Bounds.W/2, gallery.Bounds.Y+gallery.Bounds.H/2, 0, 680)
	tester.Frame()
	if len(demanded) < 2 || slices.Contains(demanded, first) {
		t.Fatalf("gallery retained the offscreen first thumbnail after scrolling: %v", demanded)
	}
}

func TestAssetsGalleryShowsPrimaryPreviewOnlyForItsOwnCard(t *testing.T) {
	assets := []service.LibraryRow{{ID: 1, FileName: "first.png"}, {ID: 2, FileName: "second.png"}}
	selection := workspaceActions{SelectedAssetIDs: []int64{2}}
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for p := range 4 {
		pixels.SetRGBA(p%2, p/2, color.RGBA{R: 240, A: 255})
	}
	preview := previewPane{Bitmap: ui.NewBitmap(pixels), Status: previewViewState{Kind: previewViewReady}}
	tester := ui.NewTester(func(c *ui.Context) {
		renderAssetGallery(c, assets, slices.Values([]int{0, 1}), 1, selection, c.Theme(), preview)
	}, 680, 530)
	for i, asset := range assets {
		node, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(asset.ID, asset.FileName))
		if !found || !node.Checked {
			t.Fatalf("gallery asset %d is not selected", asset.ID)
		}
		bounds := node.Bounds
		got := tester.Image().RGBAAt(int(bounds.X+bounds.W/2), int(bounds.Y+54))
		if isPrimaryRed := got.R > 210 && got.G == 0 && got.B == 0; isPrimaryRed != (i == 0) {
			t.Fatalf("gallery asset %d painted primary red=%t, pixel=%+v", asset.ID, isPrimaryRed, got)
		}
	}
}

func TestNativeGalleryDetailsActionsFitAndReceivePointerAtMinimumWindow(t *testing.T) {
	fixture := seedNativeArchiveFixture(t)
	target := fixture.ids["a.png"]
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	tester.SetSize(680, 480)
	tester.Frame()
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	hit := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		node := requirePageButton(t, tester, d, assetsPage, label)
		panel, ok := tester.AccessByRole(ui.RoleRegion, "Asset details")
		bounds := node.Bounds
		if !ok || node.Disabled || !rectContainedBy(bounds, panel.Bounds) ||
			!rectContainedBy(bounds, ui.Rect{W: 680, H: 480}) {
			t.Fatalf("%q does not fit the Gallery details: action=%+v panel=%+v", label, node, panel)
		}
		for _, other := range []string{"Edit metadata", "Open image preview", "Move to trash", "Permanently delete…", "Restore from trash"} {
			if other == label {
				continue
			}
			if item, shown := tester.AccessByRole(ui.RoleButton, other); shown && rectIntersects(bounds, item.Bounds) {
				t.Fatalf("%q overlaps %q at minimum width: %+v / %+v", label, other, bounds, item.Bounds)
			}
		}
		tester.ClickAt(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
		tester.Frame()
	}
	click("Asset gallery view")
	click(assetListItemLabel(target, "a.png"))
	hit("Edit metadata")
	if d.inspector == nil || d.lightbox != nil {
		t.Fatal("the pointer hit did not open the Inspector alone")
	}
	tester.Key(0, ui.KeyEscape)
	hit("Open image preview")
	if d.lightbox == nil || d.lightbox.position.id != target || d.inspector != nil {
		t.Fatal("the pointer hit did not open the selected Lightbox image")
	}
	tester.Key(0, ui.KeyEscape)

	hit("Move to trash")
	if d.trashConfirmation == nil {
		t.Fatal("the pointer hit did not request Trash confirmation")
	}
	click("Move to trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, trashAssetsAction)
	click("Browse controls")
	click("Asset status")
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	click("Browse controls")
	click(assetListItemLabel(target, "a.png"))
	hit("Permanently delete…")
	if d.trashConfirmation == nil {
		t.Fatal("the pointer hit did not open permanent deletion confirmation")
	}
	tester.Key(0, ui.KeyEscape)
	hit("Restore from trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, restoreAssetsAction)
	if len(d.workspace.TrashedAssets) != 0 {
		t.Fatal("the pointer hit did not restore the fixture asset")
	}
}
