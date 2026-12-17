package nativeui

import (
	"fmt"
	"log"
	"maps"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
)

type shortcutChord struct {
	mods ui.Modifiers
	key  ui.Key
}

// Only actions with a mounted keyboard handler can be changed. Other catalog
// entries can describe known shortcuts without enabling a nonfunctional editor.
var customizableShortcuts = map[string]shortcutChord{
	"show-commands":       {ui.Cmd, ui.KeyK},
	"toggle-inspector":    {ui.Cmd, ui.KeyI},
	"toggle-assets":       {ui.Cmd, ui.KeyB},
	"open-settings":       {ui.Cmd, ui.KeyComma},
	"show-shortcuts":      {ui.Shift, ui.KeySlash},
	"auto-arrange-active": {ui.Shift, ui.KeyA},
	"toggle-focus-canvas": {ui.Cmd, ui.KeyBackslash},
	"assets-gallery-view": {ui.Cmd | ui.Shift, ui.Key1},
	"assets-list-view":    {ui.Cmd | ui.Shift, ui.Key2},
}

var namedShortcutKeys = map[string]ui.Key{
	",": ui.KeyComma, ".": ui.KeyPeriod, "/": ui.KeySlash, "\\": ui.KeyBackslash,
	"-": ui.KeyMinus, "=": ui.KeyEqual, ";": ui.KeySemicolon, "'": ui.KeyQuote,
	"[": ui.KeyBracketLeft, "]": ui.KeyBracketRight, "`": ui.KeyBackquote,
	"ArrowUp": ui.KeyUp, "ArrowDown": ui.KeyDown, "ArrowLeft": ui.KeyLeft, "ArrowRight": ui.KeyRight,
	"Backspace": ui.KeyBackspace, "Delete": ui.KeyDelete, "Enter": ui.KeyEnter, "Space": ui.KeySpace,
	"Home": ui.KeyHome, "End": ui.KeyEnd, "PageUp": ui.KeyPageUp, "PageDown": ui.KeyPageDown,
}

func shortcutKeyName(key ui.Key) string {
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		return string(rune('A' + key - ui.KeyA))
	case key >= ui.Key0 && key <= ui.Key9:
		return string(rune('0' + key - ui.Key0))
	case key >= ui.KeyF1 && key <= ui.KeyF12:
		return "F" + strconv.Itoa(int(key-ui.KeyF1)+1)
	}
	for name, candidate := range namedShortcutKeys {
		if candidate == key {
			return name
		}
	}
	return ""
}

func (chord shortcutChord) label() string {
	name := shortcutKeyName(chord.key)
	if name == "" {
		return ""
	}
	var prefix string
	left := chord.mods
	if left&ui.Cmd != 0 {
		prefix, left = "Mod+", left&^ui.Cmd
	}
	if left&ui.Ctrl != 0 {
		prefix += "Ctrl+"
	}
	if left&ui.Alt != 0 {
		prefix += "Alt+"
	}
	if left&ui.Shift != 0 {
		prefix += "Shift+"
	}
	if left&ui.Super != 0 {
		prefix += "Super+"
	}
	return prefix + name
}

func parseShortcutChord(text string) shortcutChord {
	if text == "?" {
		return shortcutChord{ui.Shift, ui.KeySlash}
	}
	parts := strings.Split(text, "+")
	var chord shortcutChord
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "Mod":
			chord.mods |= ui.Cmd
		case "Ctrl":
			chord.mods |= ui.Ctrl
		case "Alt":
			chord.mods |= ui.Alt
		case "Shift":
			chord.mods |= ui.Shift
		case "Super":
			chord.mods |= ui.Super
		default:
			return shortcutChord{}
		}
	}
	name := parts[len(parts)-1]
	switch {
	case len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z':
		chord.key = ui.KeyA + ui.Key(name[0]-'A')
	case len(name) == 1 && name[0] >= '0' && name[0] <= '9':
		chord.key = ui.Key0 + ui.Key(name[0]-'0')
	default:
		if value, err := strconv.Atoi(strings.TrimPrefix(name, "F")); strings.HasPrefix(name, "F") && err == nil && value >= 1 && value <= 12 {
			chord.key = ui.KeyF1 + ui.Key(value-1)
		} else {
			chord.key = namedShortcutKeys[name]
		}
	}
	return chord
}

func (chord shortcutChord) rebindable() bool {
	if chord.mods & ^(ui.Cmd|ui.Ctrl|ui.Alt|ui.Shift|ui.Super) != 0 {
		return false
	}
	// Leave navigation, button activation and deletion keys alone unless
	// used with a command modifier. Bare letters and ? match Wails.
	if chord.mods&(ui.Cmd|ui.Ctrl|ui.Alt|ui.Super) == 0 {
		switch chord.key {
		case ui.KeyEnter, ui.KeySpace, ui.KeyBackspace, ui.KeyDelete, ui.KeyUp, ui.KeyDown,
			ui.KeyLeft, ui.KeyRight, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
			return false
		}
	}
	return shortcutKeyName(chord.key) != ""
}

type desktopShortcuts struct {
	overrides         repoconfig.ShortcutOverrides
	loadErr           bool
	saving            bool
	feedback          string
	revision          uint64
	invalidateWindows func()
}

func (d *Desktop) shortcutState() *desktopShortcuts {
	if d.sharedShortcuts != nil {
		return d.sharedShortcuts
	}
	return &d.shortcuts
}

