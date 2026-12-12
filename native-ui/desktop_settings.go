package nativeui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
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
	settingsViewWidthKey  = arrangeLayoutWidthSetting
)

type settingsSaveRequest struct {
	key                 SettingKey
	requestID           uint64
	sequence            uint64
	session             uint64
	repositorySessionID uint64
	path                string
	storeKey            string
	value               string
	set                 func(string, string, string) error
}

type settingsLoadRequest struct {
	requestID  uint64
	sequence   uint64
	path       string
	generation uint64
	get        func(string, string) (string, error)
}

type settingsQueueOperation struct {
	save       *settingsSaveRequest
	load       *settingsLoadRequest
	assetViews func()
}

func (d *Desktop) canOpenWorkspaceSettingsOnUI() bool {
	return !d.closed && !d.loading && d.workspace != nil && d.dispatcher != nil && !d.settingsOpen &&
		!d.palette.Open && !d.promptLibrary.open && !d.inspectorModalOnUI() && d.lightbox == nil &&
		d.trashConfirmation == nil && d.folderCreate == nil && !d.mediaPickerPending &&
		d.canvasPointer.scope.workspace == nil
}

func (d *Desktop) repositorySettingsActionOnUI() func() {
	if !d.canOpenWorkspaceSettingsOnUI() {
		return nil
	}
	return func() { d.openWorkspaceSettingsOnUI(&d.repositoryActionsFocus) }
}

func (d *Desktop) installWorkspaceSettingsShortcut() {
	d.onCustomizableShortcut("open-settings", func() {
		d.runOnUI(func() {
			focus := &d.pageFocus
			if d.canvasHost.FocusWithin() {
				focus = &d.canvasHost
			}
			d.openWorkspaceSettingsOnUI(focus)
		})
	})
}

func (d *Desktop) openWorkspaceSettingsOnUI(focus *ui.Element) {
	if !d.canOpenWorkspaceSettingsOnUI() {
		return
	}
	d.openSettingsOnUI(settingsTabAppearance, "")
	d.settingsReturnFocus = focus
}

