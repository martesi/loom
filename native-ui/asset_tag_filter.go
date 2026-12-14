package nativeui

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"loom/internal/service"
)

const (
	assetTagFilterMaxOptions        = 128
	assetTagFilterMaxBytes          = 16 * 1024
	assetTagFilterMaxLabelBytes     = 64 * 1024
	assetTagFilterMaxRunes          = 72
	assetTagFilterMaxRowVisits      = uint64(1_000_000)
	assetTagFilterMaxTagVisits      = uint64(1_000_000)
	assetTagFilterMaxCompareBytes   = uint64(32 * 1024 * 1024)
	assetTagFilterMaxLabelWork      = uint64(128 * 1024)
	assetTagFilterLabelWorkOverhead = uint64(assetTagFilterMaxRunes*utf8.UTFMax + 64)
	allAssetTagsLabel               = "All tags"
)

type assetTagFilterOption struct {
	key   int
	name  string
	label string
}

// A preset can reference a repository tag absent from a status-local menu.
const savedAssetTagKey = -1

type assetSavedTag struct {
	id          int64
	name, label string
	found       bool
}

type assetTagFilterCatalog struct {
	selected      map[string]bool
	saved         *assetSavedTag
	options       []assetTagFilterOption
	labels        []string
	keysByLabel   map[string]int
	totalUnique   uint64
	totalBytes    uint64
	omittedUnique uint64
	omittedBytes  uint64
	unavailable   bool
}

type assetTagFilterWork struct {
	rowVisits      uint64
	tagVisits      uint64
	compareBytes   uint64
	labelWorkBytes uint64
}

type assetTagFilterWorkLimits struct {
	rowVisits      uint64
	tagVisits      uint64
	compareBytes   uint64
	labelWorkBytes uint64
}

func defaultAssetTagFilterWorkLimits() assetTagFilterWorkLimits {
	return assetTagFilterWorkLimits{
		rowVisits:      assetTagFilterMaxRowVisits,
		tagVisits:      assetTagFilterMaxTagVisits,
		compareBytes:   assetTagFilterMaxCompareBytes,
		labelWorkBytes: assetTagFilterMaxLabelWork,
	}
}

func emptyAssetTagFilterCatalog(unavailable bool) assetTagFilterCatalog {
	return assetTagFilterCatalog{
		labels:      []string{allAssetTagsLabel},
		keysByLabel: map[string]int{allAssetTagsLabel: 0},
		unavailable: unavailable,
	}
}

// buildAssetTagFilterCatalog repeatedly selects the next Go byte-ordered name
// from the immutable loaded rows. This avoids relying on SQLite's storage-class
// ordering (TEXT before BLOB) and avoids copying or mutating all row tags. Work
// has explicit row, tag, comparison-byte, and label budgets. The row scan can
// cost O(N*U), bounded by those budgets; retained choices remain separately
// limited to 128 names and 16 KiB. Exceeding any budget returns an empty,
// unavailable catalog, never partial choices or misleading totals.
func buildAssetTagFilterCatalog(assets []service.LibraryRow) assetTagFilterCatalog {
	return buildAssetTagFilterCatalogWithLimits(assets, defaultAssetTagFilterWorkLimits())
}

