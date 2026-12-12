package nativeui

import (
	"context"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"loom/internal/service"
)

const paletteAssetDisplayLimit = 50
const paletteAssetMaxFuzzyDistance = 6

type paletteAssetSearchState struct {
	requestID       uint64
	repository      string
	query           string
	generation      uint64
	contextRevision uint64
	loading         bool
	loaded          bool
	errorText       string
	rows            []service.LibraryRow
	assets          []PaletteAsset
	assetIDs        map[string]int64
	total           int
	cancel          context.CancelFunc
}

type paletteAssetSearchLoader func(context.Context, string, service.LibraryQuery) ([]service.LibraryRow, error)

func (d *Desktop) syncPaletteAssetSearchOnUI(query string) {
	if d.workspace == nil || !d.palette.Open || d.closed {
		d.cancelPaletteAssetSearchOnUI(false)
		return
	}
	repository, generation, revision := d.workspace.Repository.Path, d.generation, d.paletteContextRevision
	state := &d.paletteAssetSearch
	if state.repository != repository || state.generation != generation {
		d.cancelPaletteAssetSearchOnUI(true)
		*state = paletteAssetSearchState{repository: repository, generation: generation}
	}
	if state.query == query && state.contextRevision == revision && (state.loading || state.loaded) {
		return
	}
	loadCachedRows := state.loaded && state.rows != nil
	var cached []service.LibraryRow
	if loadCachedRows {
		cached = cloneLibraryRows(state.rows)
	}
	d.cancelPaletteAssetSearchOnUI(false)
	state = &d.paletteAssetSearch
	state.requestID++
	requestID := state.requestID
	state.repository, state.query = repository, query
	state.generation, state.contextRevision = generation, revision
	state.loading, state.loaded, state.errorText = true, false, ""
	state.assets, state.assetIDs, state.total = nil, nil, 0
	if d.dispatcher == nil {
		state.loading = false
		state.errorText = "Asset search is unavailable in this window."
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	state.cancel = cancel
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		cancel()
		state.loading = false
		state.errorText = "Asset search is shutting down."
		return
	}
	dispatcher := d.dispatcher
	loader := d.paletteAssetSearchLoad
	if loader == nil {
		loader = service.ListImagesContext
	}
	go func() {
		defer workDone()
		rows := cached
		var err error
		if !loadCachedRows {
			rows, err = loader(ctx, repository, service.LibraryQuery{Status: "all"})
		}
		if err == nil && ctx.Err() == nil {
			assets, ids, total := rankPaletteAssets(rows, query, repository)
			dispatcher.Dispatch(func() {
				d.runOnUI(func() {
					d.finishPaletteAssetSearchOnUI(requestID, repository, generation, revision, query, rows, assets, ids, total, err)
				})
			})
			return
		}
		if ctx.Err() != nil {
			return
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				d.finishPaletteAssetSearchOnUI(requestID, repository, generation, revision, query, nil, nil, nil, 0, err)
			})
		})
	}()
}

