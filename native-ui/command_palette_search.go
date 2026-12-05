package nativeui

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/unicode/norm"
)

const commandPaletteMaxInputUTF16 = 256
const commandPaletteMaxResults = 128
const commandPaletteMaxFieldRunes = 1024

type paletteResult struct {
	CommandAction
	recent bool
	score  int
}

type paletteGroup struct {
	Category string
	Results  []paletteResult
}

func renderCommandOption(c *ui.Context, combobox ui.ComboboxParts, result paletteResult) {
	theme := c.Theme()
	item := combobox.Item(commandOptionID(result.ID)).FillWidth().Padding(9, 10).Label(paletteDisplayText(result.Label))
	if item.Highlighted() {
		item.Background(theme.Selection)
	}
	item.Disabled(!result.Enabled).Children(func() {
		ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, paletteDisplayText(result.Label)).FontSize(13).FontWeight(600).TextColor(theme.Text)
					if result.recent {
						ui.Text(c, "Recent · "+paletteDisplayText(result.Category)).FontSize(10).TextColor(theme.TextMuted)
					} else {
						ui.Text(c, paletteDisplayText(result.Category)).FontSize(10).TextColor(theme.TextMuted)
					}
				})
				description := result.Description
				if !result.Enabled && result.DisabledReason != "" {
					description = result.DisabledReason
				}
				if description != "" {
					ui.Text(c, paletteDisplayText(description)).FontSize(11).TextColor(theme.TextMuted)
				}
			})
			shortcut := result.Shortcut
			if shortcut == "" && len(result.Shortcuts) > 0 {
				shortcut = result.Shortcuts[0]
			}
			if shortcut != "" {
				ui.Text(c, paletteDisplayText(shortcut)).FontSize(10).TextColor(theme.TextMuted)
			}
			if result.Context != "" {
				ui.Text(c, paletteDisplayText(result.Context)).FontSize(10).TextColor(theme.TextMuted)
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

func paletteResults(actions []CommandAction, recentIDs []string, query string, shortcutsOnly bool) []paletteResult {
	needle := paletteQuery(query)
	recentIDs = recentIDs[:min(len(recentIDs), commandPaletteMaxResults)]
	recentOrder := make(map[string]int, len(recentIDs))
	for index, id := range recentIDs {
		if !paletteFieldWithinLimit(id) {
			continue
		}
		if _, exists := recentOrder[id]; !exists {
			recentOrder[id] = index
		}
	}
	results := make([]paletteResult, 0, min(len(actions), commandPaletteMaxResults))
	for _, action := range actions[:min(len(actions), commandPaletteMaxResults)] {
		if action.ID == "" || !paletteFieldWithinLimit(action.ID) || action.Label == "" || shortcutsOnly && (!action.Enabled || !actionHasShortcut(action)) {
			continue
		}
		match, score := commandMatch(needle, action)
		if !match {
			continue
		}
		recent := !shortcutsOnly
		if recent {
			_, recent = recentOrder[action.ID]
		}
		results = append(results, paletteResult{CommandAction: action, recent: recent, score: score})
	}
	slices.SortStableFunc(results, func(left, right paletteResult) int {
		if needle == "" && left.recent != right.recent {
			if left.recent {
				return -1
			}
			return 1
		}
		if needle == "" && left.recent {
			return recentOrder[left.ID] - recentOrder[right.ID]
		}
		if left.score != right.score {
			return right.score - left.score
		}
		return strings.Compare(normalizePaletteText(left.Label), normalizePaletteText(right.Label))
	})
	return results
}

func groupPaletteResults(results []paletteResult) []paletteGroup {
	groups := make([]paletteGroup, 0)
	groupIndex := make(map[string]int)
	for _, result := range results {
		category := paletteDisplayText(result.Category)
		if category == "" {
			category = "Other"
		}
		if index, exists := groupIndex[category]; exists {
			groups[index].Results = append(groups[index].Results, result)
			continue
		}
		groupIndex[category] = len(groups)
		groups = append(groups, paletteGroup{Category: category, Results: []paletteResult{result}})
	}
	return groups
}

func commandMatch(query string, action CommandAction) (bool, int) {
	needle := normalizePaletteText(query)
	if needle == "" {
		return true, 0
	}
	fields := []string{action.Label, action.Description, action.Category, action.Shortcut, action.Context}
	fields = append(fields, action.Shortcuts[:min(len(action.Shortcuts), 16)]...)
	fields = append(fields, action.Aliases[:min(len(action.Aliases), 16)]...)
	best, found := 0, false
	for _, field := range fields {
		if score, ok := subsequenceScore(needle, field); ok && (!found || score > best) {
			best, found = score, true
		}
	}
	return found, best
}

func subsequenceScore(query, value string) (int, bool) {
	needle := []rune(normalizePaletteText(query))
	haystack := []rune(normalizePaletteText(value))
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
	if strings.HasPrefix(normalizePaletteText(value), string(needle)) {
		score += 20
	}
	return score, true
}

func normalizePaletteText(value string) string {
	value = limitPaletteRunes(value, commandPaletteMaxFieldRunes)
	decomposed := norm.NFKD.String(strings.ToLower(value))
	var normalized strings.Builder
	for _, character := range decomposed {
		if !unicode.Is(unicode.Mn, character) {
			normalized.WriteRune(character)
		}
	}
	return normalized.String()
}

func paletteDisplayText(value string) string {
	return limitPaletteRunes(value, commandPaletteMaxFieldRunes)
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
	count := 0
	for range value {
		count++
		if count > commandPaletteMaxFieldRunes {
			return false
		}
	}
	return true
}

func boundedPaletteAssets(assets []PaletteAsset) []PaletteAsset {
	assets = assets[:min(len(assets), commandPaletteMaxResults)]
	bounded := make([]PaletteAsset, 0, len(assets))
	for _, asset := range assets {
		if asset.ID == "" || !paletteFieldWithinLimit(asset.ID) {
			continue
		}
		bounded = append(bounded, asset)
	}
	return bounded
}

func limitPaletteRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	count := 0
	for index := range value {
		if count == limit {
			return value[:index]
		}
		count++
	}
	return value
}

func boundedPaletteTags(tags []string) string {
	var joined strings.Builder
	remaining, count := commandPaletteMaxFieldRunes, 0
	for _, tag := range tags {
		if count == 16 || remaining == 0 {
			break
		}
		if count > 0 {
			if remaining < len([]rune(" · ")) {
				break
			}
			joined.WriteString(" · ")
			remaining -= len([]rune(" · "))
		}
		bounded := limitPaletteRunes(tag, remaining)
		joined.WriteString(bounded)
		remaining -= len([]rune(bounded))
		count++
		if len(tag) > len(bounded) {
			break
		}
	}
	return joined.String()
}

func actionHasShortcut(action CommandAction) bool {
	return action.Shortcut != "" || len(action.Shortcuts) > 0
}

func commandOptionID(id string) string { return "command:" + id }
func assetOptionID(id string) string   { return "asset:" + id }

func paletteResultCount(count int) string {
	if count == 1 {
		return "1 result"
	}
	return strconv.Itoa(count) + " results"
}
