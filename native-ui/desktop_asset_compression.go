package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

const compressAssetMenuAction = "compress-assets"
const assetCompressionSettingsPrefix = "image_tools.compress."

var assetCompressionKeys = [...]string{"mode", "format", "quality", "max_width", "max_height"}
var assetCompressionFormats = []string{"AVIF", "WebP", "JPEG", "PNG"}

type assetCompressionOptions struct {
	result, format string
	quality        float64
	width, height  int
}

type assetCompressionBatch struct {
	rows    []service.LibraryRow
	options assetCompressionOptions
}

type assetCompressionOutcome struct {
	compressed, failed int
	settingsFailed     bool
	affectedIDs        []int64
}

type assetCompressionDialog struct {
	source     *WorkspaceData
	generation uint64
	folder     *assetFolderView
	page       workspacePage
	drawer     bool
	targetID   int64 // Zero means the active selection from the command palette.
	rows       []service.LibraryRow
	options    assetCompressionOptions
	dimensions [2]string
	loading    bool
	commandID  uint64
	notice     string
}

func assetMenuCompressionRows(rows []service.LibraryRow) []service.LibraryRow {
	var targets []service.LibraryRow
	for _, row := range rows {
		if row.Trashed || row.Missing || row.FilePath == "" || row.SourceRevision <= 0 || row.SourceFingerprint == "" ||
			store.IsVideoFile(row.FilePath) || !service.InspectorCompressionSupported(row.FilePath) {
			continue
		}
		targets = append(targets, row)
	}
	return targets
}

func (d *Desktop) paletteCompressionRowsOnUI() []service.LibraryRow {
	if d.workspace == nil {
		return nil
	}
	if d.drawerOwnsAssetSelectionOnUI() {
		if ids := d.canvasDrawers.assetsSelection; len(ids) > 0 {
			return assetMenuCompressionRows(d.assetMenuRowsForSurfaceOnUI(ids[0], true))
		}
		return nil
	}
	if d.inspectorUsesAssetsSelectionOnUI() {
		return assetMenuCompressionRows(d.assetsForInspectorScopeOnUI(d.inspectorScopeOnUI()))
	}
	if d.page == assetsPage {
		return assetMenuCompressionRows(d.assetMenuRowsForSurfaceOnUI(d.selectedID, false))
	}
	if d.workspace.Canvas == nil || d.selectedID <= 0 && len(d.selectedCanvasIDs) == 0 {
		return nil
	}
	canvas := d.workspace.Canvas
	visible := make(map[int64]bool, len(canvas.Images))
	edit := normalizeCanvasMode(d.workspace.Mode) == string(workspaceToolbarEdit)
	var linked map[int64]bool
	if !edit {
		linked = linkedCanvasImageIDs(canvas.Relationships)
	}
	for _, image := range canvas.Images {
		visible[image.ID] = edit || linked[image.ID]
	}
	var rows []service.LibraryRow
	for _, id := range append([]int64{d.selectedID}, d.selectedCanvasIDs...) {
		if visible[id] {
			if row, ok := lightboxAsset(d.workspace, id); ok {
				rows = append(rows, row)
			}
		}
	}
	return assetMenuCompressionRows(rows)
}

func (s *assetCompressionDialog) current(d *Desktop) bool {
	if d.closed || d.workspace != s.source || d.generation != s.generation || d.assetFolder != s.folder {
		return false
	}
	if s.targetID == 0 {
		return d.page == s.page && d.inspectorUsesAssetsSelectionOnUI() == s.drawer
	}
	return d.assetsNavigatorSurfaceCurrentOnUI(s.drawer)
}

func (s *assetCompressionDialog) currentRows(d *Desktop) []service.LibraryRow {
	if s.targetID == 0 {
		return d.paletteCompressionRowsOnUI()
	}
	return assetMenuCompressionRows(d.assetMenuRowsForSurfaceOnUI(s.targetID, s.drawer))
}

