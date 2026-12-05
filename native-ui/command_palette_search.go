package nativeui

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/unicode/norm"
)

const commandPaletteMaxInputUTF16 = 256
const commandPaletteMaxResults = 128
const commandPaletteMaxFieldRunes = 1024
const commandPaletteMaxSearchTerms = 16
const commandPaletteMaxTags = 16

type paletteRenderReport struct {
	CoverageIncomplete   bool
	DetailsTruncated     bool
	DiagnosticTruncated bool
	CommandCandidates   int
	AssetCandidates     int
	RecentIDs           int
}

type paletteActionDisplay struct {
	Label           string
	Category        string
	RecentCategory  string
	Description     string
	Shortcut        string
	Context         string
	CategoryClipped bool
}

type paletteResult struct {
	actionIndex int
	id          string
	enabled     bool
	display     paletteActionDisplay
	recent      bool
	score       int
}

type paletteGroup struct {
	Category string
	Results  []paletteResult
}

type paletteAssetResult struct {
	index int
	id    string
	name  string
	path  string
	label string
	tags  string
}

type paletteAssetState uint8

const (
	paletteAssetsUnavailable paletteAssetState = iota
	paletteAssetsLoading
	paletteAssetsInvalidIdentity
	paletteAssetsInvalidQuery
	paletteAssetsStale
	paletteAssetsFailed
	paletteAssetsReady
)

type paletteSnapshot struct {
	query               string
	assetMode           bool
	queryTooLong        bool
	assetState          paletteAssetState
	commands            []paletteResult
	commandGroups       []paletteGroup
	assets              []paletteAssetResult
	commandError        string
	assetError          string
	noMatchText         string
	resultCount         int
	report              paletteRenderReport
}

func renderCommandOption(c *ui.Context, combobox ui.ComboboxParts, result paletteResult) {
	theme := c.Theme()
	item := combobox.Item(commandOptionID(result.id)).FillWidth().Padding(9, 10).Label(result.display.Label)
	if item.Highlighted() {
		item.Background(theme.Selection)
	}
	item.Disabled(!result.enabled).Children(func() {
		ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, result.display.Label).FontSize(13).FontWeight(600).TextColor(theme.Text)
					if result.recent {
						ui.Text(c, result.display.RecentCategory).FontSize(10).TextColor(theme.TextMuted)
					} else {
						ui.Text(c, result.display.Category).FontSize(10).TextColor(theme.TextMuted)
					}
				})
				if result.display.Description != "" {
					ui.Text(c, result.display.Description).FontSize(11).TextColor(theme.TextMuted)
				}
			})
			if result.display.Shortcut != "" {
				ui.Text(c, result.display.Shortcut).FontSize(10).TextColor(theme.TextMuted)
			}
			if result.display.Context != "" {
				ui.Text(c, result.display.Context).FontSize(10).TextColor(theme.TextMuted)
			}
		})
	})
}

func dismissCommandPalette(state *CommandPaletteState, actions CommandPaletteActions) {
	if !state.Open {
		return
	}
	state.Open = false
	state.Query = ""
	state.optionsOpened = false
	state.inputFocused = false
	if actions.Dismiss != nil {
		actions.Dismiss()
	}
}

