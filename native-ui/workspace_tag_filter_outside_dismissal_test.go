package nativeui

import (
	"bytes"
	"image"
	"image/draw"
	"math"
	"path/filepath"
	"testing"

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
	if _, err := repoapp.New(nil).Open(path); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	var neutralTargetClicks int
	testView := func(c *ui.Context) {
		desktop.View(c)
		if desktop.workspace != nil {
			ui.Box(c).Absolute().Right(12).Top(12).Size(180, 40).Children(func() {
				if ui.Button(c, neutralPopupTargetLabel).Clicked() {
					neutralTargetClicks++
				}
			})
		}
	}
	if workspaceTagFilterTestWidth <= 0 || workspaceTagFilterTestHeight <= 0 ||
		math.IsInf(float64(workspaceTagFilterTestWidth), 0) || math.IsInf(float64(workspaceTagFilterTestHeight), 0) {
		t.Fatalf("invalid headless tester viewport: %dx%d", workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	}
	tester := ui.NewTester(testView, workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatalf("open tagged SQLite repository from Recent: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if len(desktop.workspace.Assets) != 4 {
		t.Fatalf("loaded assets = %d, want 4", len(desktop.workspace.Assets))
	}

	neutral, ok := tester.Access(neutralPopupTargetLabel)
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

	tieA := images["tie-a.png"]
	clickAssetListItem(t, tester, desktop, tieA.ID, filepath.Base(tieA.FilePath))
	previewKind := previewViewReady
	if !cachedPreviewFixtureSupported() {
		previewKind = previewViewUnsupported
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewKind)
	if desktop.selectedID != tieA.ID || desktop.previewStatus.Kind != previewKind || desktop.previewPixels == nil || desktop.previewBitmap == nil {
		t.Fatalf("seeded preview was not active before popup test: selected=%d want=%d status=%+v bitmap=%t pixels=%t",
			desktop.selectedID, tieA.ID, desktop.previewStatus, desktop.previewBitmap != nil, desktop.previewPixels != nil)
	}
	if cachedPreviewFixtureSupported() {
		if !hasExpectedPreviewBitmap(desktop.previewPixels) || !hasExpectedPreviewPixels(tester.Image(), desktop.previewPixels) {
			t.Fatal("seeded cached preview did not produce the expected visible bitmap")
		}
	} else if desktop.previewStatus.Text != "Cached previews are unavailable on this platform." {
		t.Fatalf("unsupported-platform preview status = %+v", desktop.previewStatus)
	}
	previewBitmapBefore := desktop.previewBitmap
	previewPixelsBefore := bytes.Clone(desktop.previewPixels.Pix)
	previewRegionBefore := snapshotTagFilterPreviewRegion(t, tester, desktop.previewPixels)

	control, ok := tester.Access("Asset tags")
	if !ok || control.Role != ui.RolePopUpButton || control.HasPopup != ui.PopupListBox ||
		!validTagFilterTestRect(control.Bounds) || control.Value != allAssetTagsLabel {
		t.Fatalf("Asset tags select accessibility = %#v, found=%v", control, ok)
	}
	if err := tester.Click("Asset tags"); err != nil {
		t.Fatal(err)
	}
	popup, popupFound := tester.AccessByRole(ui.RoleListBox, "")
	control, triggerFound := tester.Access("Asset tags")
	if !triggerFound || !control.Expanded || !validTagFilterTestRect(control.Bounds) ||
		!popupFound || !validTagFilterTestRect(popup.Bounds) {
		t.Fatalf("tag popup did not open with valid geometry: trigger=%#v found=%v popup=%#v found=%v",
			control, triggerFound, popup, popupFound)
	}
	if !tagFilterTestRectsDisjoint(neutral.Bounds, popup.Bounds) || !tagFilterTestRectsDisjoint(neutral.Bounds, control.Bounds) {
		t.Fatalf("measured neutral button overlaps popup or trigger: target=%#v popup=%#v trigger=%#v",
			neutral.Bounds, popup.Bounds, control.Bounds)
	}
	if tester.WebViewAt(neutralX, neutralY) != nil {
		t.Fatalf("neutral button center (%g,%g) is covered by a web view", neutralX, neutralY)
	}
	keyBefore := desktop.tagFilterKey
	valueBefore := control.Value
	selectionBefore := desktop.selectedID
	pairingBefore := desktop.pairingFilter
	sortBefore := desktop.assetSort
	pageBefore := desktop.page
	repositoryBefore := desktop.workspace.Repository.Path
	previewRequestBefore := previewRequestID(desktop.preview)
	previewStatusBefore := desktop.previewStatus

	// The modal backdrop must consume this measured outside press. It must not
	// activate the sibling button or change the active preview.
	tester.ClickAt(neutralX, neutralY)
	tester.Frame()
	control, triggerFound = tester.Access("Asset tags")
	_, popupStillFound := tester.AccessByRole(ui.RoleListBox, "")
	previewRegionAfter := snapshotTagFilterPreviewRegion(t, tester, desktop.previewPixels)
	repositoryAfter := ""
	if desktop.workspace != nil {
		repositoryAfter = desktop.workspace.Repository.Path
	}
	unchanged := triggerFound && !control.Expanded && !popupStillFound && neutralTargetClicks == 1 &&
		desktop.tagFilterKey == keyBefore && control.Value == valueBefore &&
		desktop.selectedID == selectionBefore && desktop.pairingFilter == pairingBefore &&
		desktop.assetSort == sortBefore && desktop.page == pageBefore && repositoryAfter == repositoryBefore &&
		previewRequestID(desktop.preview) == previewRequestBefore && desktop.previewStatus == previewStatusBefore &&
		desktop.previewBitmap == previewBitmapBefore && desktop.previewPixels != nil && bytes.Equal(desktop.previewPixels.Pix, previewPixelsBefore) &&
		bytes.Equal(previewRegionAfter, previewRegionBefore)
	if !unchanged {
		previewPixelsSame := desktop.previewPixels != nil && bytes.Equal(desktop.previewPixels.Pix, previewPixelsBefore)
		t.Fatalf("outside press changed popup, workspace, or preview: trigger=%#v found=%v popup=%v neutralClicks=%d key=%d selected=%d pair=%d sort=%d page=%d repo=%q preview=%d/%+v bitmapSame=%t pixelsSame=%t displaySame=%t",
			control, triggerFound, popupStillFound, neutralTargetClicks, desktop.tagFilterKey, desktop.selectedID,
			desktop.pairingFilter, desktop.assetSort, desktop.page, repositoryAfter,
			previewRequestID(desktop.preview), desktop.previewStatus, desktop.previewBitmap == previewBitmapBefore,
			previewPixelsSame, bytes.Equal(previewRegionAfter, previewRegionBefore))
	}
	if cachedPreviewFixtureSupported() && !hasExpectedPreviewPixels(tester.Image(), desktop.previewPixels) {
		t.Fatal("outside popup dismissal changed the visible cached-preview colors")
	}
}

// Capture the fixture's rendered bounds and a one-pixel margin around its edges.
func snapshotTagFilterPreviewRegion(t *testing.T, tester *ui.Tester, bitmap *image.RGBA) []byte {
	t.Helper()
	screenshot := tester.Image()
	var region image.Rectangle
	if cachedPreviewFixtureSupported() {
		geometry, ok := locatePreviewScreenshotGeometry(screenshot, bitmap)
		if !ok {
			t.Fatal("could not locate the rendered preview fixture for the popup-preservation snapshot")
		}
		region = geometry.content.Inset(-1)
	} else {
		// Unsupported platforms clear the bitmap, so preserve the card and status text.
		pane, ok := locatePreviewPane(screenshot)
		if !ok {
			t.Fatal("could not locate the unsupported preview pane for the popup-preservation snapshot")
		}
		region = pane
	}
	region = region.Intersect(screenshot.Bounds())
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
