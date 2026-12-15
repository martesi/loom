package nativeui

import (
	"bytes"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestFloatingAssets(t *testing.T) {
	isolateConfigDir(t)
	prev := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prev })
	for _, size := range [][2]float32{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			f := seedArchivedAssetsFixture(t, "Atlas")
			d, _, v := openPreviewWindowMedia(t, f.path)
			v.Resize(size[0], size[1])
			v.Frame()
			bounds := func(label string) ui.Rect {
				t.Helper()
				b, ok := v.AccessNamed(label)
				if !ok {
					t.Fatalf("%s not found: %q", label, v.Texts())
				}
				return b.Bounds
			}
			click := func(name string) {
				t.Helper()
				if err := v.Click(name); err != nil {
					t.Fatalf("%s: %v %q", name, err, v.Texts())
				}
				v.Frame()
			}
			key := func(m ui.Modifiers, k ui.Key) { v.Key(m, k); v.Frame() }
			viewport := bounds("Canvas viewport")
			v.MoveTo(ui.Point{X: 38, Y: 26})
			v.Frame()
			if !d.canvasDrawers.floating.peek {
				t.Fatal("no peek")
			}
			v.MoveTo(ui.Point{X: 500, Y: 200})
			v.Advance(240 * time.Millisecond)
			v.Frame()
			if d.canvasDrawers.assetsVisible {
				t.Fatal("peek latched")
			}
			v.MoveTo(ui.Point{X: 38, Y: 26})
			v.Frame()
			v.ClickAt(ui.Point{X: 38, Y: 26})
			v.Frame()
			v.MoveTo(ui.Point{X: 500, Y: 200})
			v.Advance(240 * time.Millisecond)
			v.Frame()
			if !d.canvasDrawers.assetsVisible || d.canvasDrawers.floating.peek {
				t.Fatal("click did not latch")
			}
			v.MoveTo(ui.Point{X: 38, Y: 26})
			v.Frame()
			v.ClickAt(ui.Point{X: 38, Y: 26})
			v.Frame()
			v.Advance(350 * time.Millisecond)
			v.Frame()
			if d.canvasDrawers.assetsVisible || !v.Focused("Assets") {
				t.Fatal("click-close re-peeked or lost focus under stationary pointer")
			}
			v.ClickAt(ui.Point{X: 38, Y: 26})
			v.Frame()
			if !d.canvasDrawers.assetsVisible {
				t.Fatal("click reopen failed")
			}
			click("Filter assets")
			key(0, ui.KeyEscape)
			if !v.Focused("Filter assets") || !d.canvasDrawers.assetsVisible {
				t.Fatal("immediate Filter Escape closed Assets")
			}
			if _, ok := v.AccessNamed("Move Assets"); ok {
				t.Fatal("unpinned Assets advertises a drag handle")
			}
			click("Pin Assets drawer")
			if !d.canvasDrawers.assetsPinned || bounds("Canvas viewport") != viewport {
				t.Fatal("pin or viewport")
			}
			writeScreenshot(t, fmt.Sprintf("after%.0f", size[0]), v.Image())
			id := f.images["active-plain.png"].ID
			dock := bounds("Canvas Actions")
			click(assetListItemLabel(id, "active-plain.png"))
			drawer, gallery := bounds("Pinned Assets"), bounds("Asset gallery")
			bottom := drawer.Y + drawer.H
			count, selected, selectAll := bounds("3 assets"), bounds("1 selected"), bounds("Select all results")
			height := bottom - gallery.Y - gallery.H
			if height < 32 || height > 35 || count.X != drawer.X+12 ||
				selected.X <= count.X+count.W || selectAll.X+selectAll.W != drawer.X+drawer.W-12 ||
				bounds("Canvas Actions") != dock {
				t.Fatalf("selection footer geometry: height=%v count=%v selected=%v link=%v", height, count, selected, selectAll)
			}
			pixels := v.Image()
			left, center, right := int(drawer.X)+2, int(drawer.Center().X), int(drawer.X+drawer.W)-3
			y := int(bottom) - 3
			if footer := pixels.RGBAAt(center, y); pixels.RGBAAt(left, y) == footer || pixels.RGBAAt(right, y) == footer {
				t.Fatal("selection footer paints over rounded corners")
			}
			writeScreenshot(t, fmt.Sprintf("footer-after-%.0f", size[0]), pixels)
			click("Select all results")
			bounds("3 selected")
			if !v.Focused("Select all results") || bounds("3 assets") != count {
				t.Fatal("select all lost focus or moved the asset count")
			}
			click(assetListItemLabel(id, "active-plain.png"))
			bounds("1 selected")
			if err := v.Focus("Asset list view"); err != nil {
				t.Fatal(err)
			}
			key(0, ui.KeyEnter)
			if !v.Focused("Asset list view") {
				t.Fatal("List toggle lost focus")
			}
			if d.assetGallery || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) {
				t.Fatalf("list: %v", d.canvasDrawers.assetsSelection)
			}
			row := assetListItemLabel(id, "active-plain.png")
			item, dots := bounds(row), bounds("Asset actions")
			if item.H != 42 || dots.X+dots.W > item.X+item.W || dots.Y+dots.H > item.Y+item.H {
				t.Fatalf("selected row and menu control: %v %v", item, dots)
			}
			writeScreenshot(t, fmt.Sprintf("stitch-layout-list-%.0f", size[0]), v.Image())
			click("Asset actions")
			if _, ok := v.AccessByRole(ui.RoleMenuItem, "Preview"); !ok {
				t.Fatal("selected row button did not open its context actions")
			}
			key(0, ui.KeyEscape)
			if !v.Focused("Asset actions") || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) {
				t.Fatal("dismissing selected row actions changed focus or selection")
			}
			key(0, ui.KeyEnter)
			if _, ok := v.AccessByRole(ui.RoleMenuItem, "Preview"); !ok {
				t.Fatal("Enter did not reopen the selected row actions")
			}
			key(0, ui.KeyEscape)
			click("Asset gallery view")
			if !d.assetGallery || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) {
				t.Fatal("grid")
			}
			click("Filter assets")
			writeScreenshot(t, fmt.Sprintf("afterFilter%.0f", size[0]), v.Image())
			if b, ok := v.AccessNamed("Filter assets"); !ok || b.Description != "Active assets" {
				t.Fatal("unexpected badge")
			}
			click("Archived")
			if d.assetStatus != assetStatusArchived {
				t.Fatal("status")
			}
			title, active, clear := bounds("Filters"), bounds("1 active"), bounds("Clear filters")
			if gap := active.X - title.X - title.W; gap < 0 || gap > 7 || active.X+active.W >= clear.X {
				t.Fatalf("active count does not sit beside Filters: %v %v %v", title, active, clear)
			}
			writeScreenshot(t, fmt.Sprintf("archiveFilter%.0f", size[0]), v.Image())
			if b, ok := v.AccessNamed("Filter assets"); !ok || b.Description != "Extra filters: 1" {
				t.Fatal("non-default status missing filter count")
			}
			click("Has source")
			click("Shared")
			if got := d.currentVisibleAssetIDsOnUI(); !slices.Equal(got, []int64{f.images["archived-paired.png"].ID}) {
				t.Fatalf("filter result %v", got)
			}
			click("Archived only")
			if got := d.currentVisibleAssetIDsOnUI(); len(got) != 2 {
				t.Fatalf("tag union: %v", got)
			}
			click("Clear filters")
			if d.assetStatus != assetStatusActive || len(d.currentVisibleAssetIDsOnUI()) != 3 {
				t.Fatal("clear")
			}
			bounds("3 assets")
			if _, ok := v.AccessNamed("1 active"); ok {
				t.Fatal("Clear retained the active filter pill")
			}
			click("Close filters")
			if !v.Focused("Filter assets") || !d.canvasDrawers.assetsVisible {
				t.Fatal("explicit filter close did not restore focus")
			}
			h := bounds("Move Assets")
			grip := ui.Point{X: h.X + 7, Y: h.Y + h.H/2}
			v.MoveTo(grip)
			v.Frame()
			if got := v.Cursor(); got != s.CursorGrab {
				t.Fatalf("pinned grip cursor = %v, want grab", got)
			}
			v.PressButton(grip, 0, 1)
			v.Frame()
			if got := v.Cursor(); got != s.CursorGrabbing {
				t.Fatalf("held grip cursor = %v, want grabbing", got)
			}
			far := ui.Point{X: size[0] - 4, Y: size[1] - 4}
			v.MoveTo(far)
			v.ReleaseButton(far, 0)
			v.Frame()
			moved := bounds("Move Assets")
			if moved.X <= h.X || moved.Y <= h.Y || moved.X+250 > size[0] || moved.Y+224 > size[1] || bounds("Canvas viewport") != viewport {
				t.Fatalf("drag: %v -> %v", h, moved)
			}
			click("Unpin Assets drawer")
			if _, ok := v.AccessNamed("Move Assets"); ok {
				t.Fatal("unpin retained the drag handle")
			}
			v.Drag(ui.Point{X: moved.X + 7, Y: moved.Y + moved.H/2}, grip)
			v.Frame()
			click("Pin Assets drawer")
			if got := bounds("Move Assets"); got != moved {
				t.Fatalf("unpinned drag moved Assets: %v -> %v", moved, got)
			}
			key(0, ui.KeyEscape)
			if d.canvasDrawers.assetsVisible || !v.Focused("Assets") {
				t.Fatalf("escape open=%v focus=%v", d.canvasDrawers.assetsVisible, v.Focused("Assets"))
			}
			key(ui.Cmd, ui.KeyB)
			if !d.canvasDrawers.assetsVisible || !v.Focused("Pinned Assets") {
				t.Fatal("keyboard open")
			}
			key(ui.Cmd, ui.KeyB)
			if !d.canvasDrawers.assetsVisible {
				t.Fatal("repeated Ctrl+B closed the panel")
			}
			click("Search Assets")
			v.Type("plain")
			v.Frame()
			if len(d.currentVisibleAssetIDsOnUI()) != 1 {
				t.Fatal("search")
			}
			bounds("1 asset")
			click("Filter assets")
			click("Paired")
			click("Clear filters")
			if d.assetSearch != "plain" || d.pairingFilter != pairingAll {
				t.Fatal("Clear changed the search or left pairing active")
			}
			key(0, ui.KeyEscape)
			click("Search Assets")
			key(0, ui.KeyEscape)
			if d.canvasDrawers.assetsVisible || !v.Focused("Assets") {
				t.Fatal("search Escape")
			}
		})
	}
}