func loadDesktopShortcuts() desktopShortcuts {
	overrides, err := repoconfig.LoadShortcuts()
	if err != nil {
		log.Printf("loom: load keyboard shortcuts: %v", err)
		return desktopShortcuts{loadErr: true, feedback: "Could not load shortcuts. Default shortcuts are in use."}
	}
	// Keep overrides for actions from newer versions, but do not activate
	// invalid chords or ones that conflict with current default bindings.
	d := Desktop{shortcuts: desktopShortcuts{overrides: overrides}}
	var rejected []string
	for id, label := range overrides {
		chord := parseShortcutChord(label)
		if _, known := customizableShortcuts[id]; known && (!chord.rebindable() || d.shortcutConflict(id, chord) != "") {
			rejected = append(rejected, id)
		}
	}
	for _, id := range rejected {
		delete(overrides, id)
	}
	if len(rejected) > 0 {
		log.Printf("loom: ignored %d malformed or conflicting shortcuts", len(rejected))
		d.shortcutState().feedback = "Invalid or conflicting shortcuts use their defaults."
	}
	return d.shortcuts
}

func (d *Desktop) shortcutConflict(id string, chord shortcutChord) string {
	for _, action := range paletteCatalogSpecs() {
		if action.ID == id {
			continue
		}
		if parseShortcutChord(action.Shortcut) == chord {
			return action.Label
		}
		for _, alternative := range action.Shortcuts {
			if parseShortcutChord(alternative) == chord {
				return action.Label
			}
		}
		if _, customizable := customizableShortcuts[action.ID]; customizable && parseShortcutChord(d.shortcutState().overrides[action.ID]) == chord {
			return action.Label
		}
	}
	// Keep standard text editing, window and context menu chords reserved.
	if chord.mods == ui.Cmd {
		switch chord.key {
		case ui.KeyA, ui.KeyX:
			return "standard editing"
		case ui.KeyQ, ui.KeyW:
			return "window controls"
		}
	}
	if chord == (shortcutChord{ui.Shift, ui.KeyF10}) {
		return "the context menu"
	}
	return ""
}

func (d *Desktop) effectiveShortcut(id string) (shortcutChord, bool) {
	fallback, ok := customizableShortcuts[id]
	if !ok {
		return shortcutChord{}, false
	}
	if override := parseShortcutChord(d.shortcutState().overrides[id]); override.rebindable() {
		return override, true
	}
	return fallback, true
}

func (d *Desktop) onCustomizableShortcut(id string, fn func()) {
	c := ui.Current()
	if chord, ok := d.effectiveShortcut(id); ok {
		ui.Shortcut(chord.mods, chord.key, func() {
			if !c.FocusTakesText() && !c.ShortcutRepeated() {
				fn()
			}
		})
	}
}

func (d *Desktop) openKeyboardSettingsOnUI() {
	if d.canOpenWorkspaceSettingsOnUI() {
		d.openSettingsOnUI(settingsTabKeyboard, "")
	}
}

func (d *Desktop) observeKeyboardHelp(event ui.InputEvent, questionMark func() bool) {
	// GTK's logical shortcut key cannot tell a literal slash from the
	// question mark. Match the event's layout symbol, not its position.
	c := ui.Current()
	if questionMark == nil || event.Kind != ui.InputKeyDown ||
		(event.Key != ui.KeyUnknown && event.Key != ui.KeySlash) ||
		event.Mods&^ui.Shift != 0 || event.Repeat || c.FocusTakesText() {
		return
	}
	d.runOnUI(func() {
		if d.canvasContextMenu != nil || !d.canOpenWorkspaceSettingsOnUI() {
			return
		}
		if chord, _ := d.effectiveShortcut("show-shortcuts"); chord == customizableShortcuts["show-shortcuts"] && questionMark() {
			d.openKeyboardSettingsOnUI()
		}
	})
}

func (d *Desktop) saveShortcutOnUI(id string, chord shortcutChord) {
	fallback, ok := customizableShortcuts[id]
	state := d.shortcutState()
	if !ok || !d.settingsOpen || state.saving || state.loadErr || d.dispatcher == nil {
		return
	}
	if chord.key != ui.KeyUnknown && !chord.rebindable() {
		state.feedback = "Choose a different key or add a command modifier."
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	if chord.key != ui.KeyUnknown && chord != fallback {
		if conflict := d.shortcutConflict(id, chord); conflict != "" {
			state.feedback = fmt.Sprintf("%s is reserved for %s.", chord.label(), conflict)
			d.deferUIEffect(d.dispatcher.Invalidate)
			return
		}
	}
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		return
	}
	next := make(repoconfig.ShortcutOverrides, len(state.overrides)+1)
	maps.Copy(next, state.overrides)
	if chord.key == ui.KeyUnknown || chord == fallback {
		delete(next, id)
	} else {
		next[id] = chord.label()
	}
	state.saving = true
	state.feedback = "Saving shortcut…"
	dispatcher := d.dispatcher
	d.deferUIEffect(state.invalidateWindows)
	d.deferUIEffect(dispatcher.Invalidate)
	go func() {
		defer workDone()
		err := next.Save()
		if err != nil {
			log.Printf("loom: save keyboard shortcuts: %v", err)
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				state.saving = false
				state.feedback = ""
				if err == nil {
					state.overrides = next
					state.revision++
				}
				d.deferUIEffect(state.invalidateWindows)
				if !d.closed {
					if err != nil {
						d.showWorkspaceActionFailureOnUI("Couldn’t save shortcut", "The previous shortcut is still active. Try again.")
					} else {
						d.clearWorkspaceActionFailureOnUI("Couldn’t save shortcut")
					}
					d.deferUIEffect(dispatcher.Invalidate)
				}
			})
		})
	}()
}
