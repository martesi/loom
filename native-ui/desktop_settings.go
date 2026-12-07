package nativeui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const (
	settingsTabAppearance = iota
	settingsTabKeyboard
	settingsTabRepository
)

const (
	settingsImportModeKey = "import_mode"
	settingsViewWidthKey  = "canvas_view_layout_width"
)

type settingsSaveRequest struct {
	key        SettingKey
	requestID  uint64
	session    uint64
	path       string
	generation uint64
	storeKey   string
	value      string
	set        func(string, string, string) error
}

func (d *Desktop) openSettingsOnUI(tab int, recentID string) {
	if d.closed || d.loading || d.workspace == nil {
		return
	}
	if d.promptLibrary.open {
		d.dismissPromptLibraryOnUI()
	}
	d.settingsReturnToCommand = d.paletteDismissedFromHeader
	d.paletteDismissedFromHeader = false
	d.settingsState.ActiveTab = max(settingsTabAppearance, min(tab, settingsTabRepository))
	d.settingsPaletteRecentID = recentID
	if d.settingsOpen {
		return
	}
	d.settingsSession++
	d.settingsOpen = true
	d.bumpPaletteContextOnUI()
	d.settingsSnapshot = SettingsSnapshot{
		Theme: "system", Density: "comfortable", ImportMode: "copy",
		ViewLayoutWidth: "", GroupSpacing: "120", RepositoryOpen: true,
		RebindingUnavailable: true,
		Shortcuts:            settingsShortcutsFromCatalog(), Availability: map[SettingKey]SettingAvailability{
			SettingTheme: {Unavailable: true}, SettingDensity: {Unavailable: true},
			SettingShowTitle: {Unavailable: true}, SettingShowResolution: {Unavailable: true},
			SettingImportMode: {Loading: true}, SettingViewLayoutWidth: {Loading: true},
			SettingGroupSpacing: {Loading: true},
		},
	}
	d.loadSettingsOnUI()
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func settingsShortcutsFromCatalog() []SettingsShortcut {
	var shortcuts []SettingsShortcut
	for _, action := range paletteCatalogSpecs() {
		shortcut := action.Shortcut
		if len(action.Shortcuts) > 1 {
			shortcut = strings.Join(action.Shortcuts, " / ")
		}
		if shortcut == "" {
			continue
		}
		shortcuts = append(shortcuts, SettingsShortcut{
			ID: action.ID, Label: action.Label, Context: action.Context,
			Category: action.Category, Shortcut: shortcut,
			Customizable: action.Customizable, Rebindable: false,
		})
	}
	return shortcuts
}

func (d *Desktop) loadSettingsOnUI() {
	if d.workspace == nil || d.dispatcher == nil || d.closed {
		return
	}
	d.settingsLoadID++
	requestID := d.settingsLoadID
	path, generation := d.workspace.Repository.Path, d.generation
	dispatcher := d.dispatcher
	get := d.settingsGet
	if get == nil {
		get = (&service.SettingsService{}).Get
	}
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		d.settingsSnapshot.StorageFailed = true
		d.settingsSnapshot.Feedback = "Settings loading is unavailable while the window closes."
		return
	}
	d.deferUIEffect(dispatcher.Invalidate)
	go func() {
		defer workDone()
		values := map[SettingKey]string{}
		errorsByKey := map[SettingKey]error{}
		for key, storeKey := range map[SettingKey]string{
			SettingImportMode:      settingsImportModeKey,
			SettingViewLayoutWidth: settingsViewWidthKey,
			SettingGroupSpacing:    arrangeGroupSpacingSetting,
		} {
			value, err := get(path, storeKey)
			values[key], errorsByKey[key] = value, err
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() { d.finishSettingsLoadOnUI(requestID, path, generation, values, errorsByKey) })
		})
	}()
}

