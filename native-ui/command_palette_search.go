package nativeui

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const commandPaletteMaxInputUTF16 = 256
const commandPaletteMaxResults = 128
const commandPaletteMaxFieldRunes = 1024
const commandPaletteMaxSearchTerms = 16
const commandPaletteMaxTags = 16

type paletteRenderReport struct {
	CoverageIncomplete  bool
	DetailsTruncated    bool
	DiagnosticTruncated bool
	InvalidIdentity     bool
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
	sortKey     string
	sortClipped bool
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
	query            string
	assetMode        bool
	activeAssetsOnly bool
	queryTooLong     bool
	assetState       paletteAssetState
	commands         []paletteResult
	commandGroups    []paletteGroup
	assets           []paletteAssetResult
	commandError     string
	assetError       string
	noMatchText      string
	resultCount      int
	report           paletteRenderReport
}

func renderCommandOption(result paletteResult, query string, shortcutsOnly, ownerCurrent bool, emitted *[]paletteEmittedOption) ui.Element {
	id := commandOptionID(result.id)
	item := ui.ButtonBase().Key(id).Role(ui.RoleOption)
	*emitted = append(*emitted, paletteEmittedOption{ID: id, Enabled: result.enabled && ownerCurrent})
	item.Style(s.Width(s.Fill)).Style(s.Padding(10, 12)).Style(s.Radius(6)).Label(result.display.Label)
	item.Disabled(!result.enabled || !ownerCurrent).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					if shortcutsOnly {
						ui.Text(result.display.Label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text))
						ui.Text(result.display.Context).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					} else {
						paletteCommandLabel(result.display.Label, query)
						category := result.display.Category
						if result.recent {
							category = result.display.RecentCategory
						}
						ui.Text(strings.ToUpper(category)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					}
				})
				if !shortcutsOnly && result.display.Description != "" {
					ui.Text(result.display.Description).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
			if result.display.Shortcut != "" || !shortcutsOnly && result.display.Context != "" {
				ui.Column().Style(s.NoShrink(true), s.Align(s.End), s.Gap(3)).Children(func() {
					if result.display.Shortcut != "" {
						shortcutKeycaps(result.display.Shortcut)
					}
					if !shortcutsOnly && result.display.Context != "" {
						ui.Text(result.display.Context).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					}
				})
			}
		})
	})
	return item
}

func paletteCommandLabel(label, query string) {
	remaining := []rune(normalizePaletteText(query))
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(remaining) == 0 {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text))
		return
	}
	var spans []ui.Span
	var run strings.Builder
	var marked bool
	flush := func() {
		if run.Len() == 0 {
			return
		}
		span := ui.Span{Text: run.String()}
		if marked {
			span.Style = s.Of(s.Background(s.RGBA(0, 103, 198, .20)), s.Radius(2))
		}
		spans = append(spans, span)
		run.Reset()
	}
	for _, character := range label {
		match := false
		for _, normalized := range normalizePaletteText(string(character)) {
			if len(remaining) != 0 && normalized == remaining[0] {
				remaining = remaining[1:]
				match = true
			}
		}
		if match != marked {
			flush()
			marked = match
		}
		run.WriteRune(character)
	}
	flush()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(remaining) != 0 {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text))
		return
	}
	ui.Spans(spans).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text))
}

func dismissCommandPalette(state *CommandPaletteState, actions CommandPaletteActions) {
	if !state.Open {
		return
	}
	state.Open = false
	state.Query = ""
	state.optionsOpened = false
	state.inputFocused = false
	state.emission = paletteEmission{}
	state.resultViewport.reset()
	state.rejectedChoiceID = ""
	state.rejectedChoiceContext = paletteEmissionContext{}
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
	actions = actions[:min(len(actions), commandPaletteMaxResults)]
	seenIDs := make(map[string]struct{}, len(actions))
	duplicateIDs := make(map[string]struct{})
	for _, action := range actions {
		if action.ID == "" || !paletteFieldWithinLimit(action.ID) {
			continue
		}
		if _, exists := seenIDs[action.ID]; exists {
			duplicateIDs[action.ID] = struct{}{}
		} else {
			seenIDs[action.ID] = struct{}{}
		}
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
	for actionIndex, action := range actions {
		report.CommandCandidates++
		if action.Label == "" {
			continue
		}
		hasShortcut, shortcutEligibilityUnknown := true, false
		if shortcutsOnly {
			if !action.Enabled {
				continue
			}
			hasShortcut, shortcutEligibilityUnknown = actionHasShortcut(action)
			if !hasShortcut && !shortcutEligibilityUnknown {
				continue
			}
		}
		matchReport := paletteRenderReport{}
		match, score := commandMatch(needle, action, &matchReport)
		report.CoverageIncomplete = report.CoverageIncomplete || matchReport.CoverageIncomplete
		if shortcutEligibilityUnknown {
			report.CoverageIncomplete = true
		}
		validID := action.ID != "" && paletteFieldWithinLimit(action.ID)
		if !validID {
			if match || matchReport.CoverageIncomplete {
				report.InvalidIdentity = true
			}
			continue
		}
		if _, duplicate := duplicateIDs[action.ID]; duplicate {
			if match || matchReport.CoverageIncomplete {
				report.InvalidIdentity = true
			}
			continue
		}
		if !match || !hasShortcut {
			continue
		}
		recent := false
		if needle == "" && !shortcutsOnly {
			_, recent = recentOrder[action.ID]
		}
		display := buildPaletteActionDisplay(action, recent, shortcutsOnly, report)
		sortKey, sortClipped := normalizePaletteTextBounded(action.Label)
		results = append(results, paletteResult{
			actionIndex: actionIndex, id: strings.Clone(action.ID), enabled: action.Enabled,
			display: display, recent: recent, score: score,
			sortKey: sortKey, sortClipped: sortClipped,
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
		if left.enabled != right.enabled {
			return boolSort(left.enabled, right.enabled)
		}
		if left.sortClipped || right.sortClipped {
			report.CoverageIncomplete = true
		}
		if byLabel := strings.Compare(left.sortKey, right.sortKey); byLabel != 0 {
			return byLabel
		}
		return strings.Compare(left.id, right.id)
	})
	return results
}

func boolSort(left, right bool) int {
	if left {
		return -1
	}
	if right {
		return 1
	}
	return 0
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
	for index, field := range fields {
		normalized, clipped := normalizePaletteTextBounded(field)
		if clipped {
			report.CoverageIncomplete = true
		}
		if score, ok := subsequenceScoreNormalized(needleRunes, normalized); ok {
			if index == 0 && normalized == needle {
				// An exact label must rank before the same phrase in a description.
				score++
			}
			if !found || score > best {
				best, found = score, true
			}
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

func actionHasShortcut(action CommandAction) (bool, bool) {
	if action.Shortcut != "" {
		return true, false
	}
	for _, shortcut := range action.Shortcuts[:min(len(action.Shortcuts), commandPaletteMaxSearchTerms)] {
		if shortcut != "" {
			return true, false
		}
	}
	return false, len(action.Shortcuts) > commandPaletteMaxSearchTerms
}

func commandOptionID(id string) string { return "command:" + id }
func assetOptionID(id string) string   { return "asset:" + id }

func paletteResultCount(count int) string {
	if count == 1 {
		return "1 result"
	}
	return strconv.Itoa(count) + " results"
}