func buildAssetTagFilterCatalogWithLimits(assets []service.LibraryRow, limits assetTagFilterWorkLimits) assetTagFilterCatalog {
	catalog := emptyAssetTagFilterCatalog(false)
	work := assetTagFilterWork{}
	var previous string
	hasPrevious := false
	usedNameBytes := 0
	usedLabelBytes := 0

	for {
		foundNext := false
		var next string
		for row := range assets {
			if !consumeAssetTagWork(&work.rowVisits, 1, limits.rowVisits) {
				return emptyAssetTagFilterCatalog(true)
			}
			for _, name := range assets[row].Tags {
				if !consumeAssetTagWork(&work.tagVisits, 1, limits.tagVisits) {
					return emptyAssetTagFilterCatalog(true)
				}
				if hasPrevious {
					comparison, ok := compareAssetTagNames(name, previous, &work, limits)
					if !ok {
						return emptyAssetTagFilterCatalog(true)
					}
					if comparison <= 0 {
						continue
					}
				}
				if !foundNext {
					next, foundNext = name, true
					continue
				}
				comparison, ok := compareAssetTagNames(name, next, &work, limits)
				if !ok {
					return emptyAssetTagFilterCatalog(true)
				}
				if comparison < 0 {
					next = name
				}
			}
		}
		if !foundNext {
			return catalog
		}

		if !addAssetTagCount(&catalog.totalUnique, 1) ||
			!addAssetTagCount(&catalog.totalBytes, uint64(len(next))) {
			return emptyAssetTagFilterCatalog(true)
		}
		if len(catalog.options) < assetTagFilterMaxOptions && len(next) <= assetTagFilterMaxBytes-usedNameBytes {
			labelWork, ok := assetTagFilterLabelWorkCost(next)
			if !ok || !consumeAssetTagWork(&work.labelWorkBytes, labelWork, limits.labelWorkBytes) {
				return emptyAssetTagFilterCatalog(true)
			}
			key := len(catalog.options) + 1
			label := assetTagFilterLabel(key, next)
			if len(label) > assetTagFilterMaxLabelBytes-usedLabelBytes {
				return emptyAssetTagFilterCatalog(true)
			}
			catalog.options = append(catalog.options, assetTagFilterOption{key: key, name: next, label: label})
			catalog.labels = append(catalog.labels, label)
			catalog.keysByLabel[label] = key
			usedNameBytes += len(next)
			usedLabelBytes += len(label)
		} else {
			if !addAssetTagCount(&catalog.omittedUnique, 1) ||
				!addAssetTagCount(&catalog.omittedBytes, uint64(len(next))) {
				return emptyAssetTagFilterCatalog(true)
			}
		}
		previous, hasPrevious = next, true
	}
}

func consumeAssetTagWork(used *uint64, amount, limit uint64) bool {
	if *used > limit || amount > limit-*used {
		return false
	}
	*used += amount
	return true
}

func addAssetTagCount(value *uint64, amount uint64) bool {
	if amount > ^uint64(0)-*value {
		return false
	}
	*value += amount
	return true
}

func compareAssetTagNames(left, right string, work *assetTagFilterWork, limits assetTagFilterWorkLimits) (int, bool) {
	common := len(left)
	if len(right) < common {
		common = len(right)
	}
	// Charge the full common prefix plus one length comparison. This is a safe,
	// deterministic upper bound even when the first differing byte is early.
	if !consumeAssetTagWork(&work.compareBytes, uint64(common)+1, limits.compareBytes) {
		return 0, false
	}
	for index := 0; index < common; index++ {
		if left[index] < right[index] {
			return -1, true
		}
		if left[index] > right[index] {
			return 1, true
		}
	}
	if len(left) < len(right) {
		return -1, true
	}
	if len(left) > len(right) {
		return 1, true
	}
	return 0, true
}

func assetTagFilterLabelWorkCost(name string) (uint64, bool) {
	nameBytes := uint64(len(name))
	if nameBytes > (^uint64(0)-assetTagFilterLabelWorkOverhead)/3 {
		return 0, false
	}
	// Covers UTF-8 validation, printable-rune scanning, hashing, clipped-rune
	// encoding, and bounded formatting overhead.
	return 3*nameBytes + assetTagFilterLabelWorkOverhead, true
}

func assetTagFilterLabel(key int, name string) string {
	return fmt.Sprintf("Tag option %d: %s", key, assetTagDisplayName(name))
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
		if catalog.unavailable || key < 1 || key > len(catalog.options) {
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

func (catalog assetTagFilterCatalog) notice() string {
	return catalog.noticeForSnapshot(assetStatusActive)
}

func (catalog assetTagFilterCatalog) noticeForSnapshot(status assetStatusMode) string {
	snapshot := "loaded " + status.noun()
	if catalog.unavailable {
		return "Tag filtering is unavailable for this loaded " + status.labelLower() + "-asset snapshot because its safety budget was exceeded. No tag options or tag totals are shown."
	}
	if catalog.omittedUnique == 0 {
		return fmt.Sprintf("Tag options come from %s: %d unique names (%d name bytes). Long labels are shortened for display; matches use the full exact name.", snapshot, catalog.totalUnique, catalog.totalBytes)
	}
	return fmt.Sprintf("Tag options come from %s: showing %d of %d unique names; %d omitted (%d omitted name bytes, %d total name bytes). Omitted tags cannot be filtered. Long labels are shortened for display; matches use the full exact name.",
		snapshot, len(catalog.options), catalog.totalUnique, catalog.omittedUnique, catalog.omittedBytes, catalog.totalBytes)
}
