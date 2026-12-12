package nativeui

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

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

func chooseAssetTagWithKeyboard(t *testing.T, tester *ui.Tester, desktop *Desktop, catalog assetTagFilterCatalog, name string) {
	t.Helper()
	key := tagFilterKeyForName(t, catalog, name)
	if err := tester.Click("Asset tags"); err != nil {
		t.Fatal(err)
	}
	// Start from the first option, then use the Select's real keyboard input.
	// Highlighting scrolls the option into view in pinned MyGo, so this works
	// even when a label is below the headless viewport.
	tester.Key(0, ui.KeyHome)
	for range key {
		tester.Key(0, ui.KeyDown)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	control, ok := tester.AccessNamed("Asset tags")
	selectedKey := -1
	if ok {
		for _, option := range catalog.options {
			if catalog.labelForKey(option.key) == control.Value {
				selectedKey = option.key
				break
			}
		}
	}
	if !ok || control.Expanded || selectedKey != key || desktop.currentAssetTagKey() != key {
		t.Fatalf("keyboard chose tag %q: control=%#v found=%v selectedKey=%d desktopKey=%d want=%d",
			name, control, ok, selectedKey, desktop.currentAssetTagKey(), key)
	}
}

func chooseAssetTagWithClick(t *testing.T, tester *ui.Tester, desktop *Desktop, catalog assetTagFilterCatalog, name string) {
	t.Helper()
	key := tagFilterKeyForName(t, catalog, name)
	if err := tester.Click("Asset tags"); err != nil {
		t.Fatal(err)
	}
	label := catalog.labelForKey(key)
	option, ok := tester.AccessNamed(label)
	var listbox ui.AccessInfo
	listboxCount := 0
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleList && node.Selectable {
			listbox = node
			listboxCount++
		}
	}
	viewport := tester.Image().Bounds()
	if listboxCount != 1 || !validTagFilterTestRect(listbox.Bounds) {
		t.Fatalf("found %d listboxes; want exactly one with positive bounds: %#v", listboxCount, listbox)
	}
	if !ok || (option.Role != ui.RoleListItem || !option.Selectable) || !validTagFilterTestRect(option.Bounds) ||
		!tagFilterTestRectContains(listbox.Bounds, option.Bounds) ||
		option.Bounds.X < float32(viewport.Min.X) || option.Bounds.Y < float32(viewport.Min.Y) ||
		option.Bounds.X+option.Bounds.W > float32(viewport.Max.X) ||
		option.Bounds.Y+option.Bounds.H > float32(viewport.Max.Y) {
		t.Fatalf("option %q is not fully visible within listbox %#v and viewport %v: %#v found=%v",
			label, listbox.Bounds, viewport, option, ok)
	}
	centerX, centerY := option.Bounds.X+option.Bounds.W/2, option.Bounds.Y+option.Bounds.H/2
	if tester.WebViewAt(ui.Point{X: centerX, Y: centerY}) != nil {
		t.Fatalf("option %q center (%g,%g) is covered by a web view", label, centerX, centerY)
	}
	if err := tester.Click(label); err != nil {
		t.Fatalf("click visible tag option %q: %v", label, err)
	}
	tester.Frame()
	control, found := tester.AccessNamed("Asset tags")
	selectedKey := -1
	if found {
		for _, candidate := range catalog.options {
			if catalog.labelForKey(candidate.key) == control.Value {
				selectedKey = candidate.key
				break
			}
		}
	}
	if !found || control.Expanded || selectedKey != key || desktop.tagFilterKey != key {
		t.Fatalf("pointer chose tag %q: control=%#v found=%v selectedKey=%d desktopKey=%d want=%d",
			name, control, found, selectedKey, desktop.tagFilterKey, key)
	}
}

func tagFilterTestRectContains(container, child ui.Rect) bool {
	return child.X >= container.X && child.Y >= container.Y &&
		child.X+child.W <= container.X+container.W && child.Y+child.H <= container.Y+container.H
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
	countFormat := "%d shown of 4 active"
	if desktop.page == canvasPage && desktop.drawerAssetsVisibleOnUI() {
		countFormat = "%d assets"
		if len(wantIDs) == 1 {
			countFormat = "%d asset"
		}
	} else {
		requireDesktopPage(t, desktop, assetsPage)
	}
	if desktop.workspace == nil {
		t.Fatal("tag row assertion requires a mounted workspace")
	}
	want := make(map[int64]bool, len(wantIDs))
	for _, id := range wantIDs {
		if id <= 0 || want[id] {
			t.Fatalf("expected asset IDs must be positive and unique: %#v", wantIDs)
		}
		want[id] = true
	}
	knownIDs := make(map[int64]bool, len(desktop.workspace.Assets))
	for _, row := range desktop.workspace.Assets {
		knownIDs[row.ID] = true
	}
	for id := range want {
		if !knownIDs[id] {
			t.Fatalf("expected asset ID %d is not present in the loaded workspace", id)
		}
	}
	if !tester.HasText(fmt.Sprintf(countFormat, len(want))) {
		t.Fatalf("tag filter count incorrect: %q", tester.Texts())
	}
	actual, err := collectAssetListItemIDs(tester.AccessAll(), knownIDs)
	if err != nil {
		t.Fatal(err)
	}
	if err := compareAssetListItemIDs(actual, want); err != nil {
		t.Fatalf("asset-list IDs=%v want=%v: %v", actual, wantIDs, err)
	}
	expectedOrder := desktop.currentVisibleAssetIDsOnUI()
	if len(expectedOrder) != len(actual) {
		t.Fatalf("filtered workspace row count = %d, accessibility row count = %d", len(expectedOrder), len(actual))
	}
	for i := range actual {
		if actual[i] != expectedOrder[i] {
			t.Fatalf("asset-list accessibility order = %v, want filtered workspace order %v", actual, expectedOrder)
		}
	}
}

