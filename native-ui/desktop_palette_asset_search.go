package nativeui

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"loom/internal/service"
)

const paletteAssetDisplayLimit = 50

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
			assets, ids, total := rankPaletteAssets(rows, query)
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

func rankPaletteAssets(rows []service.LibraryRow, query string) ([]PaletteAsset, map[string]int64, int) {
	terms := nativeAssetSearchTokens(query)
	matched := make([]rankedPaletteAsset, 0, len(rows))
	for _, row := range rows {
		if row.ID <= 0 || row.Trashed {
			continue
		}
		if len(terms) == 0 {
			matched = append(matched, rankedPaletteAsset{row: row})
			continue
		}
		score, ok := scorePaletteAsset(row, terms)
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

func scorePaletteAsset(row service.LibraryRow, terms []string) (int, bool) {
	fields := []struct {
		value  string
		weight int
	}{
		{row.FileName, 16}, {row.FilePath, 12}, {row.PromptText, 8}, {strings.Join(row.Tags, " "), 10},
	}
	total := 0
	for _, term := range terms {
		best := 0
		for _, field := range fields {
			if score := scorePaletteAssetField(term, field.value, field.weight); score > best {
				best = score
			}
		}
		if best == 0 {
			return 0, false
		}
		total += best
	}
	return total, true
}

func scorePaletteAssetField(term, field string, weight int) int {
	normalized := normalizePaletteText(field)
	if normalized == "" {
		return 0
	}
	for _, token := range nativeAssetSearchTokens(normalized) {
		if token == term {
			return 120 + weight
		}
		if !containsASCIIDigit(term) && strings.HasPrefix(token, term) {
			return 95 + weight
		}
	}
	if pathFragmentMatch(normalized, term) {
		return 88 + weight
	}
	if len([]rune(term)) >= 5 {
		if score, ok := subsequenceScoreNormalized([]rune(term), normalized); ok {
			return 50 + weight + max(0, score)
		}
	}
	return 0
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
		if (!lastRuneDigit(term) || !unicode.IsDigit(before)) &&
			(!firstRuneDigit(term) || !unicode.IsDigit(after)) {
			return true
		}
		searchFrom = offset + 1
	}
	return false
}

func nativeAssetSearchTokens(value string) []string {
	normalized := normalizePaletteText(value)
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

func containsASCIIDigit(value string) bool {
	for _, character := range value {
		if unicode.IsDigit(character) {
			return true
		}
	}
	return false
}

func firstRuneDigit(value string) bool {
	for _, character := range value {
		return unicode.IsDigit(character)
	}
	return false
}

func lastRuneDigit(value string) bool {
	var last rune
	for _, character := range value {
		last = character
	}
	return unicode.IsDigit(last)
}
