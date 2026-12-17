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
	tester.Resize(float32(680), float32(800))
	tester.Frame()
	openCatalogDrawer(t, tester)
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
		return requirePageButton(t, tester, d, canvasPage, assetListItemLabel(images[name].ID, name))
	}
	click("Asset gallery view")
	gallery, found := tester.AccessByRole(ui.RoleList, "Asset gallery")
	if !found {
		t.Fatal("the Gallery choice did not mount a browsable grid")
	}
	if _, found := tester.AccessByRole(ui.RoleRegion, "Asset list"); found {
		t.Fatal("the list was still mounted after switching to Gallery")
	}

	d.assetSortAction()(assetsNameAscending)
	tester.Frame()
	a, b := card("newest.png").Bounds, card("oldest.png").Bounds
	if a.Y != b.Y || a.X >= b.X || a.X < gallery.Bounds.X || b.X+b.W > gallery.Bounds.X+gallery.Bounds.W {
		t.Fatalf("first two sorted items do not fit side by side at 680 px: gallery=%+v, cards=%+v %+v", gallery.Bounds, a, b)
	}
	click("Filter assets")
	click("No source")
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if !card("tie-b.png").Focusable {
		t.Fatal("the only missing asset in Gallery is not focusable")
	}
	if _, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(images["newest.png"].ID, "newest.png")); found {
		t.Fatal("Gallery retained a card excluded by the shared availability filter")
	}
	click("Filter assets")
	if err := tester.Focus("Clear filters"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	// Arrow navigation moves focus without changing the user's selection.
	focusGallery := func() {
		t.Helper()
		click("Asset gallery view")
		for range 24 {
			if tester.Focused("Asset gallery") {
				return
			}
			tester.Key(0, ui.KeyTab)
			tester.Frame()
		}
		t.Fatal("Tab could not reach the Gallery")
	}
	focusGallery()
	before := slices.Clone(d.canvasDrawers.assetsSelection)
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyRight)
	tester.Key(0, ui.KeyRight) // The next visual candidate is not in another row at the left.
	tester.Frame()
	if !slices.Equal(d.canvasDrawers.assetsSelection, before) || d.selectedID != 0 {
		t.Fatalf("Gallery arrows changed Assets %v to %v or Canvas %d", before, d.canvasDrawers.assetsSelection, d.selectedID)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.lightbox != nil || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["oldest.png"].ID}) || d.selectedID != 0 {
		t.Fatal("Gallery Enter did not select the focused row without opening Lightbox")
	}
	// Return to the selected card when Tab leaves and re-enters the grid.
	tester.Key(0, ui.KeyLeft)
	tester.Frame()
	tester.Key(0, ui.KeyTab)
	tester.Frame()
	tester.Key(ui.Shift, ui.KeyTab)
	tester.Frame()
	if !tester.Focused("Asset gallery") {
		t.Fatal("Shift+Tab did not return to Gallery")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !card("oldest.png").Checked || card("newest.png").Checked {
		t.Fatal("re-entering Gallery selected the card from its last arrow position")
	}
	for _, write := range tester.OwnedWrites() {
		if strings.Contains(write, "assets_gallery.go:") {
			t.Errorf("Gallery wrote a signal in a read-only scope: %s", write)
		}
	}
	doubleClick := func(name string) {
		t.Helper()
		tester.Advance(time.Second)
		point := card(name).Bounds.Center()
		tester.ClickAt(point)
		tester.Frame()
		tester.ClickCount(point, 2)
		tester.Frame()
	}
	doubleClick("oldest.png")
	if d.lightbox == nil || d.lightbox.position.id != images["oldest.png"].ID ||
		!slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["oldest.png"].ID}) || d.selectedID != 0 {
		t.Fatal("Gallery double-click did not preview the selected row")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	tester.Advance(time.Second)
	if err := testerClickWith(tester, ui.Ctrl, assetListItemLabel(images["newest.png"].ID, "newest.png")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !card("newest.png").Checked || !card("oldest.png").Checked {
		t.Fatal("Gallery did not retain modifier selection")
	}
	focusGallery()
	tester.Key(0, ui.KeyEnd)
	tester.Frame()
	if !card("newest.png").Checked || !card("oldest.png").Checked || card("tie-b.png").Checked {
		t.Fatal("Gallery navigation changed the multi-selection")
	}
	click("Asset list view")
	if !card("newest.png").Checked || !card("oldest.png").Checked {
		t.Fatal("switching to List lost the shared selection")
	}
	doubleClick("newest.png")
	if d.lightbox == nil || d.lightbox.position.id != images["newest.png"].ID ||
		!slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["newest.png"].ID}) || d.selectedID != 0 {
		t.Fatal("List double-click did not preview the selected row")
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
	tester := ui.NewTester(func() {
		c := ui.Current()
		renderAssetGallery(assets[:], slices.Values(indices[:]), 0, actions, c.Theme(), previewPane{})
	}, float32(680), float32(530))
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
	demands := func(id int64) bool {
		return slices.ContainsFunc(demanded, func(key canvasPosterKey) bool {
			return key.id == id && key.gridSide > 0
		})
	}
	first := assets[0].ID
	if len(demanded) < 2 || !demands(first) || demands(assets[assetCount-1].ID) {
		t.Fatalf("gallery demand does not match initial viewport: %v", demanded)
	}
	tester.Scroll(ui.Point{X: gallery.Bounds.X + gallery.Bounds.W/2, Y: gallery.Bounds.Y + gallery.Bounds.H/2}, 0, 680)
	tester.Frame()
	if len(demanded) < 2 || demands(first) {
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
	tester := ui.NewTester(func() {
		c := ui.Current()
		renderAssetGallery(assets, slices.Values([]int{0, 1}), 1, selection, c.Theme(), preview)
	}, float32(680), float32(530))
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

func TestNativeGalleryRowActionsFitAndReceivePointerAtMinimumWindow(t *testing.T) {
	fixture := seedNativeArchiveFixture(t)
	target := fixture.ids["a.png"]
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	tester.Resize(float32(680), float32(480))
	tester.Frame()
	openCatalogDrawer(t, tester)
	click := func(label string) { clickDrawerPaletteControl(t, tester, label) }
	click("Asset gallery view")
	view, found := tester.AccessByRole(ui.RoleGroup, "Asset view")
	if !found || !rectContainedBy(view.Bounds, ui.Rect{W: 680, H: 480}) {
		t.Fatal("Assets List/Grid controls do not fit at minimum window size")
	}
	label := assetListItemLabel(target, "a.png")
	cardPoint := func() (float32, float32) {
		t.Helper()
		card := requirePageButton(t, tester, d, canvasPage, label).Bounds
		gallery, found := tester.AccessByRole(ui.RoleList, "Asset gallery")
		top := max(card.Y, gallery.Bounds.Y)
		bottom := min(card.Y+card.H, gallery.Bounds.Y+gallery.Bounds.H, 480)
		if !found || bottom-top < 12 {
			t.Fatalf("Gallery row has no clickable part: row=%+v gallery=%+v", card, gallery.Bounds)
		}
		return card.X + card.W/2, top + min(16, (bottom-top)/2)
	}
	x, y := cardPoint()
	tester.ClickAt(ui.Point{X: x, Y: y})
	tester.Frame()
	if !slices.Equal(d.canvasDrawers.assetsSelection, []int64{target}) {
		t.Fatal("the visible part of the Gallery row did not receive a pointer click")
	}
	hit := func(role ui.AccessRole, label string) {
		t.Helper()
		tester.Advance(time.Second)
		node, found := tester.AccessByRole(role, label)
		if !found || node.Disabled || node.Bounds.W <= 0 || node.Bounds.H <= 0 ||
			!rectContainedBy(node.Bounds, ui.Rect{W: 680, H: 480}) {
			t.Fatalf("%q does not fit in the minimum window: %+v; %q", label, node, tester.Texts())
		}
		if role == ui.RoleMenuItem {
			for _, other := range tester.AccessAll() {
				if other.Role == role && other.Name != label && rectIntersects(node.Bounds, other.Bounds) {
					t.Fatalf("%q overlaps %q at minimum width: %+v / %+v", label, other.Name, node.Bounds, other.Bounds)
				}
			}
		}
		tester.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
		tester.Frame()
	}
	menu := func() {
		t.Helper()
		tester.Advance(time.Second)
		x, y := cardPoint()
		tester.RightClickAt(ui.Point{X: x, Y: y})
		tester.Frame()
	}
	menu()
	hit(ui.RoleMenuItem, "Preview")
	if d.lightbox == nil || d.lightbox.position.id != target || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{target}) {
		t.Fatal("pointer did not preview the exact Gallery row without changing selection")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.lightbox != nil {
		t.Fatal("Escape did not return to Gallery")
	}
	menu()
	if _, offered := tester.AccessByRole(ui.RoleMenuItem, "Permanently purge selected assets"); offered {
		t.Fatal("permanent delete was offered for an active Gallery row")
	}
	hit(ui.RoleMenuItem, "Trash selected Assets")
	if state := d.trashConfirmation; state == nil || !slices.Equal(state.request.ids, []int64{target}) || d.assetLifecycleCommandID != 0 {
		t.Fatal("pointer did not open confirmation for the exact Gallery row")
	}
	hit(ui.RoleButton, "Move to trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, trashAssetsAction)
	chooseNativeDrawerTrash(t, tester)
	click("Asset gallery view")

	menu()
	hit(ui.RoleMenuItem, "Permanently purge selected assets")
	if state := d.trashConfirmation; state == nil || !slices.Equal(state.request.ids, []int64{target}) || d.assetLifecycleCommandID != 0 {
		t.Fatal("pointer did not open permanent deletion confirmation for the exact Trash row")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.trashConfirmation != nil || len(d.workspace.TrashedAssets) != 1 {
		t.Fatal("dismissing the purge changed the verified Trash row")
	}
	menu()
	hit(ui.RoleMenuItem, "Restore from trash")
	awaitTrashLifecycle(t, d, dispatcher, tester, restoreAssetsAction)
	if len(d.workspace.TrashedAssets) != 0 || d.page != canvasPage {
		t.Fatal("pointer did not restore the fixture asset in the current workspace")
	}
}

func TestNativeGalleryCaptionsAreIndependentAndStayWithinCard(t *testing.T) {
	const filename = "caption-fixture.png"
	const dimensions = "543 × 321"
	const tags = "Sculpture, Ceramic"
	workspace, ids := loadPaletteWorkspace(t, "Gallery captions", []paletteWorkspaceAsset{{name: filename}})
	row := &workspace.Assets[0]
	row.Width, row.Height = 543, 321
	row.Tags = []string{"Sculpture", "Ceramic"}
	d := NewDesktop(nil)
	d.workspace, d.page, d.generation = workspace, assetsPage, 1
	attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, float32(680), float32(480))
	tester.Frame()
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	caption := func(text string, visible bool) {
		t.Helper()
		if text == filename {
			// GridView keeps its accessible filename separate from the painted caption.
			want := 1
			if d.assetGallery && visible {
				want = 2
			}
			got := 0
			for _, label := range tester.Texts() {
				if label == filename {
					got++
				}
			}
			if got != want {
				t.Fatalf("filename labels = %d, want %d: %q", got, want, tester.Texts())
			}
			return
		}
		bounds, found := tester.Find(text)
		if found != visible {
			t.Fatalf("caption %q visible = %t, want %t", text, found, visible)
		}
		if found {
			card := requirePageButton(t, tester, d, assetsPage, assetListItemLabel(ids[filename], filename)).Bounds
			if bounds.W <= 0 || bounds.H <= 0 || bounds.Y < card.Y || bounds.Y+bounds.H > card.Y+card.H {
				t.Fatalf("caption %q clipped outside card: text %+v, card %+v", text, bounds, card)
			}
		}
	}
	click("Asset gallery view")
	click("Browse controls")
	caption(filename, true)
	caption(dimensions, true)
	caption(tags, false)
	click("Gallery card size")
	click("Small")
	click("Card captions")
	click("Show tags")
	for _, label := range []string{filename, dimensions, tags} {
		caption(label, true)
	}
	click("Show filename")
	click("Show dimensions")
	caption(filename, false)
	caption(dimensions, false)
	caption(tags, true)
	click("Asset list view")
	// The filter menu sits above List rows, unlike the separate Gallery rail.
	tester.Resize(float32(680), float32(800))
	caption(filename, true)
	caption(dimensions, true)
	caption(tags, false)
}

func TestGalleryHorizontalNeighborUsesNearestVisualColumn(t *testing.T) {
	for _, test := range []struct {
		count, columns, cursor, step, want int
	}{
		{count: 4, columns: 2, cursor: 1, step: 1, want: 1},
		{count: 4, columns: 2, cursor: 2, step: -1, want: 2},
		{count: 3, columns: 2, cursor: 2, step: 1, want: 1},
		{count: 1, columns: 2, cursor: 0, step: 1, want: 0},
	} {
		if got := galleryHorizontalNeighbor(test.cursor, test.step, test.columns, test.count); got != test.want {
			t.Errorf("neighbors in case %+v: got %d", test, got)
		}
	}
}

func TestGalleryCannotActivateFilteredCursor(t *testing.T) {
	var calls []int64
	row := service.LibraryRow{ID: 42, FileName: "candidate.png"}
	var setVisible func(bool)
	v := ui.NewTester(func() {
		c := ui.Current()
		visible := ui.NewSignal(true)
		setVisible = func(value bool) { visible.Set(value) }
		renderAssetGalleryItems(func() []service.LibraryRow {
			if visible.Get() {
				return []service.LibraryRow{row}
			}
			return nil
		}, row.ID, workspaceActions{
			ClickAssetListRow: func(id int64, _ ui.Modifiers) { calls = append(calls, id) },
		}, c.Theme(), previewPane{}, ui.NewScrollState())
	}, 680, 480)
	v.Key(0, ui.KeyTab)
	if !v.Focused("Asset gallery") {
		t.Fatal("Tab did not focus Gallery")
	}
	v.Key(0, ui.KeyEnter)
	if len(calls) != 1 || calls[0] != row.ID {
		t.Fatalf("initial activation: %v", calls)
	}
	setVisible(false)
	v.Frame()
	for _, key := range []ui.Key{ui.KeyEnter, ui.KeySpace} {
		v.Key(0, key)
	}
	if len(calls) != 1 {
		t.Fatalf("empty Gallery activated stale cursor: %v", calls)
	}
	setVisible(true)
	v.Frame()
	v.Key(0, ui.KeySpace)
	if len(calls) != 2 || calls[1] != row.ID {
		t.Fatalf("activation after restore: %v", calls)
	}
}