func collectAssetListItemIDs(access []ui.AccessInfo, knownIDs map[int64]bool) ([]int64, error) {
	actual := make([]int64, 0)
	seen := make(map[int64]bool)
	for _, node := range access {
		if node.Role != ui.RoleButton || !strings.HasPrefix(node.Name, assetListItemLabelPrefix) {
			continue
		}
		id, ok := parseAssetListItemID(node.Name)
		if !ok {
			return nil, fmt.Errorf("malformed asset-list item accessible name %q", node.Name)
		}
		if seen[id] {
			return nil, fmt.Errorf("duplicate asset-list item ID %d in accessibility tree", id)
		}
		if !knownIDs[id] {
			return nil, fmt.Errorf("asset-list item has unknown asset ID %d", id)
		}
		seen[id] = true
		actual = append(actual, id)
	}
	return actual, nil
}

func compareAssetListItemIDs(actual []int64, want map[int64]bool) error {
	seen := make(map[int64]bool, len(actual))
	for _, id := range actual {
		if seen[id] {
			return fmt.Errorf("duplicate asset ID %d", id)
		}
		seen[id] = true
		if !want[id] {
			return fmt.Errorf("unexpected asset ID %d", id)
		}
	}
	for id := range want {
		if !seen[id] {
			return fmt.Errorf("missing asset ID %d", id)
		}
	}
	if len(actual) != len(want) {
		return fmt.Errorf("row count %d, want %d", len(actual), len(want))
	}
	return nil
}

func TestCollectAssetListItemIDsEnforcesExplicitOwnershipLabels(t *testing.T) {
	known := map[int64]bool{1: true, 2: true}
	button := func(name string) ui.AccessInfo { return ui.AccessInfo{Role: ui.RoleButton, Name: name} }
	tests := []struct {
		name string
		rows []ui.AccessInfo
		want []int64
		bad  bool
	}{
		{name: "relationship action and same-filename asset row", rows: []ui.AccessInfo{
			button(relationshipActionName("portrait.png · 1")),
			button(assetListItemLabel(1, "portrait.png")),
		}, want: []int64{1}},
		{name: "valid canonical IDs", rows: []ui.AccessInfo{button(assetListItemLabel(1, "portrait.png")), button(assetListItemLabel(2, "portrait.png"))}, want: []int64{1, 2}},
		{name: "malformed label", rows: []ui.AccessInfo{button("Asset list item 1 portrait.png")}, bad: true},
		{name: "zero ID", rows: []ui.AccessInfo{button("Asset list item 0: portrait.png")}, bad: true},
		{name: "negative ID", rows: []ui.AccessInfo{button("Asset list item -1: portrait.png")}, bad: true},
		{name: "noncanonical ID", rows: []ui.AccessInfo{button("Asset list item 01: portrait.png")}, bad: true},
		{name: "overflow ID", rows: []ui.AccessInfo{button("Asset list item 9223372036854775808: portrait.png")}, bad: true},
		{name: "missing filename", rows: []ui.AccessInfo{button("Asset list item 1: ")}, bad: true},
		{name: "duplicate ID", rows: []ui.AccessInfo{button(assetListItemLabel(1, "first.png")), button(assetListItemLabel(1, "second.png"))}, bad: true},
		{name: "unknown ID", rows: []ui.AccessInfo{button(assetListItemLabel(3, "unknown.png"))}, bad: true},
		{name: "non-button reserved label", rows: []ui.AccessInfo{{Role: ui.RoleText, Name: assetListItemLabel(3, "text.png")}}, want: []int64{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := collectAssetListItemIDs(test.rows, known)
			if (err != nil) != test.bad {
				t.Fatalf("collect returned IDs=%v err=%v, bad=%v", got, err, test.bad)
			}
			if err == nil && !equalAssetIDs(got, test.want) {
				t.Fatalf("collected IDs=%v, want %v", got, test.want)
			}
		})
	}
	got, err := collectAssetListItemIDs([]ui.AccessInfo{button(relationshipActionName("portrait.png · 1"))}, known)
	if err != nil {
		t.Fatal(err)
	}
	if err := compareAssetListItemIDs(got, map[int64]bool{1: true}); err == nil || !strings.Contains(err.Error(), "missing asset ID 1") {
		t.Fatalf("missing expected asset row was not rejected: IDs=%v err=%v", got, err)
	}
}

func equalAssetIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// MyGo 1.0 exposes a listbox as a selectable platform list and its options
// as selectable list items. Use that exact platform accessibility contract.
func mountedAssetFilterListBox(tester *ui.Tester) (ui.AccessInfo, bool) {
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleList && node.Selectable {
			return node, true
		}
	}
	return ui.AccessInfo{}, false
}
