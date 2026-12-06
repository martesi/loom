package nativeui

import (
	"bytes"
	"sort"
	"time"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"loom/internal/service"
)

type assetSortOrder uint8

const (
	assetsNewestFirst assetSortOrder = iota
	assetsOldestFirst
	assetsNameAscending
	assetsNameDescending
)

func (order assetSortOrder) label() string {
	switch order {
	case assetsOldestFirst:
		return "Oldest first"
	case assetsNameAscending:
		return "Name A to Z"
	case assetsNameDescending:
		return "Name Z to A"
	default:
		return "Newest first"
	}
}

func (order assetSortOrder) valid() bool {
	return order <= assetsNameDescending
}

func parseAssetSortOrder(label string) (assetSortOrder, bool) {
	switch label {
	case "Newest first":
		return assetsNewestFirst, true
	case "Oldest first":
		return assetsOldestFirst, true
	case "Name A to Z":
		return assetsNameAscending, true
	case "Name Z to A":
		return assetsNameDescending, true
	default:
		return assetsNewestFirst, false
	}
}

// indexAssetsByCreatedAt sorts indexes only. SQLite's supported image default
// is fixed-width UTC; byte order therefore follows chronological order. Values
// outside that format stay in snapshot order after dated rows, where chronology
// is unknown rather than inferred from locale-specific string collation.
func indexAssetsByCreatedAt(assets []service.LibraryRow, order assetSortOrder) ([]int, bool) {
	valid := make([]int, 0, len(assets))
	undated := make([]int, 0)
	for index := range assets {
		if canonicalAssetTimestamp(assets[index].CreatedAt) {
			valid = append(valid, index)
		} else {
			undated = append(undated, index)
		}
	}
	sort.SliceStable(valid, func(i, j int) bool {
		left, right := assets[valid[i]].CreatedAt, assets[valid[j]].CreatedAt
		if order == assetsOldestFirst {
			return left < right
		}
		return left > right
	})
	return append(valid, undated...), len(undated) != 0
}

// indexAssetsByName sorts snapshot indexes with a fixed Unicode collation.
// Unlike the browser's localeCompare, language.Und does not depend on the
// machine's runtime locale. It does not promise exact localeCompare parity.
// Precomputed keys avoid collating names repeatedly during the synchronous
// O(n log n) sort. Scratch space is proportional to the total key size; the
// active snapshot has no count limit, so this does not bound worst-case latency.
func indexAssetsByName(assets []service.LibraryRow, order assetSortOrder) ([]int, bool) {
	indexes := make([]int, len(assets))
	keys := make([][]byte, len(assets))
	collator := collate.New(language.Und)
	var buffer collate.Buffer
	for index := range indexes {
		indexes[index] = index
		buffer.Reset()
		keys[index] = append([]byte(nil), collator.KeyFromString(&buffer, assets[index].FileName)...)
	}
	sort.SliceStable(indexes, func(left, right int) bool {
		comparison := bytes.Compare(keys[indexes[left]], keys[indexes[right]])
		if order == assetsNameDescending {
			return comparison > 0
		}
		return comparison < 0
	})
	return indexes, false
}

func canonicalAssetTimestamp(value string) bool {
	const layout = "2006-01-02T15:04:05.000Z"
	parsed, err := time.Parse(layout, value)
	return err == nil && parsed.UTC().Format(layout) == value
}
