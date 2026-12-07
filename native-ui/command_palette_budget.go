package nativeui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func normalizePaletteText(value string) string {
	result, _ := normalizePaletteTextBounded(value)
	return result
}

func normalizePaletteTextBounded(value string) (string, bool) {
	value, clipped := boundedPaletteText(value, commandPaletteMaxFieldRunes)
	decomposed := norm.NFKD.String(strings.ToLower(value))
	var normalized strings.Builder
	for _, character := range decomposed {
		if !unicode.Is(unicode.Mn, character) {
			normalized.WriteRune(character)
		}
	}
	return normalized.String(), clipped
}

func paletteQuery(query string) string {
	_, tooLong := boundedPaletteInput(query)
	if tooLong {
		return ""
	}
	trimmed := strings.TrimSpace(query)
	if strings.HasPrefix(trimmed, "@") || strings.HasPrefix(trimmed, ">") {
		trimmed = trimmed[1:]
	}
	return strings.TrimSpace(trimmed)
}

// boundedPaletteInput inspects at most the first limit+1 UTF-16 code units.
// It does not change the caller's text: an oversized value is reported and is
// excluded from matching, rather than silently searched as a truncated query.
// The controlled input and IME preedit remain owned by MyGo; this bounds
// palette search work, not editor memory or text-layout work.
func boundedPaletteInput(value string) (string, bool) {
	units := 0
	for index, character := range value {
		width := 1
		if character > 0xffff {
			width = 2
		}
		if units+width > commandPaletteMaxInputUTF16 {
			return value[:index], true
		}
		units += width
	}
	return value, false
}

func paletteFieldWithinLimit(value string) bool {
	return !paletteTextExceedsRunes(value, commandPaletteMaxFieldRunes)
}

func paletteTextExceedsRunes(value string, limit int) bool {
	count := 0
	for range value {
		count++
		if count > limit {
			return true
		}
	}
	return false
}

func boundedPaletteText(value string, limit int) (string, bool) {
	if limit < 0 {
		return "", value != ""
	}
	count := 0
	for index := range value {
		if count == limit {
			return strings.Clone(value[:index]), true
		}
		count++
	}
	return value, false
}

func boundedPaletteJoin(left, separator, right string, limit int) (string, bool) {
	var joined strings.Builder
	remaining := limit
	clipped := false
	appendPart := func(part string) bool {
		bounded, partClipped := boundedPaletteText(part, remaining)
		joined.WriteString(bounded)
		remaining -= utf8.RuneCountInString(bounded)
		return partClipped
	}
	if appendPart(left) {
		return joined.String(), true
	}
	if appendPart(separator) {
		return joined.String(), true
	}
	clipped = appendPart(right)
	return joined.String(), clipped
}

func boundedPaletteTags(tags []string, report *paletteRenderReport) string {
	var joined strings.Builder
	remaining := commandPaletteMaxFieldRunes
	limit := min(len(tags), commandPaletteMaxTags)
	for index := 0; index < limit; index++ {
		if index > 0 {
			separator, clipped := boundedPaletteText(" · ", remaining)
			joined.WriteString(separator)
			remaining -= utf8.RuneCountInString(separator)
			if clipped {
				report.DetailsTruncated = true
				return joined.String()
			}
		}
		bounded, clipped := boundedPaletteText(tags[index], remaining)
		joined.WriteString(bounded)
		remaining -= utf8.RuneCountInString(bounded)
		if clipped {
			report.DetailsTruncated = true
			return joined.String()
		}
		if remaining == 0 && index+1 < len(tags) {
			report.DetailsTruncated = true
			return joined.String()
		}
	}
	if len(tags) > limit {
		report.DetailsTruncated = true
	}
	return joined.String()
}

func boundedPaletteAssets(assets []PaletteAsset, report *paletteRenderReport) []paletteAssetResult {
	if len(assets) > commandPaletteMaxResults {
		report.CoverageIncomplete = true
	}
	assets = assets[:min(len(assets), commandPaletteMaxResults)]
	counts := make(map[string]int, len(assets))
	for _, asset := range assets {
		if asset.ID != "" && paletteFieldWithinLimit(asset.ID) {
			counts[asset.ID]++
		}
	}
	bounded := make([]paletteAssetResult, 0, len(assets))
	for index, asset := range assets {
		report.AssetCandidates++
		if asset.ID == "" {
			report.InvalidIdentity = true
			continue
		}
		if !paletteFieldWithinLimit(asset.ID) {
			report.InvalidIdentity = true
			continue
		}
		if counts[asset.ID] > 1 {
			report.InvalidIdentity = true
			continue
		}
		name, nameClipped := boundedPaletteText(asset.FileName, commandPaletteMaxFieldRunes)
		path, pathClipped := boundedPaletteText(asset.FilePath, commandPaletteMaxFieldRunes)
		label, labelClipped := boundedPaletteJoin(asset.FileName, ", ", asset.FilePath, commandPaletteMaxFieldRunes)
		report.DetailsTruncated = report.DetailsTruncated || nameClipped || pathClipped || labelClipped
		tags := boundedPaletteTags(asset.Tags, report)
		bounded = append(bounded, paletteAssetResult{index: index, id: strings.Clone(asset.ID), name: name, path: path, label: label, tags: tags})
	}
	return bounded
}