func (d *Desktop) openAssetMenuCompressionOnUI(id int64, rows []service.LibraryRow, drawer bool) {
	if !d.assetLifecycleReadyOnUI() || d.competingTrashModalOnUI() || d.trashConfirmation != nil || len(rows) == 0 {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	state := &assetCompressionDialog{
		source: d.workspace, generation: d.generation, folder: d.assetFolder, page: d.page,
		drawer: drawer, targetID: id, rows: rows, loading: true,
		options: assetCompressionOptions{result: "Create compressed copy", format: "AVIF", quality: 60},
	}
	d.assetCompression = state
	path, defaults := d.workspace.Repository.Path, state.options
	go func() {
		defer done()
		options, err := loadAssetCompressionOptions(path, defaults)
		if err != nil {
			log.Printf("loom: load Assets compression settings: %v", err)
		}
		d.dispatch(state.generation, func() {
			if d.assetCompression != state || !state.current(d) {
				return
			}
			state.options, state.loading = options, false
			state.dimensions = [2]string{compressionDimensionText(options.width), compressionDimensionText(options.height)}
			if err != nil {
				state.notice = "Could not load compression settings. Review the defaults before compressing."
			}
		})
	}()
}

func loadAssetCompressionOptions(path string, defaults assetCompressionOptions) (assetCompressionOptions, error) {
	settings := &service.SettingsService{}
	var values [len(assetCompressionKeys)]string
	for i, key := range assetCompressionKeys {
		value, err := settings.Get(path, assetCompressionSettingsPrefix+key)
		if err != nil {
			return defaults, err
		}
		values[i] = value
	}
	options := defaults
	if values[0] == "replace" {
		options.result = "Replace original"
	}
	for _, format := range assetCompressionFormats {
		if strings.EqualFold(format, values[1]) {
			options.format = format
		}
	}
	if quality, err := strconv.Atoi(values[2]); err == nil && quality >= 1 && quality <= 100 {
		options.quality = float64(quality)
	}
	if width, err := strconv.Atoi(values[3]); err == nil && width > 0 && width <= 65535 {
		options.width = width
	}
	if height, err := strconv.Atoi(values[4]); err == nil && height > 0 && height <= 65535 {
		options.height = height
	}
	return options, nil
}

func (options assetCompressionOptions) replace() bool {
	return options.result == "Replace original"
}

func (options assetCompressionOptions) save(path string) error {
	mode := "copy"
	if options.replace() {
		mode = "replace"
	}
	values := [len(assetCompressionKeys)]string{
		mode, strings.ToLower(options.format), strconv.Itoa(int(options.quality)), compressionDimensionText(options.width), compressionDimensionText(options.height),
	}
	settings := &service.SettingsService{}
	for i, key := range assetCompressionKeys {
		if err := settings.Set(path, assetCompressionSettingsPrefix+key, values[i]); err != nil {
			return fmt.Errorf("save compression option %s: %w", key, err)
		}
	}
	return nil
}

func (options assetCompressionOptions) request() service.MediaTranscodeRequest {
	ext := "." + strings.ToLower(options.format)
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	return service.MediaTranscodeRequest{
		TargetExt: ext, Quality: int(options.quality), MaxWidth: options.width, MaxHeight: options.height,
	}
}

func compressionDimensionText(size int) string {
	if size == 0 {
		return ""
	}
	return strconv.Itoa(size)
}

func parseCompressionDimension(draft string) (int, bool) {
	if strings.TrimSpace(draft) == "" {
		return 0, true
	}
	value, err := strconv.Atoi(strings.TrimSpace(draft))
	return value, err == nil && value > 0 && value <= 65535
}

func compressionDimensionField(c *ui.Context, name string, draft *string, locked bool) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
		ui.Text(c, "Max "+name).FontSize(12)
		value, valid := parseCompressionDimension(*draft)
		field := ui.TextInput(c, draft).Label("Maximum " + name).Placeholder("Original").FillWidth().Height(32).
			Keyboard(ui.KeyboardNumber).Invalid(!valid).Disabled(locked)
		if valid && !locked {
			if field.Shortcut(0, ui.KeyUp) {
				*draft = compressionDimensionText(min(65535, value+1))
			} else if field.Shortcut(0, ui.KeyDown) {
				*draft = compressionDimensionText(max(0, value-1))
			}
		}
	})
}