// #270: Archive changes catalog membership, not the file or Trash.
func TestFloatingAssetsArchive(t *testing.T) {
	isolateConfigDir(t)
	prev := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prev })
	f := seedArchivedAssetsFixture(t, "Atlas")
	d, q, v := openPreviewWindowMedia(t, f.path)
	v.Resize(680, 480)
	v.Key(ui.Cmd, ui.KeyB)
	v.Frame()
	asset := f.images["active-plain.png"]
	file := filepath.Join(f.path, "active-plain.png")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.RightClick(assetListItemLabel(asset.ID, "active-plain.png")); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	click := func(name string) {
		t.Helper()
		if err := v.Click(name); err != nil {
			t.Fatalf("%s: %v %q", name, err, v.Texts())
		}
		v.Frame()
	}
	click("Archive")
	id := d.assetLifecycleCommandID
	if id == 0 {
		t.Fatal("Archive not admitted")
	}
	awaitCommand(t, d.owner, id)
	for n := 0; n < 20 && d.assetLifecycleCommandID != 0; n++ {
		awaitUpdate(t, q)()
		v.Frame()
	}
	if got := d.currentVisibleAssetIDsOnUI(); len(got) != 2 || slices.Contains(got, asset.ID) {
		t.Fatalf("active rows: %v", got)
	}
	click("Filter assets")
	click("Archived")
	if !slices.Contains(d.currentVisibleAssetIDsOnUI(), asset.ID) {
		t.Fatal("archived asset missing")
	}
	click("Trash")
	if slices.Contains(d.currentVisibleAssetIDsOnUI(), asset.ID) {
		t.Fatal("unexpected Trash membership")
	}
	click("Clear filters")
	if d.assetStatus != assetStatusActive || len(d.currentVisibleAssetIDsOnUI()) != 2 {
		t.Fatal("Clear included archived row")
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("archive changed source")
	}
}
