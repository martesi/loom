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

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

const compressAssetMenuAction = "compress-assets"
const compressionFailureTitle = "Compression failed"
const assetCompressionSettingsPrefix = "image_tools.compress."

var assetCompressionKeys = [...]string{"mode", "format", "quality", "max_width", "max_height"}
var assetCompressionFormats = []string{"AVIF", "WebP", "JPEG", "PNG"}

type assetCompressionOptions struct {
	result, format string
	copyAction     service.CompressionCopyAction
	quality        float64
	width, height  int
}

type assetCompressionBatch struct {
	rows     []service.LibraryRow
	options  assetCompressionOptions
	plans    []service.CompressionCopyTarget
	actions  []service.CompressionCopyAction
	remember service.CompressionCopyAction
}

type assetCompressionOutcome struct {
	compressed, failed, skipped int
	remembered                  service.CompressionCopyAction
	settingsFailed              bool
	conflictFailed              bool
	refreshFailed               bool
	affectedIDs                 []int64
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
	plans      []service.CompressionCopyTarget
	actions    []service.CompressionCopyAction
	conflict   int
	remember   service.CompressionCopyAction
	planCancel context.CancelFunc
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
				d.showWorkspaceActionFailureOnUI(compressionFailureTitle,
					"Saved compression settings couldn’t be loaded. Review the defaults before compressing.")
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
	copyAction, err := settings.Get(path, service.CompressionCopyActionSetting)
	if err != nil {
		return defaults, err
	}
	options := defaults
	options.copyAction = service.ParseCompressionCopyAction(copyAction)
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

func compressionDimensionField(name string, draft *string, locked bool) {
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
		ui.Text("Max " + name).Style(style.FontSize(12))
		value := ui.NewSignal(*draft)
		field := ui.TextInput(value).Placeholder("Original").Keyboard(ui.KeyboardNumber)
		field.OnChange(func() { *draft = value.Peek() }).Label("Maximum "+name).
			Style(style.Width(style.Fill), style.Height(32)).
			Invalid(func() bool { _, valid := parseCompressionDimension(value.Get()); return !valid }).Disabled(locked)
		for key, step := range map[ui.Key]int{ui.KeyUp: 1, ui.KeyDown: -1} {
			field.OnShortcut(0, key, func() {
				if n, valid := parseCompressionDimension(value.Peek()); valid && !locked {
					*draft = compressionDimensionText(max(0, min(65535, n+step)))
					value.Set(*draft)
				}
			})
		}
	})
}

