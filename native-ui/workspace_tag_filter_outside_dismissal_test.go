package nativeui

import (
	"bytes"
	"image"
	"image/draw"
	"math"
	"path/filepath"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

const (
	workspaceTagFilterTestWidth  = 1200
	workspaceTagFilterTestHeight = 800
	neutralPopupTargetLabel      = "Test-only outside popup target"
)

// TestAssetsTagFilterOutsidePopupPreservesCachedPreview keeps modal pointer
// routing isolated from the broader catalog and filter journey.
func TestAssetsTagFilterOutsidePopupPreservesCachedPreview(t *testing.T) {
	path, images, _, _ := seedTagFilterRepository(t)
	if cachedPreviewFixtureSupported() {
		seedPreviewCache(t, path, images["tie-a.png"], canvasPosterTier)
	}
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	var neutralTargetClicks int
	testView := func() {
		desktop.View()
		ui.Box().Style(s.Position(s.Absolute), s.Right(12), s.Top(12), s.Width(180), s.Height(40)).Children(func() {
			ui.Button(neutralPopupTargetLabel).OnClick(func() {
				neutralTargetClicks++
			})
		})
	}
	if workspaceTagFilterTestWidth <= 0 || workspaceTagFilterTestHeight <= 0 ||
		math.IsInf(float64(workspaceTagFilterTestWidth), 0) || math.IsInf(float64(workspaceTagFilterTestHeight), 0) {
		t.Fatalf("invalid headless tester viewport: %dx%d", workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	}
	tester := ui.NewTester(testView, float32(workspaceTagFilterTestWidth), float32(workspaceTagFilterTestHeight))
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatalf("open tagged SQLite repository from Recent: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if len(desktop.workspace.Assets) != 4 {
		t.Fatalf("loaded assets = %d, want 4", len(desktop.workspace.Assets))
	}

	neutral, ok := tester.AccessNamed(neutralPopupTargetLabel)
	if !ok || neutral.Role != ui.RoleButton || !neutral.Focusable || !validTagFilterTestRect(neutral.Bounds) {
		t.Fatalf("test-only neutral button geometry = %#v, found=%v", neutral, ok)
	}
	neutralX := neutral.Bounds.X + neutral.Bounds.W/2
	neutralY := neutral.Bounds.Y + neutral.Bounds.H/2
	if neutralX < 0 || neutralY < 0 || neutralX >= workspaceTagFilterTestWidth || neutralY >= workspaceTagFilterTestHeight {
		t.Fatalf("test-only neutral button center (%g,%g) is outside the tester viewport", neutralX, neutralY)
	}
	if err := tester.Click(neutralPopupTargetLabel); err != nil {
		t.Fatalf("verify neutral button is the real pointer target: %v", err)
	}
	tester.Frame()
	if neutralTargetClicks != 1 {
		t.Fatalf("neutral target click count = %d, want 1 before popup test", neutralTargetClicks)
	}

	openCatalogDrawer(t, tester)
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.assetViews.busy }, tester.Frame, "saved view display")
	tester.Frame()
	tieA := images["tie-a.png"]
	label := assetListItemLabel(tieA.ID, filepath.Base(tieA.FilePath))
	clickDrawerPaletteControl(t, tester, label)
	key := canvasPosterKey{id: tieA.ID}
	var poster *ui.Bitmap
	if cachedPreviewFixtureSupported() {
		poster = awaitCatalogPoster(t, desktop, dispatcher, tester, key)
	}
	row, ok := tester.AccessByRole(ui.RoleButton, label)
	if !ok || !row.Checked || desktop.selectedID != 0 || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{tieA.ID}) {
		t.Fatal("fixture did not select the exact drawer row")
	}
	if poster != nil && !canvasPosterHasFixturePixels(tester.Image(), row.Bounds) {
		t.Fatal("selected row did not paint the real cached poster")
	}
	posterBefore := snapshotTagFilterPoster(t, tester, label)

	control, ok := tester.AccessNamed("Filter assets")
	if !ok || !control.Focusable ||
		!validTagFilterTestRect(control.Bounds) || control.Description != "Active assets" {
		t.Fatalf("Floating filters accessibility = %#v, found=%v", control, ok)
	}
	if err := tester.Click("Filter assets"); err != nil {
		t.Fatal(err)
	}
	popup, popupFound := tester.AccessByRole(ui.RoleDialog, "Asset filters")
	control, triggerFound := tester.AccessNamed("Filter assets")
	if !triggerFound || !control.Expanded || !validTagFilterTestRect(control.Bounds) ||
		!popupFound || !validTagFilterTestRect(popup.Bounds) {
		t.Fatalf("tag popup did not open with valid geometry: trigger=%#v found=%v popup=%#v found=%v",
			control, triggerFound, popup, popupFound)
	}
	if !tagFilterTestRectsDisjoint(neutral.Bounds, popup.Bounds) || !tagFilterTestRectsDisjoint(neutral.Bounds, control.Bounds) {
		t.Fatalf("measured neutral button overlaps popup or trigger: target=%#v popup=%#v trigger=%#v",
			neutral.Bounds, popup.Bounds, control.Bounds)
	}
	if tester.WebViewAt(ui.Point{X: neutralX, Y: neutralY}) != nil {
		t.Fatalf("neutral button center (%g,%g) is covered by a web view", neutralX, neutralY)
	}
	keyBefore := desktop.tagFilterKey
	valueBefore := control.Description
	selectionBefore := slices.Clone(desktop.canvasDrawers.assetsSelection)
	pairingBefore := desktop.pairingFilter
	sortBefore := desktop.assetSort
	pageBefore := desktop.page
	repositoryBefore := desktop.workspace.Repository.Path
	posterDemandBefore := slices.Clone(desktop.canvasPosterDemand.drawerKeys)

	// The floating filter popover dismisses without consuming the sibling
	// button click or changing the active preview.
	tester.ClickAt(ui.Point{X: neutralX, Y: neutralY})
	tester.Frame()
	control, triggerFound = tester.AccessNamed("Filter assets")
	_, popupStillFound := tester.AccessByRole(ui.RoleDialog, "Asset filters")
	posterAfter := snapshotTagFilterPoster(t, tester, label)
	repositoryAfter := ""
	if desktop.workspace != nil {
		repositoryAfter = desktop.workspace.Repository.Path
	}
	unchanged := triggerFound && !control.Expanded && !popupStillFound && neutralTargetClicks == 2 &&
		desktop.tagFilterKey == keyBefore && control.Description == valueBefore &&
		slices.Equal(desktop.canvasDrawers.assetsSelection, selectionBefore) && desktop.selectedID == 0 &&
		desktop.pairingFilter == pairingBefore && desktop.assetSort == sortBefore && desktop.page == pageBefore &&
		repositoryAfter == repositoryBefore && desktop.canvasPosterBitmaps[key] == poster &&
		slices.Equal(desktop.canvasPosterDemand.drawerKeys, posterDemandBefore) && bytes.Equal(posterAfter, posterBefore)
	if !unchanged {
		t.Fatalf("outside press changed popup, canvas/drawer selection, or painted asset poster: open=%v clicks=%d selection=%v", popupStillFound, neutralTargetClicks, desktop.canvasDrawers.assetsSelection)
	}
}

