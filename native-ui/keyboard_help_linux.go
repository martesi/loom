package nativeui

import (
	"sync"

	"github.com/ebitengine/purego"
)

// beta.12 reports '?' as KeyUnknown and only delivers committed text to
// text clients. During ObserveInput, GTK4's controller on the focused MyGo
// widget still owns the GdkEvent. Read its layout symbol, never a key position.
func nativeQuestionMark(d *Desktop) func() bool {
	return func() bool {
		host, ok := d.dispatcher.(windowDispatcher)
		if !ok || host.window == nil {
			return false
		}
		read := gtkQuestionMark()
		return read != nil && read(host.window.NativeHandle())
	}
}

var gtkQuestionMark = sync.OnceValue(func() func(uintptr) bool {
	var focus, controllers, current func(uintptr) uintptr
	var item func(uintptr, uint32) uintptr
	var eventType, keyval func(uintptr) uint32
	var unref func(uintptr)
	for name, fn := range map[string]any{
		"gtk_window_get_focus":                   &focus,
		"gtk_widget_observe_controllers":         &controllers,
		"g_list_model_get_item":                  &item,
		"gtk_event_controller_get_current_event": &current,
		"gdk_event_get_event_type":               &eventType,
		"gdk_key_event_get_keyval":               &keyval,
		"g_object_unref":                         &unref,
	} {
		symbol, err := purego.Dlsym(purego.RTLD_DEFAULT, name)
		if err != nil {
			return nil
		}
		purego.RegisterFunc(fn, symbol)
	}
	return func(window uintptr) bool {
		if window == 0 {
			return false
		}
		widget := focus(window)
		if widget == 0 {
			return false
		}
		model := controllers(widget)
		if model == 0 {
			return false
		}
		defer unref(model)
		const gdkKeyPress = 4
		for i := uint32(0); ; i++ {
			controller := item(model, i)
			if controller == 0 {
				return false
			}
			// Current event is borrowed; only the model and its items
			// are owned by this lookup.
			event := current(controller)
			question := event != 0 && eventType(event) == gdkKeyPress && keyval(event) == '?'
			unref(controller)
			if question {
				return true
			}
		}
	}
})