func (d *Desktop) renderAssetMenuCompression(c *ui.Context) {
	state := d.assetCompression
	if state == nil {
		return
	}
	if !state.current(d) {
		d.assetCompression = nil
		return
	}
	running := state.commandID != 0
	locked := state.loading || running
	open := true
	dialog := ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		theme := c.Theme()
		width, height := c.Size()
		backdrop.Background(ui.RGBA(0, 0, 0, .20))
		panel.Label("Compress images").Width(min(512, max(0, width-32))).MaxHeight(max(0, height-32)).
			Padding(16).Gap(12).Radius(8).Background(canvasShellCard(theme)).Border(1, theme.Border).
			Shadow(0, 10, 24, 0, ui.RGBA(0, 0, 0, .22)).Children(func() {
			ui.Row(c).FillWidth().Height(28).Shrink(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Compress images").Role(ui.RoleHeading).FontSize(14).FontWeight(650)
				ui.Spacer(c).Grow(1)
				close := ui.ButtonBase(c).Label("Close operation").Disabled(running).Height(28).Padding(0, 9).Radius(4)
				if close.Hovered() {
					close.Background(theme.SurfaceHover)
				}
				close.Children(func() { ui.Text(c, "Close").FontSize(12) })
				if close.Clicked() {
					open = false
				}
			})
			ui.Scroll(c).FillWidth().MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					noun := "assets"
					if len(state.rows) == 1 {
						noun = "asset"
					}
					ui.Textf(c, "%d %s selected", len(state.rows), noun).FontSize(12).TextColor(theme.TextMuted)
					choice := func(title, label string, value *string, options []string) {
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Text(c, title).FontSize(12)
							ui.Select(c, value, options).Label(label).FillWidth().Height(32).Radius(4).Disabled(locked)
						})
					}
					choice("Result", "Compression result", &state.options.result, []string{"Create compressed copy", "Replace original"})
					choice("Format", "Compression format", &state.options.format, assetCompressionFormats)
					ui.Column(c).Gap(4).FillWidth().Children(func() {
						ui.Textf(c, "Quality: %d", int(state.options.quality)).FontSize(12)
						ui.Slider(c, &state.options.quality, 1, 100).Label("Compression quality").Disabled(locked)
					})
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						compressionDimensionField(c, "width", &state.dimensions[0], locked)
						compressionDimensionField(c, "height", &state.dimensions[1], locked)
					})
					if state.options.replace() {
						ui.Text(c, "Replacement keeps the asset ID and can be undone.").FontSize(12).TextColor(theme.TextMuted).Wrap()
					}
					if state.notice != "" {
						ui.Text(c, state.notice).Role(ui.RoleStatus).FontSize(12).Wrap()
					}
					label := "Compress"
					if state.options.replace() {
						label = "Replace originals"
						if len(state.rows) == 1 {
							label = "Replace original"
						}
					}
					if running {
						label = "Compressing…"
					}
					button := ui.ButtonBase(c).Label(label).FillWidth().Height(36).Center().Radius(4).
						Background(theme.Accent).Disabled(locked || len(state.rows) == 0 || !d.assetLifecycleReadyOnUI())
					button.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(650).TextColor(theme.AccentText) })
					if button.Clicked() {
						d.startAssetMenuCompressionOnUI(state)
					}
				})
			})
		})
	})
	if !running && (!open || dialog.Dismissed()) {
		d.assetCompression = nil
	}
}