func paletteResultsWithBudget(actions []CommandAction, recentIDs []string, query string, shortcutsOnly bool, report *paletteRenderReport) []paletteResult {
	needle := paletteQuery(query)
	results := make([]paletteResult, 0, min(len(actions), commandPaletteMaxResults))
	if len(actions) > commandPaletteMaxResults {
		report.CoverageIncomplete = true
	}
	var recentOrder map[string]int
	if needle == "" && !shortcutsOnly {
		if len(recentIDs) > commandPaletteMaxResults {
			report.CoverageIncomplete = true
		}
		recentIDs = recentIDs[:min(len(recentIDs), commandPaletteMaxResults)]
		recentOrder = make(map[string]int, len(recentIDs))
		for index, id := range recentIDs {
			report.RecentIDs++
			if id == "" {
				continue
			}
			if !paletteFieldWithinLimit(id) {
				report.CoverageIncomplete = true
				continue
			}
			if _, exists := recentOrder[id]; !exists {
				recentOrder[strings.Clone(id)] = index
			}
		}
	}
	for actionIndex, action := range actions[:min(len(actions), commandPaletteMaxResults)] {
		report.CommandCandidates++
		if action.Label == "" || shortcutsOnly && (!action.Enabled || !actionHasShortcut(action, report)) {
			continue
		}
		if action.ID == "" {
			continue
		}
		if !paletteFieldWithinLimit(action.ID) {
			report.CoverageIncomplete = true
			continue
		}
		match, score := commandMatch(needle, action, report)
		if !match {
			continue
		}
		recent := false
		if needle == "" && !shortcutsOnly {
			_, recent = recentOrder[action.ID]
		}
		display := buildPaletteActionDisplay(action, recent, shortcutsOnly, report)
		results = append(results, paletteResult{
			actionIndex: actionIndex, id: strings.Clone(action.ID), enabled: action.Enabled,
			display: display, recent: recent, score: score,
		})
	}
	slices.SortStableFunc(results, func(left, right paletteResult) int {
		if needle == "" && left.recent != right.recent {
			if left.recent {
				return -1
			}
			return 1
		}
		if needle == "" && left.recent {
			return recentOrder[left.id] - recentOrder[right.id]
		}
		if left.score != right.score {
			return right.score - left.score
		}
		leftKey, leftClipped := normalizePaletteTextBounded(left.Label)
		rightKey, rightClipped := normalizePaletteTextBounded(right.Label)
		if leftClipped || rightClipped {
			report.CoverageIncomplete = true
		}
		return strings.Compare(leftKey, rightKey)
	})
	return results
}

func buildPaletteActionDisplay(action CommandAction, recent, shortcutsOnly bool, report *paletteRenderReport) paletteActionDisplay {
	var display paletteActionDisplay
	var clipped bool
	display.Label, clipped = boundedPaletteText(action.Label, commandPaletteMaxFieldRunes)
	report.DetailsTruncated = report.DetailsTruncated || clipped
	if !recent || shortcutsOnly {
		display.Category, display.CategoryClipped = boundedPaletteText(action.Category, commandPaletteMaxFieldRunes)
		report.DetailsTruncated = report.DetailsTruncated || display.CategoryClipped
	}
	if recent && !shortcutsOnly {
		display.RecentCategory, clipped = boundedPaletteJoin("Recent · ", "", action.Category, commandPaletteMaxFieldRunes)
		report.DetailsTruncated = report.DetailsTruncated || clipped
	}
	description := action.Description
	if !action.Enabled && action.DisabledReason != "" {
		description = action.DisabledReason
	}
	if description != "" {
		display.Description, clipped = boundedPaletteText(description, commandPaletteMaxFieldRunes)
		report.DetailsTruncated = report.DetailsTruncated || clipped
	}
	shortcut := action.Shortcut
	if shortcut == "" && len(action.Shortcuts) > 0 {
		shortcut = action.Shortcuts[0]
	}
	if shortcut != "" {
		display.Shortcut, clipped = boundedPaletteText(shortcut, commandPaletteMaxFieldRunes)
		report.DetailsTruncated = report.DetailsTruncated || clipped
	}
	if action.Context != "" {
		display.Context, clipped = boundedPaletteText(action.Context, commandPaletteMaxFieldRunes)
		report.DetailsTruncated = report.DetailsTruncated || clipped
	}
	return display
}