func (d *Desktop) renderAssetMenuCompression(read func() assetDialogsPresentation) {
	c := ui.Current()
	state := d.assetCompression
	if state == nil {
		return
	}
	if !state.current(d) {
		state.cancelCopyPlanning()
		d.assetCompression = nil
		return
	}
	view := func() struct {
		locked, running bool
		options         assetCompressionOptions
		notice          string
	} {
		v := read()
		return struct {
			locked, running bool
			options         assetCompressionOptions
			notice          string
		}{v.compressBusy, state.commandID != 0 || state.planCancel != nil, v.compression, v.compressNotice}
	}
	open := ui.NewSignal(true)
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		width := func() float32 { return min(512, max(0, c.Size().Get().Width-32)) }
		height := func() float32 { return max(0, c.Size().Get().Height-32) }
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, .20)))
		panel.Label("Compress images").Style(style.Width(width), style.MaxHeight(height), style.Padding(16), style.Gap(12), style.Radius(8), style.Background(func() style.Color { return canvasShellCard(c.Theme()) }), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 10, Blur: 24, Color: style.RGBA(0, 0, 0, .22)})).
			OnKey(func(event ui.KeyEvent) bool {
				return d.currentWorkspaceRevealNotice().title == compressionFailureTitle && d.workspaceActionNoticeKey(event)
			}).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Height(28), style.NoShrink(true), style.Align(style.Center)).Children(func() {
				ui.Text("Compress images").Role(ui.RoleHeading).Style(style.FontSize(14), style.FontWeight(650))
				ui.Spacer().Style(style.Grow(1))
				close := ui.ButtonBase().Label("Close operation").Disabled(func() bool { return view().running }).Style(style.Height(28), style.Padding(0, 9), style.Radius(4))
				close.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
				close.Children(func() { ui.Text("Close").Style(style.FontSize(12)) })
				close.OnClick(func() {
					open.Set(false)
				})
			})
			ui.ScrollView().Style(style.Width(style.Fill), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
					ui.DynamicOn(func() assetCompressionForm {
						v := read()
						return assetCompressionForm{locked: v.compressBusy, conflict: v.compressConflict}
					}, func(form assetCompressionForm) {
						if form.conflict != "" {
							d.renderCompressionCopyConflict(state, form.conflict)
							return
						}
						locked := form.locked
						noun := "assets"
						if len(state.rows) == 1 {
							noun = "asset"
						}
						ui.Textf("%d %s selected", len(state.rows), noun).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						choice := func(title, label string, value *string, options []string) {
							ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
								ui.Text(title).Style(style.FontSize(12))
								selected := ui.NewSignal(*value)
								ui.Select(selected, options).OnChange(func() {
									d.runOnUI(func() { *value = selected.Peek() })
								}).Label(label).Style(style.Width(style.Fill), style.Height(32), style.Radius(4)).Disabled(locked)
							})
						}
						choice("Result", "Compression result", &state.options.result, []string{"Create compressed copy", "Replace original"})
						choice("Format", "Compression format", &state.options.format, assetCompressionFormats)
						ui.Column().Style(style.Gap(4), style.Width(style.Fill)).Children(func() {
							quality := ui.NewSignal(state.options.quality)
							ui.Text(func() string { return fmt.Sprintf("Quality: %d", int(quality.Get())) }).Style(style.FontSize(12))
							ui.Slider(quality, 1, 100).OnChange(func() { state.options.quality = quality.Peek() }).Label("Compression quality").Disabled(locked)
						})
						ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
							compressionDimensionField("width", &state.dimensions[0], locked)
							compressionDimensionField("height", &state.dimensions[1], locked)
						})
						ui.Show(func() bool { return view().options.replace() }, func() {
							ui.Text("Replacement keeps the asset ID and can be undone.").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						})
						ui.DynamicOn(func() string { return view().notice }, func(notice string) {
							if notice != "" {
								ui.Text(notice).Role(ui.RoleStatus).Style(style.FontSize(12))
							}
						})
						label := func() string {
							if view().running {
								return "Compressing…"
							}
							if view().options.replace() {
								if len(state.rows) == 1 {
									return "Replace original"
								}
								return "Replace originals"
							}
							return "Compress"
						}
						button := ui.ButtonBase().Label(label).Style(style.Width(style.Fill), style.Height(36), style.Align(style.Center), style.Justify(style.Center), style.Radius(4), style.Background(style.Palette.
							Accent)).Disabled(locked || len(state.rows) == 0 || !d.assetLifecycleReadyOnUI())
						button.Children(func() {
							ui.Text(label).Style(style.FontSize(12), style.FontWeight(650), style.TextColor(style.Palette.AccentText))
						})
						button.OnClick(func() {
							d.runOnUI(func() { d.startAssetMenuCompressionOnUI(state) })
						})
					})
				})
			})
			errorNotice(func() errorNoticeContent { return d.currentWorkspaceRevealNotice().content() }, width, func() bool { return c.Theme().Dark }, true, func(bool) {
				d.runOnUI(func() { d.dismissWorkspaceRevealOnUI(false) })
			})
		})
	})
	d.watchDialogClose(open, func() bool { return state.commandID == 0 && state.planCancel == nil }, func() {
		if d.assetCompression == state {
			state.cancelCopyPlanning()
			d.assetCompression = nil
			if state.drawer && state.targetID > 0 && d.drawerAssetsVisibleOnUI() &&
				d.workspace != nil && d.workspace.Repository.Path == state.source.Repository.Path {
				d.canvasDrawers.assetsRevealID = state.targetID
			}
		}
	})
}

func sameCompressionSource(left, right service.LibraryRow) bool {
	return left.ID == right.ID && left.FilePath == right.FilePath && left.SourceRevision == right.SourceRevision &&
		left.SourceFingerprint == right.SourceFingerprint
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
	if len(rows) == 0 || !slices.EqualFunc(rows, state.rows, sameCompressionSource) {
		state.notice = "The selected files changed. Close this dialog and select them again."
		return
	}
	for _, row := range rows {
		if state.options.replace() && !service.InspectorReplacementSupported(row.FilePath) {
			state.notice = "One or more files cannot be replaced. Choose Create compressed copy."
			return
		}
	}
	state.options.width, state.options.height = width, height
	state.notice = ""
	if state.options.replace() {
		d.submitAssetCompressionBatchOnUI(state, rows)
		return
	}
	if state.plans != nil {
		return
	}
	path, ext := state.source.Repository.Path, state.options.request().TargetExt
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	state.loading = true
	ctx, cancel := context.WithCancel(context.Background())
	state.planCancel = cancel
	go func() {
		defer done()
		defer cancel()
		plans, err := service.PlanCompressionCopies(ctx, path, rows, ext)
		d.dispatch(state.generation, func() {
			if d.assetCompression != state || !state.current(d) {
				return
			}
			state.planCancel, state.loading = nil, false
			if err != nil {
				log.Printf("loom: check compression destinations: %v", err)
				d.showWorkspaceActionFailureOnUI(compressionFailureTitle, "Could not check the compression destinations. No files changed.")
				return
			}
			state.plans = plans
			state.actions = make([]service.CompressionCopyAction, len(plans))
			state.conflict = 0
			d.advanceCompressionCopyConflictOnUI(state)
		})
	}()
}