func (d *Desktop) finishSettingsLoadOnUI(
	requestID uint64,
	path string,
	generation uint64,
	values map[SettingKey]string,
	errorsByKey map[SettingKey]error,
) {
	if d.closed || !d.settingsOpen || d.workspace == nil || d.settingsLoadID != requestID ||
		d.generation != generation || d.workspace.Repository.Path != path {
		return
	}
	failed := false
	for _, key := range []SettingKey{SettingImportMode, SettingViewLayoutWidth, SettingGroupSpacing} {
		availability := d.settingsSnapshot.Availability[key]
		availability.Loading = false
		if err := errorsByKey[key]; err != nil {
			availability.LoadFailed = true
			failed = true
		} else {
			availability.LoadFailed = false
		}
		d.settingsSnapshot.Availability[key] = availability
	}
	d.settingsSnapshot.StorageFailed = failed
	d.settingsSnapshot.ImportMode = settingValue(values[SettingImportMode], "copy")
	d.settingsSnapshot.ViewLayoutWidth = values[SettingViewLayoutWidth]
	d.settingsSnapshot.GroupSpacing = settingValue(values[SettingGroupSpacing], "120")
	if failed {
		d.settingsSnapshot.Feedback = "Some repository settings could not be loaded."
	} else {
		d.settingsSnapshot.Feedback = ""
		if d.settingsPaletteRecentID != "" {
			d.recordPaletteRecentOnUI(d.settingsPaletteRecentID)
			d.settingsPaletteRecentID = ""
		}
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func settingValue(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func (d *Desktop) settingsActionsOnUI() SettingsActions {
	return SettingsActions{
		OnImportModeChange:      func(value string) { d.saveSettingsValueOnUI(SettingImportMode, settingsImportModeKey, value) },
		OnViewLayoutWidthChange: func(value string) { d.saveSettingsValueOnUI(SettingViewLayoutWidth, settingsViewWidthKey, value) },
		OnGroupSpacingChange:    func(value string) { d.saveSettingsValueOnUI(SettingGroupSpacing, arrangeGroupSpacingSetting, value) },
		OnRescan:                func() { d.startPaletteRescanOnUI("rescan-repository") },
	}
}

func (d *Desktop) saveSettingsValueOnUI(key SettingKey, storeKey, value string) {
	if d.closed || !d.settingsOpen || d.workspace == nil || d.dispatcher == nil {
		return
	}
	availability := d.settingsSnapshot.Availability[key]
	if availability.Unavailable || availability.Loading || availability.Saving {
		return
	}
	path, generation := d.workspace.Repository.Path, d.generation
	session := d.settingsSession
	if d.settingsSaving == nil {
		d.settingsSaving = make(map[SettingKey]uint64)
	}
	requestID := d.settingsSaving[key] + 1
	d.settingsSaving[key] = requestID
	availability.Saving, availability.SaveFailed = true, false
	d.settingsSnapshot.Availability[key] = availability
	set := d.settingsSet
	if set == nil {
		set = (&service.SettingsService{}).Set
	}
	request := settingsSaveRequest{
		key: key, requestID: requestID, session: session,
		path: path, generation: generation, storeKey: storeKey, value: value, set: set,
	}
	if !d.enqueueSettingsWriteOnUI(request) {
		availability.Saving, availability.SaveFailed = false, true
		d.settingsSnapshot.Availability[key] = availability
		d.settingsSnapshot.StorageFailed = true
		d.settingsSnapshot.Feedback = "Settings saving is unavailable while the window closes."
		return
	}
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) enqueueSettingsWriteOnUI(request settingsSaveRequest) bool {
	d.settingsWriteMu.Lock()
	d.settingsWriteQueue = append(d.settingsWriteQueue, request)
	if d.settingsWriteRunning {
		d.settingsWriteMu.Unlock()
		return true
	}
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		d.settingsWriteQueue = d.settingsWriteQueue[:len(d.settingsWriteQueue)-1]
		d.settingsWriteMu.Unlock()
		return false
	}
	d.settingsWriteRunning = true
	d.settingsWriteMu.Unlock()
	go d.drainSettingsWrites(workDone)
	return true
}

func (d *Desktop) drainSettingsWrites(workDone func()) {
	defer workDone()
	for {
		d.settingsWriteMu.Lock()
		if len(d.settingsWriteQueue) == 0 {
			d.settingsWriteRunning = false
			d.settingsWriteMu.Unlock()
			return
		}
		request := d.settingsWriteQueue[0]
		d.settingsWriteQueue[0] = settingsSaveRequest{}
		d.settingsWriteQueue = d.settingsWriteQueue[1:]
		d.settingsWriteMu.Unlock()

		err := request.set(request.path, request.storeKey, request.value)
		d.dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				d.finishSettingsSaveOnUI(request, err)
			})
		})
	}
}

