package nativeui

import (
	"bytes"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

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
	tester := ui.NewTester(desktop.View, float32(workspaceTagFilterTestWidth), float32(workspaceTagFilterTestHeight))
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatalf("open tagged SQLite repository from Recent: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	openCatalogDrawer(t, tester)
	if len(desktop.workspace.Assets) != 4 || desktop.tagFilterCatalog.totalUnique != uint64(len(names)) {
		t.Fatalf("loaded tag snapshot/catalog = %d assets, %d tags; want 4/%d", len(desktop.workspace.Assets), desktop.tagFilterCatalog.totalUnique, len(names))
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
	if desktop.tagFilterCatalog.omittedUnique != 0 || !tester.HasText("4 assets") {
		t.Fatalf("complete tag snapshot notice/count missing: %q", tester.Texts())
	}
	control, ok := tester.AccessNamed("Filter assets")
	if !ok || !validTagFilterTestRect(control.Bounds) || !control.Focusable || control.Expanded {
		t.Fatalf("floating filters accessibility = %#v, found=%v", control, ok)
	}
	openCatalogFilters(t, tester)
	if err := tester.Focus(names["Case"]); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if control, ok := tester.AccessNamed("Filter assets"); !ok || control.Expanded || !tester.Focused("Filter assets") {
		t.Fatalf("Escape did not dismiss filters and restore trigger focus: %#v, found=%v", control, ok)
	}
	assertTagRows(t, tester, desktop, images["newest.png"].ID, images["tie-b.png"].ID)
	chooseFloatingFilterChip(t, tester, "Tags", names["Case"])

	// A key is the exact loaded byte string even when its descriptive label
	// contains replacement text, normalization lookalikes or escaped controls.
	chooseTag := func(name string) {
		t.Helper()
		key := tagFilterKeyForName(t, desktop.currentAssetTagCatalog(), name)
		desktop.tagFilterAction()(key)
		tester.Frame()
		if desktop.currentAssetTagKey() != key {
			t.Fatalf("exact selection %q resolved to %d, want %d", name, desktop.currentAssetTagKey(), key)
		}
	}

	// The DB stores case-distinct names and the filter compares the exact loaded
	// name, not a display label, case-folded string, SQL query, or tag ID.
	chooseTag(names["Case"])
	assertTagRows(t, tester, desktop, images["newest.png"].ID, images["tie-b.png"].ID)
	chooseTag(names["case"])
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-b.png"].ID)
	chooseTag(names[""])
	assertTagRows(t, tester, desktop, images["tie-a.png"].ID)
	chooseTag(names["All tags"])
	assertTagRows(t, tester, desktop, images["newest.png"].ID)
	chooseTag(names["invalid"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseTag(names["accent"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseTag(names["cjk"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseTag(names["nul"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseTag(names["blobOne"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseTag(names["textFF"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseTag(names["same"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseTag(names["composed"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseTag(names["decomposed"])
	assertTagRows(t, tester, desktop, images["tie-b.png"].ID)
	chooseTag(names["long"])
	assertTagRows(t, tester, desktop, images["oldest.png"].ID)

	// A no-op or another matching filter keeps exact drawer selection; an
	// excluding filter prunes it without selecting the underlying Canvas.
	chooseTag(names["Shared"])
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-a.png"].ID)
	selected := images["tie-a.png"].ID
	clickDrawerPaletteControl(t, tester, assetListItemLabel(selected, "tie-a.png"))
	sharedKey := tagFilterKeyForName(t, desktop.tagFilterCatalog, names["Shared"])
	desktop.tagFilterAction()(sharedKey)
	tester.Frame()
	if !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{selected}) || desktop.selectedID != 0 {
		t.Fatal("selecting the current tag changed the active row or Canvas")
	}
	chooseTag(names[""])
	assertTagRows(t, tester, desktop, images["tie-a.png"].ID)
	if !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{selected}) || desktop.selectedID != 0 {
		t.Fatal("another matching tag changed the active row or Canvas")
	}
	chooseTag(names["Case"])
	assertTagRows(t, tester, desktop, images["newest.png"].ID, images["tie-b.png"].ID)
	if len(desktop.canvasDrawers.assetsSelection) != 0 || desktop.selectedID != 0 {
		t.Fatal("excluded row retained selection or changed Canvas")
	}

	// Shared is attached to Oldest and tie-a. Pairing and chronological sorting
	// remain independent intersections over the same loaded rows.
	chooseTag(names["Shared"])
	assertTagRows(t, tester, desktop, images["oldest.png"].ID, images["tie-a.png"].ID)
	if !tester.HasText("2 assets") {
		t.Fatalf("Shared tag count incorrect: %q", tester.Texts())
	}
	desktop.assetSortAction()(assetsOldestFirst)
	tester.Frame()
	assertCatalogRowsInOrder(t, tester, "oldest.png", "tie-a.png")
	choosePairingFilter(t, tester, pairingPaired)
	if desktop.pairingFilter != pairingPaired || !tester.HasText("2 assets") {
		t.Fatalf("tag/pairing composition count incorrect: pairing=%v text=%q", desktop.pairingFilter, tester.Texts())
	}
	assertCatalogRowsInOrder(t, tester, "oldest.png", "tie-a.png")
	choosePairingFilter(t, tester, pairingUnpaired)
	if desktop.pairingFilter != pairingUnpaired || !tester.HasText("0 assets") ||
		!tester.HasText("No active assets match these filters.") {
		t.Fatalf("empty tag/pairing state incorrect: pairing=%v text=%q", desktop.pairingFilter, tester.Texts())
	}
}
