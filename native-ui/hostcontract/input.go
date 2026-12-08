// Package hostcontract defines the standalone geometry boundary for a native
// canvas host. It does not connect a renderer or persist workspace state.
package hostcontract

import "github.com/egoist/mygo/ui"

// ForwardInputToHost converts an event from a descendant's target-local
// coordinates to the host's target-local coordinates. The caller must first
// verify HostChainPreconditions for the entire path: translations from layout
// rectangles are not valid across transformed or scrolled ancestors.
func ForwardInputToHost(event ui.InputEvent, hostLayout, targetLayout ui.Rect) (ui.InputEvent, bool) {
	host := fromUIRect(hostLayout)
	target := fromUIRect(targetLayout)
	if !validRect(host) || !validRect(target) {
		return ui.InputEvent{}, false
	}
	switch event.Kind {
	case ui.InputPointerDown, ui.InputPointerUp, ui.InputPointerMove, ui.InputScroll, ui.InputZoom:
		event.X += float32(target.X - host.X)
		event.Y += float32(target.Y - host.Y)
	}
	return event, true
}

func fromUIRect(rect ui.Rect) Rect {
	return Rect{X: float64(rect.X), Y: float64(rect.Y), W: float64(rect.W), H: float64(rect.H)}
}
