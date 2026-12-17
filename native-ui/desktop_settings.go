package nativeui

import (
	"fmt"
	"log"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const (
	settingsTabRepository = iota
	settingsTabAppearance
	settingsTabKeyboard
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
		!d.palette.Open && !d.inspectorModalOnUI() && d.lightbox == nil &&
		d.trashConfirmation == nil && d.folderCreate == nil && !d.mediaPickerPending &&
		d.canvasPointer.scope.workspace == nil
}

func (d *Desktop) repositorySettingsActionOnUI() func() {
	if !d.canOpenWorkspaceSettingsOnUI() {
		return nil
	}
	return func() { d.runOnUI(func() { d.openWorkspaceSettingsOnUI(&d.repositoryActionsFocus) }) }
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
	d.openSettingsOnUI(settingsTabRepository, "")
	d.settingsReturnFocus = focus
}

func (d *Desktop) openSettingsOnUI(tab int, recentID string) {
	if d.closed || d.loading || d.workspace == nil {
		return
	}
	d.settingsReturnFocus = &d.pageFocus
	if d.paletteDismissedFromHeader {
		d.settingsReturnFocus = &d.commandButtonFocus
	}
	d.paletteDismissedFromHeader = false
	d.settingsState.ActiveTab = max(settingsTabRepository, min(tab, settingsTabKeyboard))
	d.settingsState.cancelShortcutRecording()
	d.settingsPaletteRecentID = recentID
	if d.settingsOpen {
		return
	}
	d.settingsSession++
	d.settingsOpen = true
	d.settingsPaletteContextChangedOnUI()
	d.settingsShortcutRevision = d.shortcutState().revision
	d.settingsSnapshot = SettingsSnapshot{
		ImportMode:      "copy",
		ViewLayoutWidth: "", GroupSpacing: "120", RepositoryOpen: true,
		Shortcuts: d.settingsShortcutsFromCatalog(), Availability: map[SettingKey]SettingAvailability{
			SettingImportMode: {Loading: true}, SettingViewLayoutWidth: {Loading: true},
			SettingGroupSpacing: {Loading: true}, SettingCompressionCopyAction: {Loading: true},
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
	categoryOrder := make(map[string]int)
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
		if _, exists := categoryOrder[action.Category]; !exists {
			categoryOrder[action.Category] = len(categoryOrder)
		}
		shortcuts = append(shortcuts, SettingsShortcut{
			ID: action.ID, Label: action.Label, Context: action.Context,
			Category: action.Category, Shortcut: shortcut,
			Customizable: action.Customizable, Rebindable: rebindable, Overridden: override,
		})
	}
	slices.SortStableFunc(shortcuts, func(a, b SettingsShortcut) int {
		return categoryOrder[a.Category] - categoryOrder[b.Category]
	})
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
		d.showWorkspaceActionFailureOnUI("Couldn’t load settings", "Settings are unavailable while the window closes.")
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
	for _, key := range []SettingKey{SettingImportMode, SettingViewLayoutWidth, SettingGroupSpacing, SettingCompressionCopyAction} {
		availability := d.settingsSnapshot.Availability[key]
		availability.Loading = false
		if err := errorsByKey[key]; err != nil {
			log.Printf("native settings failure operation=load_repository_setting setting=%s cause=%v", key, err)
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
	d.settingsSnapshot.CompressionCopyAction = service.ParseCompressionCopyAction(values[SettingCompressionCopyAction])
	d.settingsSnapshot.ViewLayoutWidth = values[SettingViewLayoutWidth]
	d.settingsSnapshot.GroupSpacing = settingValue(values[SettingGroupSpacing], "120")
	d.settingsSnapshot.Feedback = ""
	if failed {
		d.showWorkspaceActionFailureOnUI("Couldn’t load settings", "Some repository settings are unavailable. Reopen Settings to try again.")
	} else {
		d.clearWorkspaceActionFailureOnUI("Couldn’t load settings")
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
		OnThemeChange:        desktopOnUI(d, func(value string) { d.changeAppearanceOnUI(SettingTheme, value) }),
		OnPreviewCacheChange: desktopOnUI(d, func(value string) { d.changeAppearanceOnUI(SettingPreviewCache, value) }),
		OnImportModeChange:   desktopOnUI(d, func(value string) { d.saveSettingsValueOnUI(SettingImportMode, settingsImportModeKey, value) }),
		OnCompressionCopyActionChange: desktopOnUI(d, func(value string) {
			d.saveSettingsValueOnUI(SettingCompressionCopyAction, service.CompressionCopyActionSetting, value)
		}),
		OnViewLayoutWidthChange: desktopOnUI(d, func(value string) { d.saveSettingsValueOnUI(SettingViewLayoutWidth, settingsViewWidthKey, value) }),
		OnGroupSpacingChange:    desktopOnUI(d, func(value string) { d.saveSettingsValueOnUI(SettingGroupSpacing, arrangeGroupSpacingSetting, value) }),
		OnRescan:                func() { d.runOnUI(func() { d.startPaletteRescanOnUI("rescan-repository") }) },
		OnInvalidateCache: func() {
			d.runOnUI(func() {
				if run := d.invalidateCacheActionOnUI(); run != nil {
					run()
				}
			})
		},
		ShortcutSaving: func() bool { return d.shortcutState().saving },
		OnShortcutSave: func(id string, chord shortcutChord) {
			d.runOnUI(func() { d.saveShortcutOnUI(id, chord) })
		},
	}
}

func (d *Desktop) saveSettingsValueOnUI(key SettingKey, storeKey, value string) {
	if d.modeCommandID != 0 || d.closed || !d.settingsOpen || d.workspace == nil || d.dispatcher == nil {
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
		d.showWorkspaceActionFailureOnUI("Couldn’t save settings", "Settings cannot be saved while the window closes.")
		return
	}
	// A repository write outlives the settings modal that accepted it.
	d.settingsPendingSaves++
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
				if !isOnlyContextCancellation(err) {
					log.Printf("native settings failure operation=save_repository_setting setting=%s cause=%v", request.key, err)
				}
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
			values := make(map[SettingKey]string, 4)
			errorsByKey := make(map[SettingKey]error, 4)
			for _, item := range []struct {
				key      SettingKey
				storeKey string
			}{
				{SettingImportMode, settingsImportModeKey},
				{SettingViewLayoutWidth, settingsViewWidthKey},
				{SettingGroupSpacing, arrangeGroupSpacingSetting},
				{SettingCompressionCopyAction, service.CompressionCopyActionSetting},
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
	if d.settingsPendingSaves > 0 {
		d.settingsPendingSaves--
	}
	d.settingsQueueMu.Lock()
	delete(d.settingsShutdownErrors, request.sequence)
	d.settingsQueueMu.Unlock()
	workspaceCurrent := d.workspace != nil && d.repositorySessionID == request.repositorySessionID &&
		d.workspace.Repository.Path == request.path
	latest := workspaceCurrent && d.settingsSaving[request.key] == request.requestID
	const closedNoticeTitle = "Couldn’t save settings"
	var openNotice, closedNotice string
	if latest {
		label := "repository setting"
		switch request.key {
		case SettingImportMode:
			label = "Import files as"
		case SettingCompressionCopyAction:
			label = "Action when file exists"
		case SettingViewLayoutWidth:
			label = "View layout width"
		case SettingGroupSpacing:
			label = "Group spacing"
		}
		base := "Could not save " + label + ". The previous value is still in use."
		openNotice = base + " Choose a value to retry."
		closedNotice = base + " Open Settings to retry."
	}
	if err == nil && workspaceCurrent {
		d.reconcileSettingsWorkspaceOnUI(request.sequence, request.key, request.value)
		if latest && d.revealNotice != nil {
			notice := d.revealNotice.Peek()
			if notice.title == closedNoticeTitle && (notice.reason == closedNotice || notice.reason == openNotice) && notice.generation == d.generation {
				d.revealNotice.Set(revealErrorNotice{})
			}
		}
	}
	if !d.settingsOpen || d.settingsSession != request.session || !latest {
		if err != nil && !isOnlyContextCancellation(err) && latest {
			d.showWorkspaceActionFailureOnUI(closedNoticeTitle, closedNotice)
			if d.dispatcher != nil {
				d.deferUIEffect(d.dispatcher.Invalidate)
			}
		}
		return
	}
	availability := d.settingsSnapshot.Availability[request.key]
	availability.Saving, availability.SaveFailed = false, err != nil
	d.settingsSnapshot.Availability[request.key] = availability
	if err != nil {
		d.settingsSnapshot.StorageFailed = true
		d.settingsSnapshot.Feedback = ""
		if !isOnlyContextCancellation(err) {
			d.showWorkspaceActionFailureOnUI(closedNoticeTitle, openNotice)
		}
	} else {
		d.settingsSnapshot.StorageFailed = false
		d.settingsSnapshot.Feedback = "Settings saved."
		switch request.key {
		case SettingImportMode:
			d.settingsSnapshot.ImportMode = request.value
		case SettingCompressionCopyAction:
			d.settingsSnapshot.CompressionCopyAction = service.ParseCompressionCopyAction(request.value)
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
	d.settingsPaletteContextChangedOnUI()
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

func (d *Desktop) settingsPaletteContextChangedOnUI() {
	scope := d.currentAssetPosterScopeOnUI()
	d.bumpPaletteContextOnUI()
	if d.canvasPosterDemand.drawer == scope {
		// Settings only covers the drawer. Keep demand for its same painted rows.
		d.canvasPosterDemand.drawer = d.currentAssetPosterScopeOnUI()
	}
}

// The Wails Settings header uses Lucide's X icon.
var settingsCloseIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>`))

func settingsActionNotice(notice revealErrorNotice) bool {
	switch notice.title {
	case "Repository rescan failed", "Couldn’t invalidate the preview cache", "Couldn’t save settings", "Couldn’t load settings",
		"Couldn’t save appearance", "Couldn’t save shortcut":
		return notice.visible()
	default:
		return false
	}
}

func (d *Desktop) renderSettingsModal(data func() *SettingsSnapshot) {
	c := ui.Current()
	open := ui.NewSignal(true)
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		contentWidth := func() float32 { return min(680, c.Size().Get().Width) }
		contentHeight := func() float32 { return min(480, c.Size().Get().Height) }

		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .30)))
		panel.Label("Settings").Style(s.Width(contentWidth)).Style(s.Height(contentHeight)).
			Style(s.Radius(12), s.Background(func() s.Color { return canvasShellCard(c.Theme()) }), s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, .10)), s.Shadow(s.BoxShadow{Y: 10, Blur: 24, Color: s.RGBA(0, 0, 0, .25)})).
			OnKey(func(event ui.KeyEvent) bool {
				return settingsActionNotice(d.currentWorkspaceRevealNotice()) && d.workspaceActionNoticeKey(event)
			}).Children(func() {
			settingsContent(data, d.settingsActionsOnUI(), &d.settingsState, func() { open.Set(false) })
			errorNotice(func() errorNoticeContent { return d.currentWorkspaceRevealNotice().content() },
				contentWidth, func() bool { return c.Theme().Dark }, true, func(bool) {
					d.runOnUI(func() { d.dismissWorkspaceRevealOnUI(false) })
				})
		})
	})
	d.watchDialogClose(open, nil, func() {
		if d.settingsOpen {
			d.closeSettingsOnUI()
		}
	})
}
