package nativeui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"loom/internal/service"
)

const (
	assetTagFilterMaxRunes = 72
	allAssetTagsLabel      = "All tags"
)

type assetTagFilterOption struct {
	key                  int
	name, label, display string
}

// A preset can reference a repository tag absent from a status-local menu.
const savedAssetTagKey = -1

type assetSavedTag struct {
	id          int64
	name, label string
	found       bool
}

type assetTagFilterCatalog struct {
	selected    map[string]bool
	saved       *assetSavedTag
	options     []assetTagFilterOption
	labels      []string
	keysByLabel map[string]int
	totalUnique uint64
	totalBytes  uint64
}

func buildAssetTagFilterCatalog(assets []service.LibraryRow) assetTagFilterCatalog {
	return collectAssetTagFilterCatalog(context.Background(), assets)
}

// Keep only distinct names, then sort once in Go byte order (including
// SQLite TEXT/BLOB values). The worker borrows immutable row snapshots.
func collectAssetTagFilterCatalog(ctx context.Context, assets []service.LibraryRow) assetTagFilterCatalog {
	names := make(map[string]struct{})
	for _, row := range assets {
		if ctx.Err() != nil {
			return assetTagFilterCatalog{}
		}
		for _, name := range row.Tags {
			if ctx.Err() != nil {
				return assetTagFilterCatalog{}
			}
			names[name] = struct{}{}
		}
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		if ctx.Err() != nil {
			return assetTagFilterCatalog{}
		}
		sorted = append(sorted, name)
	}
	slices.Sort(sorted)
	catalog := assetTagFilterCatalog{
		options:     make([]assetTagFilterOption, 0, len(sorted)),
		labels:      make([]string, 1, len(sorted)+1),
		keysByLabel: make(map[string]int, len(sorted)+1),
		totalUnique: uint64(len(sorted)),
	}
	catalog.labels[0] = allAssetTagsLabel
	catalog.keysByLabel[allAssetTagsLabel] = 0
	for i, name := range sorted {
		if ctx.Err() != nil {
			return assetTagFilterCatalog{}
		}
		key := i + 1
		display := assetTagDisplayName(name)
		label := fmt.Sprintf("Tag option %d: %s", key, display)
		catalog.options = append(catalog.options, assetTagFilterOption{key, name, label, display})
		catalog.labels = append(catalog.labels, label)
		catalog.keysByLabel[label] = key
		catalog.totalBytes += uint64(len(name))
	}
	return catalog
}

func assetTagDisplayName(name string) string {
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
	return display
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
	if key == savedAssetTagKey && catalog.saved != nil {
		return catalog.saved.label
	}
	if key == 0 {
		return allAssetTagsLabel
	}
	if key < 0 || key > len(catalog.options) {
		return allAssetTagsLabel
	}
	return catalog.options[key-1].label
}

func (catalog assetTagFilterCatalog) displayNameForKey(key int) string {
	switch {
	case key == savedAssetTagKey && catalog.saved != nil:
		if catalog.saved.found {
			return assetTagDisplayName(catalog.saved.name)
		}
		return catalog.saved.label
	case key > 0 && key <= len(catalog.options):
		return assetTagDisplayName(catalog.options[key-1].name)
	default:
		return allAssetTagsLabel
	}
}

func (catalog assetTagFilterCatalog) keyForLabel(label string) (int, bool) {
	key, ok := catalog.keysByLabel[label]
	return key, ok
}

func (catalog assetTagFilterCatalog) matches(asset service.LibraryRow, key int) bool {
	if len(catalog.selected) > 0 {
		for _, tag := range asset.Tags {
			if catalog.selected[tag] {
				return true
			}
		}
		return false
	}
	if key == 0 {
		return true
	}
	var want string
	if key == savedAssetTagKey {
		if catalog.saved == nil || !catalog.saved.found {
			return false
		}
		want = catalog.saved.name
	} else {
		if key < 1 || key > len(catalog.options) {
			return false
		}
		want = catalog.options[key-1].name
	}
	for _, name := range asset.Tags {
		if name == want {
			return true
		}
	}
	return false
}

func (catalog assetTagFilterCatalog) noticeForSnapshot(status assetStatusMode) string {
	return fmt.Sprintf("Tag options come from loaded %s: %d unique names (%d name bytes). Long labels are shortened for display; matches use the full exact name.",
		status.noun(), catalog.totalUnique, catalog.totalBytes)
}
