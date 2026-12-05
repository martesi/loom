package nativeui

import (
	"sort"
	"time"

	"loom/internal/service"
)

type assetSortOrder uint8

const (
	assetsNewestFirst assetSortOrder = iota
	assetsOldestFirst
)

func (order assetSortOrder) label() string {
	if order == assetsOldestFirst {
		return "Oldest first"
	}
	return "Newest first"
}

func (order assetSortOrder) valid() bool {
	return order <= assetsOldestFirst
}

func parseAssetSortOrder(label string) (assetSortOrder, bool) {
	switch label {
	case "Newest first":
		return assetsNewestFirst, true
	case "Oldest first":
		return assetsOldestFirst, true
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

func canonicalAssetTimestamp(value string) bool {
	const layout = "2006-01-02T15:04:05.000Z"
	parsed, err := time.Parse(layout, value)
	return err == nil && parsed.UTC().Format(layout) == value
}
