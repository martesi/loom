package nativeui

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

const (
	workspaceTagFilterTestWidth  = 1200
	workspaceTagFilterTestHeight = 800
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
	tester := ui.NewTester(desktop.View, workspaceTagFilterTestWidth, workspaceTagFilterTestHeight)
	if err := tester.Click(filepath.Base(path)); err != nil {
		t.Fatalf("open tagged SQLite repository from Recent: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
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
	control, ok := tester.Access("Asset tags")
	if !ok || control.Role != ui.RolePopUpButton || control.HasPopup != ui.PopupListBox ||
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
	if !ok || popup.Bounds.W <= 0 || popup.Bounds.H <= 0 {
		t.Fatalf("tag listbox bounds = %#v, found=%v", popup, ok)
	}
	outsideX, outsideY := neutralOutsidePopupPoint(t, tester, popup.Bounds,
		float32(workspaceTagFilterTestWidth), float32(workspaceTagFilterTestHeight))
	keyBeforeOutsideClick := desktop.tagFilterKey
	selectionBeforeOutsideClick := desktop.selectedID
	tester.ClickAt(outsideX, outsideY)
	tester.Frame()
	if control, ok := tester.Access("Asset tags"); !ok || control.Expanded || !control.Focused ||
		desktop.tagFilterKey != keyBeforeOutsideClick || desktop.selectedID != selectionBeforeOutsideClick {
		t.Fatalf("outside click changed selection/filter, left popup open, or lost focus: %#v, found=%v key=%d selected=%d click=(%g,%g)",
			control, ok, desktop.tagFilterKey, desktop.selectedID, outsideX, outsideY)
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

// neutralOutsidePopupPoint chooses an in-viewport point outside the measured
// listbox and every accessible interactive control. This keeps the dismissal
// check independent of the Select's placement and prevents the click from
// activating another control in the persisted UI journey.
func neutralOutsidePopupPoint(t *testing.T, tester *ui.Tester, popup ui.Rect, width, height float32) (float32, float32) {
	t.Helper()
	interactive := func(role ui.Role) bool {
		switch role {
		case ui.RoleButton, ui.RoleLink, ui.RoleCheckBox, ui.RoleRadio, ui.RoleSwitch,
			ui.RoleSlider, ui.RoleTextField, ui.RolePopUpButton, ui.RoleTab,
			ui.RoleMenuButton, ui.RoleToggleButton, ui.RoleComboBox, ui.RoleDisclosure,
			ui.RoleStepper, ui.RoleColorWell, ui.RoleOption, ui.RoleListItem, ui.RoleRow,
			ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			return true
		default:
			return false
		}
	}
	access := tester.AccessAll()
	for y := float32(4); y < height-4; y += 8 {
		for x := float32(4); x < width-4; x += 8 {
			if pointInRect(x, y, popup) {
				continue
			}
			hitsControl := false
			for _, element := range access {
				if (element.Focusable || interactive(element.Role)) && pointInRect(x, y, element.Bounds) {
					hitsControl = true
					break
				}
			}
			if !hitsControl {
				return x, y
			}
		}
	}
	t.Fatalf("no neutral in-viewport point outside tag listbox %#v; viewport=%gx%g", popup, width, height)
	return 0, 0
}

func pointInRect(x, y float32, bounds ui.Rect) bool {
	return x >= bounds.X && x < bounds.X+bounds.W && y >= bounds.Y && y < bounds.Y+bounds.H
}

func seedTagFilterRepository(t *testing.T) (string, map[string]store.Image, map[string]string, map[string]int64) {
	t.Helper()
	path, images := seedChronologicalAssets(t)
	longName := "long-" + strings.Repeat("界", 100)
	invalidName := string([]byte{0xff, 0x80, 'x'})
	textFFName := string([]byte{0xff})
	nulName := "\x00tag"
	composedName := "é"
	decomposedName := "e\u0301"
	sameBytesName := "same-bytes"
	blobOneName := string([]byte{0x01})
	tags := map[string][]string{
		"All tags":     {"newest.png"},
		"Case":         {"newest.png", "tie-b.png"},
		"case":         {"oldest.png", "tie-b.png"},
		"":             {"tie-a.png"},
		longName:       {"oldest.png"},
		invalidName:    {"tie-b.png"},
		"Shared":       {"oldest.png", "tie-a.png"},
		"éclair":       {"tie-b.png"},
		"界":            {"tie-b.png"},
		textFFName:     {"tie-b.png"},
		nulName:        {"tie-b.png"},
		composedName:   {"tie-b.png"},
		decomposedName: {"tie-b.png"},
		sameBytesName:  {"tie-b.png"},
		"tag-a":        {"tie-b.png"},
		"tag-b":        {"tie-b.png"},
		"tag-c":        {"tie-b.png"},
		"tag-d":        {"tie-b.png"},
		"tag-e":        {"tie-b.png"},
		"tag-f":        {"tie-b.png"},
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	tagIDs := make(map[string]int64, len(tags)+2)
	for name, filenames := range tags {
		tagID, err := repo.FindOrCreateTag(name)
		if err != nil {
			_ = repo.Close()
			t.Fatalf("persist tag %q: %v", name, err)
		}
		for _, filename := range filenames {
			if _, err := repo.AddImageTag(images[filename].ID, tagID); err != nil {
				_ = repo.Close()
				t.Fatalf("attach tag %q to %s: %v", name, filename, err)
			}
		}
		tagIDs[name] = tagID
	}
	for _, blob := range []struct {
		key  string
		name []byte
	}{
		{key: "blob-one", name: []byte{0x01}},
		{key: "blob-same", name: []byte("same-bytes")},
	} {
		result, err := repo.DB.Exec(`INSERT INTO tags (name) VALUES (?)`, blob.name)
		if err != nil {
			_ = repo.Close()
			t.Fatalf("persist BLOB tag %x: %v", blob.name, err)
		}
		tagID, err := result.LastInsertId()
		if err != nil {
			_ = repo.Close()
			t.Fatalf("read BLOB tag ID for %x: %v", blob.name, err)
		}
		if _, err := repo.AddImageTag(images["tie-b.png"].ID, tagID); err != nil {
			_ = repo.Close()
			t.Fatalf("attach BLOB tag %x: %v", blob.name, err)
		}
		tagIDs[blob.key] = tagID
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return path, images, map[string]string{
		"All tags": "All tags", "Case": "Case", "case": "case", "": "", "long": longName,
		"invalid": invalidName, "Shared": "Shared", "accent": "éclair", "cjk": "界",
		"textFF": textFFName, "nul": nulName, "composed": composedName, "decomposed": decomposedName,
		"same": sameBytesName, "blobOne": blobOneName,
		"tag-a": "tag-a", "tag-b": "tag-b", "tag-c": "tag-c", "tag-d": "tag-d", "tag-e": "tag-e", "tag-f": "tag-f",
	}, tagIDs
}

type persistedTagExpectation struct {
	key     string
	storage string
	name    []byte
}

func assertStoredTagOrder(t *testing.T, path string, tagIDs map[string]int64, want []persistedTagExpectation) {
	t.Helper()
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatalf("reopen tag fixture: %v", err)
	}
	defer repo.Close()
	var encoding string
	if err := repo.DB.QueryRow(`PRAGMA encoding`).Scan(&encoding); err != nil {
		t.Fatalf("read SQLite encoding: %v", err)
	}
	if !strings.EqualFold(encoding, "UTF-8") {
		t.Fatalf("SQLite fixture encoding = %q, want UTF-8", encoding)
	}
	rows, err := repo.DB.Query(`SELECT id, typeof(name), CAST(name AS BLOB) FROM tags ORDER BY name`)
	if err != nil {
		t.Fatalf("read persisted tag storage classes and bytes: %v", err)
	}
	defer rows.Close()
	seen := 0
	for i := 0; rows.Next(); i++ {
		seen++
		if i >= len(want) {
			t.Fatalf("SQLite returned extra tag row %d", i)
		}
		var id int64
		var storage string
		var name []byte
		if err := rows.Scan(&id, &storage, &name); err != nil {
			t.Fatalf("scan persisted tag row %d: %v", i, err)
		}
		expected := want[i]
		if expectedID, ok := tagIDs[expected.key]; !ok || id != expectedID || storage != expected.storage || !bytes.Equal(name, expected.name) {
			t.Fatalf("SQLite ORDER BY row %d = id %d, typeof %q, bytes % x; want id %d, typeof %q, bytes % x",
				i, id, storage, name, expectedID, expected.storage, expected.name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read persisted tag rows: %v", err)
	}
	if seen != len(want) {
		t.Fatalf("persisted tag row count = %d, want %d", seen, len(want))
	}
}

func assertServiceTagBytes(t *testing.T, rows []service.LibraryRow, assetID int64, want [][]byte) {
	t.Helper()
	for _, row := range rows {
		if row.ID != assetID {
			continue
		}
		if len(row.Tags) != len(want) {
			t.Fatalf("LibraryService tag count for asset %d = %d, want %d: %#v", assetID, len(row.Tags), len(want), row.Tags)
		}
		for i, tag := range row.Tags {
			if !bytes.Equal([]byte(tag), want[i]) {
				t.Fatalf("LibraryService tag %d for asset %d = % x, want % x", i, assetID, []byte(tag), want[i])
			}
		}
		return
	}
	t.Fatalf("LibraryService omitted synthetic asset %d", assetID)
}

func chooseAssetTagWithKeyboard(t *testing.T, tester *ui.Tester, catalog assetTagFilterCatalog, name string) {
	t.Helper()
	key := tagFilterKeyForName(t, catalog, name)
	if err := tester.Click("Asset tags"); err != nil {
		t.Fatal(err)
	}
	for range key {
		tester.Key(0, ui.KeyDown)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
}

func chooseAssetTagWithClick(t *testing.T, tester *ui.Tester, catalog assetTagFilterCatalog, name string) {
	t.Helper()
	key := tagFilterKeyForName(t, catalog, name)
	if err := tester.Click("Asset tags"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click(catalog.labelForKey(key)); err != nil {
		t.Fatalf("choose tag option %q: %v", name, err)
	}
	tester.Frame()
}

func tagFilterKeyForName(t *testing.T, catalog assetTagFilterCatalog, name string) int {
	t.Helper()
	for _, option := range catalog.options {
		if option.name == name {
			return option.key
		}
	}
	t.Fatalf("tag name %q is absent from the bounded catalog", name)
	return 0
}

func assertTagRows(t *testing.T, tester *ui.Tester, desktop *Desktop, wantIDs ...int64) {
	t.Helper()
	want := make(map[int64]bool, len(wantIDs))
	for _, id := range wantIDs {
		want[id] = true
	}
	if !tester.HasText(fmt.Sprintf("%d shown of 4 active", len(want))) {
		t.Fatalf("tag filter count incorrect: %q", tester.Texts())
	}
	for _, row := range desktop.workspace.Assets {
		label := fmt.Sprintf("%s · %d", row.FileName, row.ID)
		if want[row.ID] && !tester.HasText(label) {
			t.Fatalf("matching asset %q is hidden: %q", label, tester.Texts())
		}
		if !want[row.ID] && tester.HasText(label) {
			t.Fatalf("non-matching asset %q remains visible: %q", label, tester.Texts())
		}
	}
}
