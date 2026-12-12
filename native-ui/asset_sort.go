package nativeui

import (
	"bytes"
	"cmp"
	"slices"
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

type folderAssetSortKey struct {
	id         int64
	name, date string
}

type folderAssetOrder struct {
	sort    assetSortOrder
	keys    []folderAssetSortKey
	indices []int
}

func folderSortKey(row service.LibraryRow) folderAssetSortKey {
	return folderAssetSortKey{row.ID, row.FileName, row.CreatedAt}
}

// Display and range selection share the same index. Date ties use the
// Library order, while Lightbox keeps the raw folder listing.
func (folder *assetFolderView) visibleOrder(sort assetSortOrder) []int {
	cache := &folder.order
	if cache.sort == sort && len(cache.keys) == len(folder.rows) {
		same := true
		for i, row := range folder.rows {
			if cache.keys[i] != folderSortKey(row) {
				same = false
				break
			}
		}
		if same {
			return cache.indices
		}
	}
	cache.sort, cache.keys = sort, make([]folderAssetSortKey, len(folder.rows))
	indicesByID := make(map[int64]int, len(folder.rows))
	for i, row := range folder.rows {
		cache.keys[i], indicesByID[row.ID] = folderSortKey(row), i
	}
	rawIndices := make([]int, 0, len(folder.rows))
	for _, id := range folder.deck {
		if i, ok := indicesByID[id]; ok {
			rawIndices = append(rawIndices, i)
			delete(indicesByID, id)
		}
	}
	// A partially reconciled folder can still include a registered row
	// before an older carousel snapshot has been replaced.
	for i, row := range folder.rows {
		if _, ok := indicesByID[row.ID]; ok {
			rawIndices = append(rawIndices, i)
		}
	}
	if sort == assetsNameAscending || sort == assetsNameDescending {
		raw := make([]service.LibraryRow, len(rawIndices))
		for i, index := range rawIndices {
			raw[i].FileName = folder.rows[index].FileName
		}
		cache.indices, _ = indexAssetsByName(raw, sort)
		for i, index := range cache.indices {
			cache.indices[i] = rawIndices[index]
		}
	} else {
		slices.SortFunc(rawIndices, func(a, b int) int {
			order := cmp.Compare(folder.rows[a].CreatedAt, folder.rows[b].CreatedAt)
			if order == 0 {
				return cmp.Compare(folder.rows[b].ID, folder.rows[a].ID)
			}
			if sort == assetsNewestFirst {
				return -order
			}
			return order
		})
		cache.indices = rawIndices
	}
	return cache.indices
}
