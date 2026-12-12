package nativeui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	inputPointerMove ui.InputKind = 128 + iota
	inputScroll
	inputZoom
)

// surfaceInput keeps gesture math independent from which MyGo handler
// delivered the input. Points are in the drawing surface, not the child.
type surfaceInput struct {
	Kind                       ui.InputKind
	X, Y, DX, DY, Scale        float32
	Button, Clicks             int
	Key                        ui.Key
	Mods                       ui.Modifiers
	Time                       time.Time
	Canceled, Momentum, Repeat bool
}

func bindSurfaceInput(surface, target ui.Element, input func(surfaceInput) bool) {
	c := ui.Current()
	target.OnPointer(func(event ui.PointerEvent) {
		bounds := surface.Bounds()
		kind := ui.InputPointerUp
		switch event.Kind {
		case ui.PointerPress:
			kind = ui.InputPointerDown
		case ui.PointerMove:
			kind = inputPointerMove
		}
		input(surfaceInput{
			Kind: kind, X: event.Window.X - bounds.X, Y: event.Window.Y - bounds.Y,
			Button: event.Button, Clicks: event.Clicks, Mods: event.Mods,
			Time: c.Now(), Canceled: event.Kind == ui.PointerCancel,
		})
	})
	if surface != target {
		return
	}
	surface.OnKey(func(event ui.KeyEvent) bool {
		return input(surfaceInput{Kind: ui.InputKeyDown, Key: event.Key, Mods: event.Mods, Repeat: event.Repeat, Time: c.Now()})
	})
	surface.OnScroll(func(event ui.ScrollEvent) bool {
		return input(surfaceInput{
			Kind: inputScroll, X: event.X, Y: event.Y,
			DX: event.DX, DY: event.DY, Momentum: event.Momentum, Mods: event.Mods, Time: c.Now(),
		})
	})
	surface.OnPinch(func(event ui.Pinch) {
		input(surfaceInput{Kind: inputZoom, X: event.X, Y: event.Y, Scale: event.Scale, Time: c.Now()})
	})
}
