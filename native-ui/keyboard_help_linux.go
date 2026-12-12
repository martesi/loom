package nativeui

import (
	"sync"

	"github.com/ebitengine/purego"
)

// MyGo drops the keyval of unnamed GTK keys from its input event. Read it
// during the observer callback through GTK's public current-event API.
var gtkQuestionMark = sync.OnceValue(func() func() bool {
	current, err := purego.Dlsym(purego.RTLD_DEFAULT, "gtk_get_current_event")
	if err != nil {
		return nil
	}
	keyval, err := purego.Dlsym(purego.RTLD_DEFAULT, "gdk_event_get_keyval")
	if err != nil {
		return nil
	}
	free, err := purego.Dlsym(purego.RTLD_DEFAULT, "gdk_event_free")
	if err != nil {
		return nil
	}
	var currentEvent func() uintptr
	var eventKeyval func(uintptr, *uint32) int32
	var freeEvent func(uintptr)
	purego.RegisterFunc(&currentEvent, current)
	purego.RegisterFunc(&eventKeyval, keyval)
	purego.RegisterFunc(&freeEvent, free)
	return func() bool {
		event := currentEvent()
		if event == 0 {
			return false
		}
		defer freeEvent(event)
		var key uint32
		return eventKeyval(event, &key) != 0 && key == '?'
	}
})

func nativeQuestionMark() bool {
	read := gtkQuestionMark()
	return read != nil && read()
}