func (d *Desktop) finishSettingsSaveOnUI(request settingsSaveRequest, err error) {
	if d.closed || !d.settingsOpen || d.settingsSession != request.session || d.workspace == nil ||
		d.generation != request.generation || d.workspace.Repository.Path != request.path ||
		d.settingsSaving[request.key] != request.requestID {
		return
	}
	availability := d.settingsSnapshot.Availability[request.key]
	availability.Saving, availability.SaveFailed = false, err != nil
	d.settingsSnapshot.Availability[request.key] = availability
	if err != nil {
		d.settingsSnapshot.StorageFailed = true
		d.settingsSnapshot.Feedback = fmt.Sprintf("Could not save %s: %v", request.key, err)
	} else {
		d.settingsSnapshot.StorageFailed = false
		d.settingsSnapshot.Feedback = "Settings saved."
		switch request.key {
		case SettingImportMode:
			d.settingsSnapshot.ImportMode = request.value
		case SettingViewLayoutWidth:
			d.settingsSnapshot.ViewLayoutWidth = request.value
			if request.value == "" {
				d.workspace.CanvasLayoutWidth = 0
			} else {
				d.workspace.CanvasLayoutWidth = parseCanvasLayoutWidth(request.value)
			}
		case SettingGroupSpacing:
			d.settingsSnapshot.GroupSpacing = settingValue(request.value, "120")
			d.workspace.GroupSpacing = parseArrangeGroupSpacing(request.value)
		}
		d.bumpPaletteContextOnUI()
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) closeSettingsOnUI(c *ui.Context) {
	if !d.settingsOpen {
		return
	}
	d.settingsOpen = false
	d.settingsSession++
	d.settingsPaletteRecentID = ""
	d.bumpPaletteContextOnUI()
	if d.settingsReturnToCommand {
		d.commandButtonFocus.Focus(c)
	} else {
		d.pageFocus.Focus(c)
	}
	d.settingsReturnToCommand = false
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) renderSettingsModal(c *ui.Context) {
	open := d.settingsOpen
	if d.paletteRescanPending {
		d.settingsSnapshot.BusyOperation = "rescan"
	} else {
		d.settingsSnapshot.BusyOperation = ""
	}
	if d.paletteRescanError != "" {
		d.settingsSnapshot.Feedback = "Repository rescan failed: " + d.paletteRescanError
	}
	modal := ui.Modal(c, &open, func() {
		width, height := c.Size()
		contentWidth := min(float32(720), max(float32(0), width-32))
		contentHeight := min(float32(680), max(float32(0), height-32))
		ui.Column(c).Width(contentWidth).MaxWidth(contentWidth).MaxHeight(contentHeight).
			Background(c.Theme().Surface).Children(func() {
			ui.Row(c).FillWidth().Padding(8, 12).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c).Grow(1)
				close := ui.Button(c, "Close settings")
				if close.Clicked() {
					open = false
				}
			})
			SettingsViewWithState(&d.settingsSnapshot, d.settingsActionsOnUI(), &d.settingsState)(c)
		})
	})
	modal.Label("Settings")
	if modal.Dismissed() || d.settingsOpen && !open {
		d.closeSettingsOnUI(c)
	}
}