func (d *Desktop) startAssetMenuCompressionOnUI(state *assetCompressionDialog) {
	if d.assetCompression != state || !state.current(d) || state.loading || state.commandID != 0 || !d.assetLifecycleReadyOnUI() {
		return
	}
	width, widthOK := parseCompressionDimension(state.dimensions[0])
	height, heightOK := parseCompressionDimension(state.dimensions[1])
	if !widthOK || !heightOK {
		state.notice = "Enter a whole size from 1 to 65535, or leave it blank to keep the original."
		return
	}
	rows := state.currentRows(d)
	if len(rows) == 0 || !slices.EqualFunc(rows, state.rows, func(left, right service.LibraryRow) bool {
		return left.ID == right.ID && left.FilePath == right.FilePath && left.SourceRevision == right.SourceRevision &&
			left.SourceFingerprint == right.SourceFingerprint
	}) {
		state.notice = "The selected files changed. Close this dialog and select them again."
		return
	}
	for _, row := range rows {
		if state.options.replace() && !service.InspectorReplacementSupported(row.FilePath) {
			state.notice = "One or more files cannot be replaced. Choose Create compressed copy."
			return
		}
	}
	ids := make([]int64, 0, len(rows))
	known := map[int64]bool{}
	if d.workspace.Canvas != nil {
		for _, image := range d.workspace.Canvas.Images {
			known[image.ID] = true
		}
	}
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	state.options.width, state.options.height = width, height
	state.notice = ""
	d.submitAssetLifecycleOnUI(&assetLifecycleRequest{
		source: d.workspace, action: compressAssetMenuAction, ids: ids, knownCanvasIDs: known,
		compression: &assetCompressionBatch{rows: rows, options: state.options},
	})
	state.commandID = d.assetLifecycleCommandID
	if state.commandID == 0 {
		state.notice = "Could not start compression. Try again."
	}
}

func runAssetCompressionBatch(path string, batch *assetCompressionBatch) (*assetCompressionOutcome, error) {
	result := &assetCompressionOutcome{}
	if err := batch.options.save(path); err != nil {
		result.settingsFailed = true
		return result, err
	}
	var failures []error
	for _, row := range batch.rows {
		ids, err := service.CompressInspectorMedia(context.Background(), path, row, batch.options.request(), batch.options.replace())
		if err != nil {
			result.failed++
			failures = append(failures, fmt.Errorf("compress asset %d: %w", row.ID, err))
		} else {
			result.compressed++
			result.affectedIDs = append(result.affectedIDs, ids...)
		}
	}
	return result, errors.Join(failures...)
}

func (d *Desktop) finishAssetMenuCompressionOnUI(slot currentCommandOutcome, result *desktopRescanPayload) {
	state := d.assetCompression
	if state == nil || state.commandID != slot.ID || !state.current(d) {
		return
	}
	state.commandID = 0
	if result == nil {
		state.notice = "Could not compress the assets. Try again."
		return
	}
	compression := result.assetCompression
	switch {
	case compression == nil:
		state.notice = "Could not compress the assets. Try again."
	case compression.settingsFailed:
		state.notice = "Could not save compression settings. No files changed."
	default:
		state.notice = fmt.Sprintf("%d compressed", compression.compressed)
		if compression.failed != 0 {
			state.notice += fmt.Sprintf(", %d failed. Check FFmpeg, the original files, and available space.", compression.failed)
		}
		if result.lifecycleCatalog == nil {
			state.notice += ". Refresh the repository to see the results."
		}
		// An in-place replacement changes the source fingerprint. A second
		// run must use a fresh snapshot, never the prior source identity.
		if state.options.replace() && compression.compressed > 0 {
			state.rows = state.currentRows(d)
		}
	}
}

func syncAssetCompressionFolder(folder *assetFolderView, root string, ids []int64, catalog *assetLifecycleCatalog) {
	changed := make(map[int64]service.LibraryRow, len(ids))
	for _, id := range ids {
		changed[id] = service.LibraryRow{}
	}
	for _, rows := range [][]service.LibraryRow{catalog.active, catalog.archived} {
		for _, row := range rows {
			if _, affected := changed[row.ID]; affected {
				changed[row.ID] = row
			}
		}
	}
	parent := filepath.Join(root, folder.path)
	removed := make(map[int64]bool)
	for i, old := range folder.rows {
		if row, affected := changed[old.ID]; affected {
			if row.ID == 0 || filepath.Dir(row.FilePath) != parent {
				removed[old.ID] = true
			} else {
				folder.rows[i] = row
			}
			delete(changed, old.ID)
		}
	}
	folder.rows = slices.DeleteFunc(folder.rows, func(row service.LibraryRow) bool { return removed[row.ID] })
	folder.deck = slices.DeleteFunc(folder.deck, func(id int64) bool { return removed[id] })
	for _, id := range ids {
		if row := changed[id]; row.ID != 0 && filepath.Dir(row.FilePath) == parent {
			folder.rows = append(folder.rows, row)
			folder.deck = append(folder.deck, row.ID)
		}
	}
}