func (d *Desktop) openSettingsOnUI(tab int, recentID string) {
	if d.closed || d.loading || d.workspace == nil {
		return
	}
	if d.promptLibrary.open {
		d.dismissPromptLibraryOnUI()
	}
	d.settingsReturnFocus = &d.pageFocus
	if d.paletteDismissedFromHeader {
		d.settingsReturnFocus = &d.commandButtonFocus
	}
	d.paletteDismissedFromHeader = false
	d.settingsState.ActiveTab = max(settingsTabAppearance, min(tab, settingsTabRepository))
	d.settingsState.jumpToSection = true
	d.settingsState.cancelShortcutRecording()
	d.settingsPaletteRecentID = recentID
	if d.settingsOpen {
		return
	}
	d.settingsSession++
	d.settingsOpen = true
	d.bumpPaletteContextOnUI()
	d.settingsShortcutRevision = d.shortcutState().revision
	d.settingsSnapshot = SettingsSnapshot{
		ImportMode:      "copy",
		ViewLayoutWidth: "", GroupSpacing: "120", RepositoryOpen: true,
		Shortcuts: d.settingsShortcutsFromCatalog(), Availability: map[SettingKey]SettingAvailability{
			SettingImportMode: {Loading: true}, SettingViewLayoutWidth: {Loading: true},
			SettingGroupSpacing: {Loading: true},
		},
	}
	d.syncAppearanceSettingsOnUI()
	d.loadSettingsOnUI()
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) settingsShortcutsFromCatalog() []SettingsShortcut {
	var shortcuts []SettingsShortcut
	for _, action := range paletteCatalogSpecs() {
		shortcut := action.Shortcut
		_, rebindable := customizableShortcuts[action.ID]
		override := rebindable && d.shortcutState().overrides[action.ID] != ""
		if override {
			shortcut = d.shortcutState().overrides[action.ID]
		} else if len(action.Shortcuts) > 1 {
			shortcut = strings.Join(action.Shortcuts, " / ")
		}
		if shortcut == "" {
			continue
		}
		shortcuts = append(shortcuts, SettingsShortcut{
			ID: action.ID, Label: action.Label, Context: action.Context,
			Category: action.Category, Shortcut: shortcut,
			Customizable: action.Customizable, Rebindable: rebindable, Overridden: override,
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
	request := settingsLoadRequest{
		requestID: requestID, path: path, generation: generation, get: get,
	}
	d.deferUIEffect(dispatcher.Invalidate)
	if !d.enqueueSettingsOperationOnUI(settingsQueueOperation{load: &request}) {
		d.settingsSnapshot.StorageFailed = true
		d.settingsSnapshot.Feedback = "Settings loading is unavailable while the window closes."
		return
	}
}

func (d *Desktop) finishSettingsLoadOnUI(
	requestID uint64,
	path string,
	generation uint64,
	sequence uint64,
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
		if errorsByKey[key] == nil {
			d.reconcileSettingsWorkspaceOnUI(sequence, key, values[key])
		}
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
		OnThemeChange:           func(value string) { d.changeAppearanceOnUI(SettingTheme, value) },
		OnDensityChange:         func(value string) { d.changeAppearanceOnUI(SettingDensity, value) },
		OnImportModeChange:      func(value string) { d.saveSettingsValueOnUI(SettingImportMode, settingsImportModeKey, value) },
		OnViewLayoutWidthChange: func(value string) { d.saveSettingsValueOnUI(SettingViewLayoutWidth, settingsViewWidthKey, value) },
		OnGroupSpacingChange:    func(value string) { d.saveSettingsValueOnUI(SettingGroupSpacing, arrangeGroupSpacingSetting, value) },
		OnRescan:                func() { d.startPaletteRescanOnUI("rescan-repository") },
		OnInvalidateCache:       d.invalidateCacheActionOnUI(),
		OnShortcutSave:          d.saveShortcutOnUI,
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
	path := d.workspace.Repository.Path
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
		repositorySessionID: d.repositorySessionID,
		path:                path, storeKey: storeKey, value: value, set: set,
	}
	if !d.enqueueSettingsOperationOnUI(settingsQueueOperation{save: &request}) {
		availability.Saving, availability.SaveFailed = false, true
		d.settingsSnapshot.Availability[key] = availability
		d.settingsSnapshot.StorageFailed = true
		d.settingsSnapshot.Feedback = "Settings saving is unavailable while the window closes."
		return
	}
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) enqueueSettingsOperationOnUI(operation settingsQueueOperation) bool {
	d.settingsQueueMu.Lock()
	d.settingsQueueSequence++
	sequence := d.settingsQueueSequence
	if operation.save != nil {
		operation.save.sequence = sequence
	}
	if operation.load != nil {
		operation.load.sequence = sequence
	}
	d.settingsQueue = append(d.settingsQueue, operation)
	if d.settingsQueueRunning {
		d.settingsQueueMu.Unlock()
		return true
	}
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		d.settingsQueue = d.settingsQueue[:len(d.settingsQueue)-1]
		d.settingsQueueMu.Unlock()
		return false
	}
	d.settingsQueueRunning = true
	d.settingsQueueMu.Unlock()
	go d.drainSettingsQueue(workDone)
	return true
}

func (d *Desktop) drainSettingsQueue(workDone func()) {
	defer workDone()
	for {
		d.settingsQueueMu.Lock()
		if len(d.settingsQueue) == 0 {
			d.settingsQueueRunning = false
			d.settingsQueueMu.Unlock()
			return
		}
		operation := d.settingsQueue[0]
		d.settingsQueue[0] = settingsQueueOperation{}
		d.settingsQueue = d.settingsQueue[1:]
		d.settingsQueueMu.Unlock()

		switch {
		case operation.assetViews != nil:
			operation.assetViews()
		case operation.save != nil:
			request := *operation.save
			err := request.set(request.path, request.storeKey, request.value)
			if err != nil {
				d.settingsQueueMu.Lock()
				if d.settingsShutdownErrors == nil {
					d.settingsShutdownErrors = make(map[uint64]error)
				}
				d.settingsShutdownErrors[request.sequence] =
					fmt.Errorf("native settings save failed during shutdown for %s: %w", request.key, err)
				d.settingsQueueMu.Unlock()
			}
			d.dispatcher.Dispatch(func() {
				d.runOnUI(func() { d.finishSettingsSaveOnUI(request, err) })
			})
		case operation.load != nil:
			request := *operation.load
			values := make(map[SettingKey]string, 3)
			errorsByKey := make(map[SettingKey]error, 3)
			for _, item := range []struct {
				key      SettingKey
				storeKey string
			}{
				{SettingImportMode, settingsImportModeKey},
				{SettingViewLayoutWidth, settingsViewWidthKey},
				{SettingGroupSpacing, arrangeGroupSpacingSetting},
			} {
				value, err := request.get(request.path, item.storeKey)
				values[item.key], errorsByKey[item.key] = value, err
			}
			d.dispatcher.Dispatch(func() {
				d.runOnUI(func() {
					d.finishSettingsLoadOnUI(
						request.requestID, request.path, request.generation, request.sequence, values, errorsByKey,
					)
				})
			})
		}
	}
}

func (d *Desktop) finishSettingsSaveOnUI(request settingsSaveRequest, err error) {
	if d.closed {
		return
	}
	d.settingsQueueMu.Lock()
	delete(d.settingsShutdownErrors, request.sequence)
	d.settingsQueueMu.Unlock()
	workspaceCurrent := d.workspace != nil && d.repositorySessionID == request.repositorySessionID &&
		d.workspace.Repository.Path == request.path
	if err == nil && workspaceCurrent {
		d.reconcileSettingsWorkspaceOnUI(request.sequence, request.key, request.value)
	}
	if !d.settingsOpen || d.settingsSession != request.session || !workspaceCurrent ||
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
		case SettingGroupSpacing:
			d.settingsSnapshot.GroupSpacing = settingValue(request.value, "120")
		}
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) reconcileSettingsWorkspaceOnUI(sequence uint64, key SettingKey, value string) {
	if d.workspace == nil || (key != SettingViewLayoutWidth && key != SettingGroupSpacing) {
		return
	}
	if d.settingsWorkspaceSequence == nil {
		d.settingsWorkspaceSequence = make(map[SettingKey]uint64)
	}
	if sequence < d.settingsWorkspaceSequence[key] {
		return
	}
	d.settingsWorkspaceSequence[key] = sequence
	switch key {
	case SettingViewLayoutWidth:
		d.workspace.LayoutWidthSetting = value
	case SettingGroupSpacing:
		d.workspace.ConfiguredGroupSpacing = parseArrangeGroupSpacing(value)
	}
	d.bumpPaletteContextOnUI()
}