func (d *Desktop) submitAssetCompressionBatchOnUI(state *assetCompressionDialog, rows []service.LibraryRow) {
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
	d.clearWorkspaceActionFailureOnUI(compressionFailureTitle)
	d.submitAssetLifecycleOnUI(&assetLifecycleRequest{
		source: d.workspace, action: compressAssetMenuAction, ids: ids, knownCanvasIDs: known,
		compression: &assetCompressionBatch{rows: rows, options: state.options, plans: state.plans, actions: state.actions, remember: state.remember},
	})
	state.commandID = d.assetLifecycleCommandID
	state.plans, state.actions, state.remember = nil, nil, ""
}

func runAssetCompressionBatch(path string, batch *assetCompressionBatch) (*assetCompressionOutcome, error) {
	result := &assetCompressionOutcome{}
	if err := batch.options.save(path); err != nil {
		result.settingsFailed = true
		return result, err
	}
	if batch.remember != "" {
		if err := (&service.SettingsService{}).Set(path, service.CompressionCopyActionSetting, string(batch.remember)); err != nil {
			result.settingsFailed = true
			return result, err
		}
		result.remembered = batch.remember
	}
	var failures []error
	reserved := make(map[string]struct{}, len(batch.plans))
	for _, target := range batch.plans {
		reserved[filepath.Join(path, target.Name)] = struct{}{}
	}
	for i, row := range batch.rows {
		var ids []int64
		var err error
		if batch.options.replace() || len(batch.plans) == 0 {
			ids, err = service.CompressInspectorMedia(context.Background(), path, row, batch.options.request(), batch.options.replace())
		} else {
			ids, err = service.CompressInspectorCopy(context.Background(), path, row, batch.options.request(), batch.plans[i], batch.actions[i], reserved)
		}
		switch {
		case err != nil:
			result.failed++
			result.conflictFailed = result.conflictFailed || errors.Is(err, service.ErrCompressionDestinationChanged)
			failures = append(failures, fmt.Errorf("compress asset %d: %w", row.ID, err))
		case len(ids) == 0:
			result.skipped++
		default:
			result.compressed++
			result.affectedIDs = append(result.affectedIDs, ids...)
		}
	}
	return result, errors.Join(failures...)
}

func (d *Desktop) finishAssetMenuCompressionOnUI(slot currentCommandOutcome, result *desktopRescanPayload, reconciliationFailed bool) {
	state := d.assetCompression
	if state == nil || state.commandID != slot.ID || !state.current(d) {
		return
	}
	state.commandID = 0
	if result == nil || result.assetCompression == nil {
		d.showWorkspaceActionFailureOnUI(compressionFailureTitle, "Try compressing the selected assets again.")
		return
	}
	compression := result.assetCompression
	if compression.settingsFailed {
		d.showWorkspaceActionFailureOnUI(compressionFailureTitle, "Could not save compression settings. No files changed.")
		return
	}
	if compression.remembered != "" {
		state.options.copyAction = compression.remembered
	}
	resultText := fmt.Sprintf("%d compressed", compression.compressed)
	if compression.skipped != 0 {
		resultText += fmt.Sprintf(", %d skipped", compression.skipped)
	}
	refreshFailed := result.lifecycleCatalog == nil || compression.refreshFailed || reconciliationFailed
	if compression.failed != 0 {
		if compression.conflictFailed {
			resultText += fmt.Sprintf(", %d failed. A destination changed or cannot be replaced. Try again with Ask or Keep both.", compression.failed)
		} else {
			resultText += fmt.Sprintf(", %d failed. Check FFmpeg, the original files, and available space.", compression.failed)
		}
	}
	if refreshFailed {
		if compression.failed == 0 {
			resultText += "."
		}
		resultText += " Workspace refresh failed. Rescan the repository before retrying."
	}
	if compression.failed != 0 || refreshFailed {
		d.showWorkspaceActionFailureOnUI(compressionFailureTitle, resultText)
	} else {
		state.notice = resultText
	}
	// An in-place replacement changes the source fingerprint. A second
	// run must use a fresh snapshot, never the prior source identity.
	if state.options.replace() && compression.compressed > 0 {
		state.rows = state.currentRows(d)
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