func groupPaletteResults(results []paletteResult, report *paletteRenderReport) []paletteGroup {
	groups := make([]paletteGroup, 0)
	type categoryKey struct {
		value  string
		unique int
	}
	groupIndex := make(map[categoryKey]int)
	for resultIndex, result := range results {
		category := result.display.Category
		if category == "" {
			category = "Other"
		}
		key := categoryKey{value: category, unique: -1}
		if result.display.CategoryClipped {
			key.unique = resultIndex
			report.CoverageIncomplete = true
		}
		if index, exists := groupIndex[key]; exists {
			groups[index].Results = append(groups[index].Results, result)
			continue
		}
		groupIndex[key] = len(groups)
		groups = append(groups, paletteGroup{Category: category, Results: []paletteResult{result}})
	}
	return groups
}

func commandMatch(query string, action CommandAction, report *paletteRenderReport) (bool, int) {
	needle, _ := normalizePaletteTextBounded(query)
	if needle == "" {
		return true, 0
	}
	needleRunes := []rune(needle)
	fields := []string{action.Label, action.Description, action.Category, action.Shortcut, action.Context}
	if len(action.Shortcuts) > commandPaletteMaxSearchTerms || len(action.Aliases) > commandPaletteMaxSearchTerms {
		report.CoverageIncomplete = true
	}
	fields = append(fields, action.Shortcuts[:min(len(action.Shortcuts), commandPaletteMaxSearchTerms)]...)
	fields = append(fields, action.Aliases[:min(len(action.Aliases), commandPaletteMaxSearchTerms)]...)
	best, found := 0, false
	for _, field := range fields {
		normalized, clipped := normalizePaletteTextBounded(field)
		if clipped {
			report.CoverageIncomplete = true
		}
		if score, ok := subsequenceScoreNormalized(needleRunes, normalized); ok && (!found || score > best) {
			best, found = score, true
		}
	}
	return found, best
}

func subsequenceScore(query, value string) (int, bool) {
	needleText, _ := normalizePaletteTextBounded(query)
	valueText, _ := normalizePaletteTextBounded(value)
	return subsequenceScoreNormalized([]rune(needleText), valueText)
}

func subsequenceScoreNormalized(needle []rune, value string) (int, bool) {
	haystack := []rune(value)
	if len(needle) == 0 {
		return 0, true
	}
	position, previous, score := 0, -2, 0
	for _, character := range needle {
		found := -1
		for index := position; index < len(haystack); index++ {
			if haystack[index] == character {
				found = index
				break
			}
		}
		if found < 0 {
			return 0, false
		}
		if found == 0 || unicode.IsSpace(haystack[found-1]) || strings.ContainsRune("/_-", haystack[found-1]) {
			score += 10
		}
		if found == previous+1 {
			score += 8
		}
		score -= max(0, found-previous-1)
		position, previous = found+1, found
	}
	if strings.HasPrefix(value, string(needle)) {
		score += 20
	}
	return score, true
}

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
	trimmed = strings.TrimPrefix(trimmed, "@")
	trimmed = strings.TrimPrefix(trimmed, ">")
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
	bounded := make([]paletteAssetResult, 0, len(assets))
	for index, asset := range assets {
		report.AssetCandidates++
		if asset.ID == "" {
			continue
		}
		if !paletteFieldWithinLimit(asset.ID) {
			report.CoverageIncomplete = true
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

func actionHasShortcut(action CommandAction, report *paletteRenderReport) bool {
	if action.Shortcut != "" {
		return true
	}
	if len(action.Shortcuts) > commandPaletteMaxSearchTerms {
		report.CoverageIncomplete = true
	}
	for _, shortcut := range action.Shortcuts[:min(len(action.Shortcuts), commandPaletteMaxSearchTerms)] {
		if shortcut != "" {
			return true
		}
	}
	return false
}

func commandOptionID(id string) string { return "command:" + id }
func assetOptionID(id string) string   { return "asset:" + id }

func paletteResultCount(count int) string {
	if count == 1 {
		return "1 result"
	}
	return strconv.Itoa(count) + " results"
}