func (d *Desktop) closeSettingsOnUI() {
	if !d.settingsOpen {
		return
	}
	d.settingsOpen = false
	d.settingsState.ConfirmCacheInvalidation = false
	d.settingsState.restoreCacheOpener = false
	d.settingsState.cancelShortcutRecording()
	d.settingsSession++
	d.settingsPaletteRecentID = ""
	d.bumpPaletteContextOnUI()
	focus := d.settingsReturnFocus
	d.settingsReturnFocus = nil
	if focus == nil || focus == &d.canvasHost && d.page != canvasPage {
		focus = &d.pageFocus
	}
	focus.Focus()
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

// The Wails Settings header uses Lucide's X icon.
var settingsCloseIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>`))

func (d *Desktop) renderSettingsModal() {
	c := ui.Current()
	open := ui.NewSignal(d.settingsOpen)
	if open.Peek() {
		d.syncAppearanceSettingsOnUI()
	}
	if open.Peek() {
		state := d.shortcutState()
		if d.settingsShortcutRevision != state.revision {
			d.settingsShortcutRevision = state.revision
			d.settingsSnapshot.Shortcuts = d.settingsShortcutsFromCatalog()
		}
		d.settingsSnapshot.ShortcutFeedback = state.feedback
		d.settingsSnapshot.RebindingUnavailable = state.loadErr || state.saving
	}
	if d.cacheInvalidating {
		d.settingsSnapshot.BusyOperation = "invalidate"
	} else if d.paletteRescanPending {
		d.settingsSnapshot.BusyOperation = "rescan"
	} else {
		d.settingsSnapshot.BusyOperation = ""
	}
	if d.paletteRescanError != "" {
		d.settingsSnapshot.Feedback = "Repository rescan failed: " + d.paletteRescanError
	}
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		size := c.Size().Get()
		width, height := size.Width, size.Height
		contentWidth := min(float32(704), max(float32(0), width-32))
		contentHeight := max(float32(0), height-32)

		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .30)))
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Label("Settings").Style(s.Width(contentWidth)).Style(s.Height(contentHeight)).
			Style(s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 10, Blur: 24, Color: s.RGBA(0, 0, 0, .25)})).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 16), s.Align(s.Center), s.BorderColor(s.Palette.
					Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					ui.Text("Settings").Style(s.FontSize(16), s.FontWeight(600)).Role(ui.RoleHeading).Level(2)
					ui.Spacer().Style(s.Grow(1))
					close := ui.ButtonBase().Label("Close settings").Tooltip("Close").Style(s.Width(32), s.Height(32), s.Align(s.Center), s.Justify(s.Center), s.Radius(4))
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					close.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
					close.Children(func() { ui.Icon(settingsCloseIcon).Style(s.Width(16), s.Height(16)).AccessHidden(true) })
					// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					close.OnClick(func() {
						open.Set(false)
					})
				})
				settingsViewWithState(&d.settingsSnapshot, d.settingsActionsOnUI(), &d.settingsState, false)()
			})
	})
	d.watchDialogClose(open, nil, func() {
		if d.settingsOpen {
			d.closeSettingsOnUI()
		}
	})
}
