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
	result, format         string
	quality, width, height float64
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
	drawer     bool
	targetID   int64
	rows       []service.LibraryRow
	options    assetCompressionOptions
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

func (s *assetCompressionDialog) current(d *Desktop) bool {
	return d.workspace == s.source && d.generation == s.generation && d.assetsNavigatorSurfaceCurrentOnUI(s.drawer) && d.assetFolder == s.folder && !d.closed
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
		source: d.workspace, generation: d.generation, folder: d.assetFolder, drawer: drawer, targetID: id, rows: rows, loading: true,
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
		options.width = float64(width)
	}
	if height, err := strconv.Atoi(values[4]); err == nil && height > 0 && height <= 65535 {
		options.height = float64(height)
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
	dimension := func(size float64) string {
		if size == 0 {
			return ""
		}
		return strconv.Itoa(int(size))
	}
	values := [len(assetCompressionKeys)]string{
		mode, strings.ToLower(options.format), strconv.Itoa(int(options.quality)), dimension(options.width), dimension(options.height),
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
		TargetExt: ext, Quality: int(options.quality), MaxWidth: int(options.width), MaxHeight: int(options.height),
	}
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
	dialog := ui.Modal(c, &open, func() {
		theme := c.Theme()
		ui.Scroll(c).Width(380).MaxWidth(380).MaxHeight(430).Children(func() {
			ui.Column(c).FillWidth().Gap(10).Padding(8).Children(func() {
				ui.Text(c, "Compress images").FontSize(18).FontWeight(650)
				noun := "assets"
				if len(state.rows) == 1 {
					noun = "asset"
				}
				ui.Textf(c, "%d %s selected", len(state.rows), noun)
				ui.Select(c, &state.options.result, []string{"Create compressed copy", "Replace original"}).
					Label("Compression result").Disabled(locked)
				ui.Select(c, &state.options.format, assetCompressionFormats).
					Label("Compression format").Disabled(locked)
				ui.Textf(c, "Quality: %d", int(state.options.quality))
				ui.Slider(c, &state.options.quality, 1, 100).Label("Compression quality").Disabled(locked)
				ui.Field(c, "Maximum width (0 keeps original)", func() {
					ui.NumberInput(c, &state.options.width, 0, 65535, 1).Label("Maximum width").Disabled(locked)
				})
				ui.Field(c, "Maximum height (0 keeps original)", func() {
					ui.NumberInput(c, &state.options.height, 0, 65535, 1).Label("Maximum height").Disabled(locked)
				})
				if state.options.replace() {
					ui.Text(c, "Replacement keeps each asset ID. Use Undo to restore the originals.").TextColor(theme.TextMuted).Wrap()
				}
				if state.notice != "" {
					ui.Text(c, state.notice).Role(ui.RoleStatus).Wrap()
				}
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, "Close").Label("Close operation").Disabled(running).Clicked() {
						open = false
					}
					label := "Compress"
					if running {
						label = "Compressing…"
					}
					if ui.Button(c, label).Disabled(locked || len(state.rows) == 0 || !d.assetLifecycleReadyOnUI()).Clicked() {
						d.startAssetMenuCompressionOnUI(state)
					}
				})
			})
		})
	})
	dialog.Label("Compress images")
	if !running && (!open || dialog.Dismissed()) {
		d.assetCompression = nil
	}
}

func (d *Desktop) startAssetMenuCompressionOnUI(state *assetCompressionDialog) {
	if d.assetCompression != state || !state.current(d) || state.loading || state.commandID != 0 || !d.assetLifecycleReadyOnUI() {
		return
	}
	rows := assetMenuCompressionRows(d.assetMenuRowsForSurfaceOnUI(state.targetID, state.drawer))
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
			state.rows = assetMenuCompressionRows(d.assetMenuRowsForSurfaceOnUI(state.targetID, state.drawer))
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
