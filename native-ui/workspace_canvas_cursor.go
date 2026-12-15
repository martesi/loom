package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func bindCanvasCursor(host ui.Element, pageFocus *ui.Element, frame *ui.Memo[canvasFrame]) {
	ctx := ui.Current()
	point := ui.NewSignal(ui.Point{X: -1, Y: -1})
	host.OnPointerMove(func(x, y float32) { point.Set(ui.Point{X: x, Y: y}) })
	host.Style(s.Dynamic(func() s.Attr {
		state := frame.Get()
		if active := canvasGestureCursor(state.gesture); active != 0 {
			return s.Cursor(active)
		}
		// Follow modifier changes even when the pointer stays in place.
		ctx.KeysDown()
		mods := ctx.Modifiers()
		switch {
		case pendingCanvasLink(state.linkTool):
			return s.Cursor(s.CursorCrosshair)
		case ctx.KeyDown(ui.KeySpace) && (host.Focused() || pageFocus != nil && pageFocus.Focused()):
			return s.Cursor(s.CursorGrab)
		case mods&ui.Shift != 0:
			return s.Cursor(s.CursorCrosshair)
		}
		if mods&(ui.Shift|ui.Ctrl|ui.Super) == 0 && pointInsideCanvasRect(state.groupGrab, point.Get()) {
			return s.Cursor(s.CursorGrab)
		}
		return s.Cursor(s.CursorDefault)
	}))
}

func canvasGestureCursor(g canvasPointerGesture) s.CursorShape {
	switch {
	// A stationary middle press (or Space + primary) is ready to pan.
	case g.pan && (g.button == 0 || g.button == 2) && !g.moved():
		return s.CursorGrab
	// A stationary secondary press can open the context menu instead.
	case g.pan && (g.button != 1 || g.dragged), g.move != nil:
		return s.CursorGrabbing
	case g.linkStarted() && g.linkError != "":
		return s.CursorNotAllowed
	case g.linkStarted(), g.shift && g.marqueeStarted():
		return s.CursorCrosshair
	}
	return 0
}

func canvasCardCursor(frame canvasFrame, card displayedCanvasBox) s.CursorShape {
	if canvasGestureCursor(frame.gesture) != 0 {
		return 0 // Follow the Canvas while a drag retains ownership.
	}
	if pendingCanvasLink(frame.linkTool) {
		if card.item.ID == frame.primary || card.item.Missing {
			return s.CursorNotAllowed
		}
		return s.CursorPointer
	}
	if frame.moveReady {
		return s.CursorGrab
	}
	return s.CursorPointer
}