func (d *Desktop) finishPaletteAssetSearchOnUI(
	requestID uint64,
	repository string,
	generation, revision uint64,
	query string,
	rows []service.LibraryRow,
	assets []PaletteAsset,
	assetIDs map[string]int64,
	total int,
	err error,
) {
	state := &d.paletteAssetSearch
	if d.closed || !d.palette.Open || d.workspace == nil || d.workspace.Repository.Path != repository ||
		d.generation != generation || d.paletteContextRevision != revision ||
		!strings.HasPrefix(strings.TrimSpace(d.palette.Query), "@") ||
		paletteQuery(d.palette.Query) != query || state.requestID != requestID || state.repository != repository ||
		state.query != query || state.contextRevision != revision {
		return
	}
	state.cancel = nil
	state.loading = false
	state.loaded = true
	state.errorText = ""
	if err != nil {
		state.errorText = err.Error()
		state.assets, state.assetIDs, state.total = nil, nil, 0
	} else {
		state.rows = cloneLibraryRows(rows)
		state.assets, state.assetIDs, state.total = assets, assetIDs, total
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) cancelPaletteAssetSearchOnUI(clearRows bool) {
	state := &d.paletteAssetSearch
	if state.cancel != nil {
		state.cancel()
		state.cancel = nil
		state.requestID++
	}
	state.loading = false
	if clearRows {
		state.repository, state.query = "", ""
		state.assets, state.assetIDs, state.total = nil, nil, 0
		state.generation, state.contextRevision = 0, 0
		state.loaded, state.errorText, state.rows = false, "", nil
	}
}

func (d *Desktop) retryPaletteAssetSearchOnUI() {
	d.cancelPaletteAssetSearchOnUI(false)
	d.paletteAssetSearch.loaded = false
	d.paletteAssetSearch.rows = nil
	d.syncPaletteAssetSearchOnUI(paletteQuery(d.palette.Query))
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func cloneLibraryRows(rows []service.LibraryRow) []service.LibraryRow {
	copyRows := make([]service.LibraryRow, len(rows))
	copy(copyRows, rows)
	for index := range copyRows {
		copyRows[index].Tags = append([]string(nil), rows[index].Tags...)
	}
	return copyRows
}

type rankedPaletteAsset struct {
	row   service.LibraryRow
	score int
}

type paletteAssetSearchField struct {
	normalized string
	tokens     []string
	weight     int
}

func rankPaletteAssets(rows []service.LibraryRow, query, repositoryPath string) ([]PaletteAsset, map[string]int64, int) {
	query = strings.TrimSpace(query)
	absolute := filepath.IsAbs(query)
	var terms []string
	if absolute {
		if repositoryRelativeAssetPath(repositoryPath, query) == "" {
			return nil, map[string]int64{}, 0
		}
	} else {
		terms = nativeAssetSearchTokens(query)
		if query != "" && len(terms) == 0 {
			return nil, map[string]int64{}, 0
		}
	}
	matched := make([]rankedPaletteAsset, 0, len(rows))
	for _, row := range rows {
		if row.ID <= 0 || row.Trashed {
			continue
		}
		if absolute {
			// Compare registered paths lexically; the pasted path is not a file to open.
			relative, err := filepath.Rel(query, row.FilePath)
			if err != nil || relative != "." {
				continue
			}
		}
		if len(terms) == 0 {
			matched = append(matched, rankedPaletteAsset{row: row})
			continue
		}
		score, ok := scorePaletteAsset(row, terms, repositoryPath)
		if ok {
			matched = append(matched, rankedPaletteAsset{row: row, score: score})
		}
	}
	total := len(matched)
	if len(terms) > 0 {
		sort.SliceStable(matched, func(left, right int) bool {
			if matched[left].score != matched[right].score {
				return matched[left].score > matched[right].score
			}
			return matched[left].row.ID < matched[right].row.ID
		})
	}
	shown := matched[:min(total, paletteAssetDisplayLimit)]
	assets := make([]PaletteAsset, 0, len(shown))
	ids := make(map[string]int64, len(shown))
	for _, item := range shown {
		id := strconv.FormatInt(item.row.ID, 10)
		assets = append(assets, PaletteAsset{
			ID: id, FileName: item.row.FileName, FilePath: item.row.FilePath,
			Tags: append([]string(nil), item.row.Tags...),
		})
		ids[id] = item.row.ID
	}
	return assets, ids, total
}

func scorePaletteAsset(row service.LibraryRow, terms []string, repositoryPath string) (int, bool) {
	relativePath := repositoryRelativeAssetPath(repositoryPath, row.FilePath)
	fields := [...]paletteAssetSearchField{
		newPaletteAssetSearchField(row.FileName, 16),
		newPaletteAssetSearchField(relativePath, 12),
		newPaletteAssetSearchField(row.PromptText, 8),
		newPaletteAssetSearchField(strings.Join(row.Tags, " "), 10),
	}
	total := 0
	for _, term := range terms {
		best := 0
		for _, field := range fields {
			if score := scorePaletteAssetField(term, field); score > best {
				best = score
			}
		}
		if pathFragmentMatch(fields[1].normalized, term) {
			best = max(best, 88+12)
		}
		if best == 0 {
			return 0, false
		}
		total += best
	}
	return total, true
}

func newPaletteAssetSearchField(value string, weight int) paletteAssetSearchField {
	normalized := normalizePaletteSearchText(value)
	return paletteAssetSearchField{
		normalized: normalized,
		tokens:     assetSearchTokensFromNormalized(normalized),
		weight:     weight,
	}
}

func scorePaletteAssetField(term string, field paletteAssetSearchField) int {
	if field.normalized == "" {
		return 0
	}
	for _, token := range field.tokens {
		if token == term {
			return 120 + field.weight
		}
		if !containsASCIIDigit(term) && strings.HasPrefix(token, term) {
			return 95 + field.weight
		}
		if !containsASCIIDigit(term) && len([]rune(term)) >= 5 && fuzzyAssetTokenMatch(term, token) {
			return 65 + field.weight
		}
	}
	return 0
}

func fuzzyAssetTokenMatch(term, candidate string) bool {
	queryRunes, candidateRunes := []rune(term), []rune(candidate)
	maxDistance := min(paletteAssetMaxFuzzyDistance, (len(queryRunes)+2)/5)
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
	return assetSearchTokensFromNormalized(normalizePaletteSearchText(value))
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

func normalizePaletteSearchText(value string) string {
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
