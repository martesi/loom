package nativeui

import (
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
// machine's runtime locale. x/text also keeps collation data consistent across
// operating systems. Numeric runs are compared by value (item2 before item10).
func indexAssetsByName(assets []service.LibraryRow, order assetSortOrder) ([]int, bool) {
	indexes := make([]int, len(assets))
	for index := range indexes {
		indexes[index] = index
	}
	collator := collate.New(language.Und, collate.Numeric(true))
	sort.SliceStable(indexes, func(left, right int) bool {
		comparison := collator.CompareString(assets[indexes[left]].FileName, assets[indexes[right]].FileName)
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
