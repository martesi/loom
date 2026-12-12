package nativeui

import "github.com/egoist/mygo/ui"

const (
	paletteCommandResultRowHeight = float32(56)
	// Asset rows stack a filename, path, and optional tags inside their padding.
	paletteAssetResultRowHeight = float32(84)
	paletteChromeHeight         = float32(106)
)

type paletteResultLayout struct {
	listHeight  float32
	panelHeight float32
	statusRows  int
}

func paletteResultLayoutFor(snapshot paletteSnapshot, data CommandPaletteData, ownerCurrent bool) paletteResultLayout {
	layoutRows := max(1, snapshot.resultCount)
	if !snapshot.assetMode && data.ShortcutsOnly {
		layoutRows += len(snapshot.commandGroups)
	}
	rowHeight := paletteCommandResultRowHeight
	if snapshot.assetMode {
		rowHeight = paletteAssetResultRowHeight
	}
	listHeight := float32(layoutRows)*rowHeight + 12

	statusRows := 0
	if snapshot.queryTooLong || snapshot.assetMode && snapshot.assetState != paletteAssetsReady {
		statusRows++
	}
	if snapshot.assetMode && snapshot.activeAssetsOnly {
		statusRows++
	}
	if snapshot.report.CoverageIncomplete {
		statusRows++
	}
	if snapshot.report.DetailsTruncated {
		statusRows++
	}
	if snapshot.report.InvalidIdentity {
		statusRows++
	}
	if snapshot.commandError != "" || snapshot.assetError != "" {
		statusRows++
	}
	if snapshot.report.DiagnosticTruncated {
		statusRows++
	}
	if snapshot.noMatchText != "" {
		listHeight = max(listHeight, 80)
	}
	if !ownerCurrent {
		statusRows++
	}
	return paletteResultLayout{
		listHeight: listHeight, panelHeight: listHeight + paletteChromeHeight + float32(statusRows)*24,
		statusRows: statusRows,
	}
}

type paletteResultViewportState struct {
	scroll      *ui.ScrollState
	query       string
	assetMode   bool
	initialized bool
}

func (state *paletteResultViewportState) sync(query string, assetMode bool) {
	if state.scroll == nil {
		state.scroll = ui.NewScrollState()
	}
	if state.initialized && state.query == query && state.assetMode == assetMode {
		return
	}
	state.scroll.ScrollTo(0, 0)
	state.query, state.assetMode, state.initialized = query, assetMode, true
}

func (state *paletteResultViewportState) reset() {
	if state.scroll != nil {
		state.scroll = ui.NewScrollState()
	}
	state.query, state.assetMode, state.initialized = "", false, false
}