func snapshotTagFilterPoster(t *testing.T, tester *ui.Tester, label string) []byte {
	t.Helper()
	row, ok := tester.AccessByRole(ui.RoleButton, label)
	if !ok || row.Bounds.W < 44 || row.Bounds.H < 30 {
		t.Fatalf("selected drawer row has no poster area: %+v", row)
	}
	x, y := int(row.Bounds.X)+14, int(row.Bounds.Y+row.Bounds.H/2)-12
	region := image.Rect(x, y, x+24, y+24)
	screenshot := tester.Image()
	if !region.In(screenshot.Bounds()) {
		t.Fatal("poster crop is outside the viewport")
	}
	crop := image.NewRGBA(image.Rect(0, 0, region.Dx(), region.Dy()))
	draw.Draw(crop, crop.Bounds(), screenshot, region.Min, draw.Src)
	return bytes.Clone(crop.Pix)
}

func validTagFilterTestRect(bounds ui.Rect) bool {
	for _, value := range []float32{bounds.X, bounds.Y, bounds.W, bounds.H} {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
	}
	return bounds.W > 0 && bounds.H > 0
}

func tagFilterTestRectsDisjoint(left, right ui.Rect) bool {
	return left.X+left.W <= right.X || right.X+right.W <= left.X ||
		left.Y+left.H <= right.Y || right.Y+right.H <= left.Y
}
