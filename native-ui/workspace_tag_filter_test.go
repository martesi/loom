package nativeui

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"math"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

const workspaceTagFilterTestWidth, workspaceTagFilterTestHeight = 1200, 800
const neutralPopupTargetLabel = "Test-only outside popup target"

func TestAssetsTagFilterUsesPersistedExactTagsAndComposes(t *testing.T) {
	path, images, names, tagIDs := seedTagFilterRepository(t)
	wantPersistedTagOrder := []persistedTagExpectation{
		{key: "", storage: "text", name: []byte{}},
		{key: names["nul"], storage: "text", name: []byte{0x00, 't', 'a', 'g'}},
		{key: "All tags", storage: "text", name: []byte("All tags")},
		{key: "Case", storage: "text", name: []byte("Case")},
		{key: "Shared", storage: "text", name: []byte("Shared")},
		{key: "case", storage: "text", name: []byte("case")},
		{key: names["decomposed"], storage: "text", name: []byte("e\u0301")},
		{key: names["long"], storage: "text", name: []byte(names["long"])},
		{key: names["same"], storage: "text", name: []byte("same-bytes")},
		{key: "tag-a", storage: "text", name: []byte("tag-a")},
		{key: "tag-b", storage: "text", name: []byte("tag-b")},
		{key: "tag-c", storage: "text", name: []byte("tag-c")},
		{key: "tag-d", storage: "text", name: []byte("tag-d")},
		{key: "tag-e", storage: "text", name: []byte("tag-e")},
		{key: "tag-f", storage: "text", name: []byte("tag-f")},
		{key: names["composed"], storage: "text", name: []byte("é")},
		{key: names["accent"], storage: "text", name: []byte("éclair")},
		{key: names["cjk"], storage: "text", name: []byte("界")},
		{key: names["textFF"], storage: "text", name: []byte{0xff}},
		{key: names["invalid"], storage: "text", name: []byte{0xff, 0x80, 'x'}},
		{key: "blob-one", storage: "blob", name: []byte{0x01}},
		{key: "blob-same", storage: "blob", name: []byte("same-bytes")},
	}
	assertStoredTagOrder(t, path, tagIDs, wantPersistedTagOrder)
	wantServiceTags := [][]byte{
		{0x00, 't', 'a', 'g'}, []byte("Case"), []byte("case"), []byte("e\u0301"),
		[]byte("same-bytes"), []byte("tag-a"), []byte("tag-b"), []byte("tag-c"), []byte("tag-d"), []byte("tag-e"), []byte("tag-f"),
		[]byte("é"), []byte("éclair"), []byte("界"),
		{0xff}, {0xff, 0x80, 'x'}, {0x01}, []byte("same-bytes"),
	}
	loadedRows, err := (&service.LibraryService{}).ListImages(path, service.LibraryQuery{Status: "active"})
	if err != nil {
		t.Fatalf("load real active-asset tag rows: %v", err)
	}
	assertServiceTagBytes(t, loadedRows, images["tie-b.png"].ID, wantServiceTags)
	var inspectorTags []string
	for _, row := range loadedRows {
		if row.ID == images["tie-b.png"].ID {
			inspectorTags = append([]string(nil), row.Tags...)
			break
		}
	}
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
	tester := ui.NewTester(testView, workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatalf("open tagged SQLite repository from Recent: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if len(desktop.workspace.Assets) != 4 || desktop.tagFilterCatalog.totalUnique != uint64(len(names)) {
		t.Fatalf("loaded tag snapshot/catalog = %d assets, %d tags; want 4/%d", len(desktop.workspace.Assets), desktop.tagFilterCatalog.totalUnique, len(names))
	}
	if workspaceTagFilterTestWidth <= 0 || workspaceTagFilterTestHeight <= 0 ||
		math.IsInf(float64(workspaceTagFilterTestWidth), 0) || math.IsInf(float64(workspaceTagFilterTestHeight), 0) {
		t.Fatalf("invalid headless tester viewport: %dx%d", workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	}
	wantCatalogNames := []string{
		"", names["nul"], names["blobOne"], "All tags", "Case", "Shared", "case",
		names["decomposed"], names["long"], names["same"], "tag-a", "tag-b", "tag-c", "tag-d", "tag-e", "tag-f", names["composed"],
		names["accent"], names["cjk"], names["textFF"], names["invalid"],
	}
	if desktop.tagFilterCatalog.totalUnique != uint64(len(wantCatalogNames)) ||
		desktop.tagFilterCatalog.totalBytes != tagNameBytes(wantCatalogNames) ||
		desktop.tagFilterCatalog.omittedUnique != 0 || desktop.tagFilterCatalog.omittedBytes != 0 ||
		len(desktop.tagFilterCatalog.options) != len(wantCatalogNames) {
		t.Fatalf("merged catalog counts = unique %d, bytes %d, omitted %d/%d bytes, choices %d; want %d names, %d bytes, no omissions",
			desktop.tagFilterCatalog.totalUnique, desktop.tagFilterCatalog.totalBytes,
			desktop.tagFilterCatalog.omittedUnique, desktop.tagFilterCatalog.omittedBytes,
			len(desktop.tagFilterCatalog.options), len(wantCatalogNames), tagNameBytes(wantCatalogNames))
	}
	for i, want := range wantCatalogNames {
		if !bytes.Equal([]byte(desktop.tagFilterCatalog.options[i].name), []byte(want)) {
			t.Fatalf("merged catalog option %d bytes = % x, want % x", i, []byte(desktop.tagFilterCatalog.options[i].name), []byte(want))
		}
	}
	var sameAssetTags []string
	for _, asset := range desktop.workspace.Assets {
		if asset.ID == images["tie-b.png"].ID {
			sameAssetTags = asset.Tags
			break
		}
	}
	wantSameAssetTags := []string{
		names["nul"], "Case", "case", names["decomposed"], "same-bytes",
		"tag-a", "tag-b", "tag-c", "tag-d", "tag-e", "tag-f", names["composed"],
		names["accent"], names["cjk"], names["textFF"], names["invalid"], names["blobOne"], "same-bytes",
	}
	if len(sameAssetTags) != len(wantSameAssetTags) {
		t.Fatalf("synthetic asset tag count = %d, want %d: %#v", len(sameAssetTags), len(wantSameAssetTags), sameAssetTags)
	}
	for i, want := range wantSameAssetTags {
		if !bytes.Equal([]byte(sameAssetTags[i]), []byte(want)) {
			t.Fatalf("synthetic asset tag %d bytes = % x, want % x", i, []byte(sameAssetTags[i]), []byte(want))
		}
	}
	assertServiceTagBytes(t, desktop.workspace.Assets, images["tie-b.png"].ID, wantServiceTags)
	if joinTags(inspectorTags) != joinTags(sameAssetTags) {
		t.Fatal("building the tag catalog changed the inspector's tag order")
	}
	var paletteBeforeReport, paletteAfterReport paletteRenderReport
	paletteBefore := boundedPaletteTags(inspectorTags, &paletteBeforeReport)
	paletteAfter := boundedPaletteTags(sameAssetTags, &paletteAfterReport)
	if len(inspectorTags) <= commandPaletteMaxTags || paletteBefore != paletteAfter ||
		!paletteBeforeReport.DetailsTruncated || !paletteAfterReport.DetailsTruncated {
		t.Fatalf("catalog build changed >%d-tag palette order: before=%q after=%q reports=%+v/%+v",
			commandPaletteMaxTags, paletteBefore, paletteAfter, paletteBeforeReport, paletteAfterReport)
	}
	if desktop.tagFilterCatalog.omittedUnique != 0 || !tester.HasText("4 shown of 4 active") ||
		!tester.HasText("Tag options come from loaded active assets") {
		t.Fatalf("complete tag snapshot notice/count missing: %q", tester.Texts())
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
	tieALabel := fmt.Sprintf("%s · %d", filepath.Base(tieA.FilePath), tieA.ID)
	if err := tester.Click(tieALabel); err != nil {
		t.Fatalf("select asset with seeded cached preview: %v", err)
	}
	previewKind := previewViewReady
	if runtime.GOOS != "linux" {
		previewKind = previewViewUnsupported
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewKind)
	if desktop.selectedID != tieA.ID || desktop.previewStatus.Kind != previewKind || desktop.previewPixels == nil || desktop.previewBitmap == nil {
		t.Fatalf("seeded preview was not active before popup test: selected=%d want=%d status=%+v bitmap=%t pixels=%t",
			desktop.selectedID, tieA.ID, desktop.previewStatus, desktop.previewBitmap != nil, desktop.previewPixels != nil)
	}
	if runtime.GOOS == "linux" && (!hasExpectedPreviewBitmap(desktop.previewPixels) || !hasExpectedPreviewPixels(tester.Image())) {
		t.Fatal("seeded cached preview did not produce the expected visible bitmap before popup test")
	}
	previewBitmapBeforeOutsideClick := desktop.previewBitmap
	previewPixelsBeforeOutsideClick := bytes.Clone(desktop.previewPixels.Pix)
	previewDisplayBoundsBeforeOutsideClick, previewDisplayBeforeOutsideClick := snapshotVisiblePreview(t, tester)
	control, ok := tester.Access("Asset tags")
	if !ok || control.Role != ui.RolePopUpButton || control.HasPopup != ui.PopupListBox || !validTagFilterTestRect(control.Bounds) ||
		control.Value != allAssetTagsLabel || !control.Focusable {
		t.Fatalf("Asset tags select accessibility = %#v, found=%v", control, ok)
	}

	// Exercise the pinned Select's keyboard and dismissal contracts.
	if err := tester.Click("Asset tags"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if control, ok := tester.Access("Asset tags"); !ok || control.Expanded || !tester.Focused("Asset tags") {
		t.Fatalf("Escape did not dismiss tag options: %#v, found=%v", control, ok)
	}
	if err := tester.Click("Asset tags"); err != nil {
		t.Fatal(err)
	}
	popup, ok := tester.AccessByRole(ui.RoleListBox, "")
	control, triggerFound := tester.Access("Asset tags")
	if !triggerFound || !control.Expanded || !validTagFilterTestRect(control.Bounds) || !ok || !validTagFilterTestRect(popup.Bounds) {
		t.Fatalf("tag listbox bounds = %#v, found=%v", popup, ok)
	}
	if !tagFilterTestRectsDisjoint(neutral.Bounds, popup.Bounds) || !tagFilterTestRectsDisjoint(neutral.Bounds, control.Bounds) {
		t.Fatalf("measured neutral button overlaps popup or trigger: target=%#v popup=%#v trigger=%#v", neutral.Bounds, popup.Bounds, control.Bounds)
	}
	keyBeforeOutsideClick := desktop.tagFilterKey
	valueBeforeOutsideClick := control.Value
	selectionBeforeOutsideClick := desktop.selectedID
	pairingBeforeOutsideClick := desktop.pairingFilter
	sortBeforeOutsideClick := desktop.assetSort
	pageBeforeOutsideClick := desktop.page
	repositoryBeforeOutsideClick := desktop.workspace.Repository.Path
	previewIDBeforeOutsideClick := previewRequestID(desktop.preview)
	previewStatusBeforeOutsideClick := desktop.previewStatus
	if tester.WebViewAt(neutralX, neutralY) != nil {
		t.Fatalf("neutral button center (%g,%g) is covered by a web view", neutralX, neutralY)
	}
	tester.ClickAt(neutralX, neutralY)
	tester.Frame()
	control, triggerFound = tester.Access("Asset tags")
	_, popupStillFound := tester.AccessByRole(ui.RoleListBox, "")
	previewDisplayBoundsAfterOutsideClick, previewDisplayAfterOutsideClick := snapshotVisiblePreview(t, tester)
	repositoryAfterOutsideClick := ""
	if desktop.workspace != nil {
		repositoryAfterOutsideClick = desktop.workspace.Repository.Path
	}
	if !triggerFound || control.Expanded || popupStillFound || neutralTargetClicks != 1 ||
		desktop.tagFilterKey != keyBeforeOutsideClick || control.Value != valueBeforeOutsideClick ||
		desktop.selectedID != selectionBeforeOutsideClick || desktop.pairingFilter != pairingBeforeOutsideClick ||
		desktop.assetSort != sortBeforeOutsideClick || desktop.page != pageBeforeOutsideClick ||
		repositoryAfterOutsideClick != repositoryBeforeOutsideClick ||
		previewRequestID(desktop.preview) != previewIDBeforeOutsideClick || desktop.previewStatus != previewStatusBeforeOutsideClick ||
		desktop.previewBitmap != previewBitmapBeforeOutsideClick || !bytes.Equal(desktop.previewPixels.Pix, previewPixelsBeforeOutsideClick) ||
		previewDisplayBoundsAfterOutsideClick != previewDisplayBoundsBeforeOutsideClick ||
		!bytes.Equal(previewDisplayAfterOutsideClick, previewDisplayBeforeOutsideClick) {
		t.Fatalf("outside press changed modal, workspace, or displayed preview: control=%#v found=%v popup=%v neutralClicks=%d key=%d selected=%d pair=%d sort=%d page=%d repo=%q preview=%d/%+v bitmapSame=%t pixelsSame=%t displayBounds=%v/%v displaySame=%t",
			control, triggerFound, popupStillFound, neutralTargetClicks, desktop.tagFilterKey, desktop.selectedID,
			desktop.pairingFilter, desktop.assetSort, desktop.page, repositoryAfterOutsideClick,
			previewRequestID(desktop.preview), desktop.previewStatus, desktop.previewBitmap == previewBitmapBeforeOutsideClick,
			bytes.Equal(desktop.previewPixels.Pix, previewPixelsBeforeOutsideClick),
			previewDisplayBoundsBeforeOutsideClick, previewDisplayBoundsAfterOutsideClick,
			bytes.Equal(previewDisplayAfterOutsideClick, previewDisplayBeforeOutsideClick))
	}

	// The DB stores case-distinct names and the filter compares the exact loaded
	// name, not a display label, case-folded string, SQL query, or tag ID.
	chooseAssetTagWithKeyboard(t, tester, desktop.tagFilterCatalog, names["Case"])
	assertTagRows(t, tester, desktop, images["newest.png"].ID, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["case"])
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names[""])
	assertTagRows(t, tester, desktop, images["tie-a.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["All tags"])
	assertTagRows(t, tester, desktop, images["newest.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["invalid"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["accent"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["cjk"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["nul"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["blobOne"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["textFF"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["same"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["composed"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["decomposed"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["long"])
	assertTagRows(t, tester, desktop, images["oldest.png"].ID)

	// No-op and a changed filter that keeps the selection both leave the current
	// preview request alone. A later excluded selection is cleared normally.
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["Shared"])
	var previewCalls atomic.Int64
	if desktop.preview != nil {
		lookup := desktop.preview.lookup
		desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
			previewCalls.Add(1)
			return lookup(ctx, session, request)
		}
	}
	if err := tester.Click(fmt.Sprintf("tie-a.png · %d", images["tie-a.png"].ID)); err != nil {
		t.Fatalf("select a tagged asset: %v", err)
	}
	if runtime.GOOS == "linux" {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	}
	selectedID := desktop.selectedID
	requestID := previewRequestID(desktop.preview)
	calls := previewCalls.Load()
	sharedKey := tagFilterKeyForName(t, desktop.tagFilterCatalog, names["Shared"])
	if action := desktop.tagFilterAction(); action != nil {
		action(sharedKey)
	}
	tester.Frame()
	if desktop.selectedID != selectedID {
		t.Fatal("selecting the current tag changed the selected asset")
	}
	if runtime.GOOS == "linux" &&
		(previewRequestID(desktop.preview) != requestID || previewCalls.Load() != calls) {
		t.Fatal("selecting the current tag requested another preview")
	}
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names[""])
	if desktop.selectedID != selectedID {
		t.Fatal("changing to another matching tag changed selection")
	}
	if runtime.GOOS == "linux" &&
		(previewRequestID(desktop.preview) != requestID || previewCalls.Load() != calls) {
		t.Fatal("changing to another matching tag changed preview identity")
	}
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["Case"])
	if desktop.selectedID != 0 || desktop.previewStatus.Kind != previewViewIdle || previewCalls.Load() != calls {
		t.Fatalf("excluded selection was not cleared: selected=%d preview=%+v", desktop.selectedID, desktop.previewStatus)
	}
	if !tester.HasText("2 shown of 4 active") || !tester.HasText("newest.png") || !tester.HasText("tie-b.png") {
		t.Fatalf("Case filter count/row incorrect: %q", tester.Texts())
	}
	if desktop.previewPixels == nil || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatal("clearing an excluded tag selection did not clear the preview")
	}

	// Shared is attached to Oldest and tie-a. Pairing and chronological sorting
	// remain independent intersections over the same loaded rows.
	chooseAssetTagWithClick(t, tester, desktop.tagFilterCatalog, names["Shared"])
	if !tester.HasText("2 shown of 4 active") {
		t.Fatalf("Shared tag count incorrect: %q", tester.Texts())
	}
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertAssetNamesInOrder(t, tester, "oldest.png", "tie-a.png")
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingPaired || !tester.HasText("2 shown of 4 active") {
		t.Fatalf("tag/pairing composition count incorrect: pairing=%v text=%q", desktop.pairingFilter, tester.Texts())
	}
	assertAssetNamesInOrder(t, tester, "oldest.png", "tie-a.png")
	if err := tester.Click("Asset pairing"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.pairingFilter != pairingUnpaired || !tester.HasText("0 shown of 4 active") ||
		!tester.HasText("No active assets match these filters.") {
		t.Fatalf("empty tag/pairing state incorrect: pairing=%v text=%q", desktop.pairingFilter, tester.Texts())
	}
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

func snapshotVisiblePreview(t *testing.T, tester *ui.Tester) (image.Rectangle, []byte) {
	t.Helper()
	access, ok := tester.AccessByRole(ui.RoleImage, "")
	if !ok || !validTagFilterTestRect(access.Bounds) {
		t.Fatalf("visible preview image geometry = %#v, found=%v", access, ok)
	}
	screenshot := tester.Image()
	visible := image.Rect(
		int(math.Floor(float64(access.Bounds.X))), int(math.Floor(float64(access.Bounds.Y))),
		int(math.Ceil(float64(access.Bounds.X+access.Bounds.W))), int(math.Ceil(float64(access.Bounds.Y+access.Bounds.H))),
	).Intersect(screenshot.Bounds())
	if visible.Empty() {
		t.Fatalf("preview image has no visible screenshot pixels: image=%#v screenshot=%#v", access.Bounds, screenshot.Bounds())
	}
	crop := image.NewRGBA(image.Rect(0, 0, visible.Dx(), visible.Dy()))
	draw.Draw(crop, crop.Bounds(), screenshot, visible.Min, draw.Src)
	return visible, bytes.Clone(crop.Pix)
}
