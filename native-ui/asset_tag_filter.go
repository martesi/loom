package nativeui

import (
	"container/heap"
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"loom/internal/service"
)

const (
	assetTagFilterMaxOptions = 128
	assetTagFilterMaxBytes   = 16 * 1024
	assetTagFilterMaxRunes   = 72
	allAssetTagsLabel        = "All tags"
)

type assetTagFilterOption struct {
	key   int
	name  string
	label string
}

type assetTagFilterCatalog struct {
	options       []assetTagFilterOption
	labels        []string
	keysByLabel   map[string]int
	totalUnique   int
	totalBytes    uint64
	omittedUnique int
	omittedBytes  uint64
}

type assetTagCursor struct {
	name  string
	row   int
	index int
}

type assetTagCursorHeap []assetTagCursor

func (c assetTagCursorHeap) Len() int { return len(c) }
func (c assetTagCursorHeap) Less(i, j int) bool {
	if c[i].name != c[j].name {
		return c[i].name < c[j].name
	}
	if c[i].row != c[j].row {
		return c[i].row < c[j].row
	}
	return c[i].index < c[j].index
}
func (c assetTagCursorHeap) Swap(i, j int)   { c[i], c[j] = c[j], c[i] }
func (c *assetTagCursorHeap) Push(value any) { *c = append(*c, value.(assetTagCursor)) }
func (c *assetTagCursorHeap) Pop() any {
	last := len(*c) - 1
	value := (*c)[last]
	*c = (*c)[:last]
	return value
}

// buildAssetTagFilterCatalog merges per-row tag names in Go byte order.
// SQLite ORDER BY t.name is not a sufficient merge contract: TEXT sorts before
// BLOB, but both storage classes scan into Go strings. Sort each already-loaded
// Tags slice in place before merging. Retained choices are bounded, but the
// merge keeps one cursor per asset, so temporary memory is O(assets), not
// globally bounded. Select uses each display string as its option identity, so
// generated labels map to the unmodified tag name; "All tags" is reserved.
func buildAssetTagFilterCatalog(assets []service.LibraryRow) assetTagFilterCatalog {
	catalog := assetTagFilterCatalog{
		labels:      []string{allAssetTagsLabel},
		keysByLabel: map[string]int{allAssetTagsLabel: 0},
	}
	cursors := make(assetTagCursorHeap, 0, len(assets))
	for row := range assets {
		sort.Strings(assets[row].Tags)
		if len(assets[row].Tags) > 0 {
			cursors = append(cursors, assetTagCursor{name: assets[row].Tags[0], row: row})
		}
	}
	heap.Init(&cursors)
	var previous string
	hasPrevious := false
	usedBytes := 0
	for cursors.Len() > 0 {
		cursor := heap.Pop(&cursors).(assetTagCursor)
		if !hasPrevious || cursor.name != previous {
			hasPrevious = true
			previous = cursor.name
			catalog.totalUnique++
			catalog.totalBytes += uint64(len(cursor.name))
			if len(catalog.options) < assetTagFilterMaxOptions &&
				len(cursor.name) <= assetTagFilterMaxBytes-usedBytes {
				key := len(catalog.options) + 1
				label := assetTagFilterLabel(key, cursor.name)
				catalog.options = append(catalog.options, assetTagFilterOption{key: key, name: cursor.name, label: label})
				catalog.labels = append(catalog.labels, label)
				catalog.keysByLabel[label] = key
				usedBytes += len(cursor.name)
			} else {
				catalog.omittedUnique++
				catalog.omittedBytes += uint64(len(cursor.name))
			}
		}
		cursor.index++
		if cursor.index < len(assets[cursor.row].Tags) {
			cursor.name = assets[cursor.row].Tags[cursor.index]
			heap.Push(&cursors, cursor)
		}
	}
	return catalog
}

func assetTagFilterLabel(key int, name string) string {
	display := name
	if name == "" {
		display = "<empty name>"
	} else if !utf8.ValidString(name) || strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		digest := sha256.Sum256([]byte(name))
		prefix := name
		if len(prefix) > 8 {
			prefix = prefix[:8]
		}
		display = fmt.Sprintf("<non-printable name: %d bytes, prefix % x, sha256 %x>", len(name), []byte(prefix), digest[:6])
	} else if clipped, ok := clipAssetTagLabel(name); ok {
		display = clipped + fmt.Sprintf("… [%d bytes]", len(name))
	}
	return fmt.Sprintf("Tag option %d: %s", key, display)
}

func clipAssetTagLabel(value string) (string, bool) {
	var clipped strings.Builder
	runeCount := 0
	for _, r := range value {
		if runeCount == assetTagFilterMaxRunes {
			return clipped.String(), true
		}
		clipped.WriteRune(r)
		runeCount++
	}
	return value, false
}

func (catalog assetTagFilterCatalog) labelForKey(key int) string {
	if key == 0 {
		return allAssetTagsLabel
	}
	if key < 0 || key > len(catalog.options) {
		return allAssetTagsLabel
	}
	return catalog.options[key-1].label
}

func (catalog assetTagFilterCatalog) keyForLabel(label string) (int, bool) {
	key, ok := catalog.keysByLabel[label]
	return key, ok
}

func (catalog assetTagFilterCatalog) matches(asset service.LibraryRow, key int) bool {
	if key == 0 {
		return true
	}
	if key < 1 || key > len(catalog.options) {
		return false
	}
	want := catalog.options[key-1].name
	for _, name := range asset.Tags {
		if name == want {
			return true
		}
	}
	return false
}

func (catalog assetTagFilterCatalog) notice() string {
	if catalog.omittedUnique == 0 {
		return fmt.Sprintf("Tag options come from loaded active assets: %d unique names (%d name bytes). Long labels are shortened for display; matches use the full exact name.", catalog.totalUnique, catalog.totalBytes)
	}
	return fmt.Sprintf("Tag options come from loaded active assets: showing %d of %d unique names; %d omitted (%d omitted name bytes, %d total name bytes). Omitted tags cannot be filtered. Long labels are shortened for display; matches use the full exact name.",
		len(catalog.options), catalog.totalUnique, catalog.omittedUnique, catalog.omittedBytes, catalog.totalBytes)
}
