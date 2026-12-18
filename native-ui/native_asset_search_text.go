package nativeui

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const assetSearchMaxFuzzyDistance = 6

func fuzzyAssetTokenMatch(term, candidate string) bool {
	queryRunes, candidateRunes := []rune(term), []rune(candidate)
	maxDistance := min(assetSearchMaxFuzzyDistance, (len(queryRunes)+2)/5)
	lengthDifference := len(queryRunes) - len(candidateRunes)
	if lengthDifference < 0 {
		lengthDifference = -lengthDifference
	}
	if maxDistance == 0 || lengthDifference > maxDistance {
		return false
	}
	width := len(candidateRunes) + 1
	var shortRows [2 * 64]int
	rows := shortRows[:]
	if 2*width > len(rows) {
		rows = make([]int, 2*width)
	}
	previous, current := rows[:width], rows[width:2*width]
	for index := range previous {
		previous[index] = index
	}
	for queryIndex, queryRune := range queryRunes {
		current[0] = queryIndex + 1
		rowMinimum := current[0]
		for candidateIndex, candidateRune := range candidateRunes {
			cost := 0
			if queryRune != candidateRune {
				cost = 1
			}
			current[candidateIndex+1] = min(
				current[candidateIndex]+1,
				previous[candidateIndex+1]+1,
				previous[candidateIndex]+cost,
			)
			rowMinimum = min(rowMinimum, current[candidateIndex+1])
		}
		if rowMinimum > maxDistance {
			return false
		}
		previous, current = current, previous
	}
	return previous[len(candidateRunes)] <= maxDistance
}

func repositoryRelativeAssetPath(repositoryPath, filePath string) string {
	if repositoryPath == "" || filePath == "" {
		return ""
	}
	relative, err := filepath.Rel(repositoryPath, filePath)
	if err != nil || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ""
	}
	return filepath.ToSlash(relative)
}

func pathFragmentMatch(path, term string) bool {
	for searchFrom := 0; searchFrom <= len(path); {
		relative := strings.Index(path[searchFrom:], term)
		if relative < 0 {
			return false
		}
		offset := searchFrom + relative
		var before rune
		if offset > 0 {
			before, _ = utf8.DecodeLastRuneInString(path[:offset])
		}
		afterOffset := offset + len(term)
		var after rune
		if afterOffset < len(path) {
			after, _ = utf8.DecodeRuneInString(path[afterOffset:])
		}
		if (!firstRuneDigit(term) || !isASCIIDigit(before)) &&
			(!lastRuneDigit(term) || !isASCIIDigit(after)) {
			return true
		}
		searchFrom = offset + 1
	}
	return false
}

func nativeAssetSearchTokens(value string) []string {
	return assetSearchTokensFromNormalized(normalizeAssetSearchText(value))
}

func assetSearchTokensFromNormalized(normalized string) []string {
	var tokens []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for _, character := range normalized {
		if unicode.IsLetter(character) || unicode.IsNumber(character) {
			current.WriteRune(character)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func normalizeAssetSearchText(value string) string {
	decomposed := norm.NFKD.String(strings.ToLower(value))
	var normalized strings.Builder
	normalized.Grow(len(decomposed))
	for _, character := range decomposed {
		if !unicode.Is(unicode.Mn, character) {
			normalized.WriteRune(character)
		}
	}
	return normalized.String()
}

func containsASCIIDigit(value string) bool {
	for _, character := range value {
		if isASCIIDigit(character) {
			return true
		}
	}
	return false
}

func firstRuneDigit(value string) bool {
	for _, character := range value {
		return isASCIIDigit(character)
	}
	return false
}

func lastRuneDigit(value string) bool {
	var last rune
	for _, character := range value {
		last = character
	}
	return isASCIIDigit(last)
}

func isASCIIDigit(value rune) bool {
	return value >= '0' && value <= '9'
}
