// Package hostcontract defines the standalone geometry boundary for a native
// canvas host. It does not connect a renderer or persist workspace state.
package hostcontract

import "github.com/egoist/mygo/ui"

// ForwardPointToHost converts a point from a descendant to the host's
// local coordinates. First verify HostChainPreconditions for the full path.
func ForwardPointToHost(at ui.Point, hostLayout, targetLayout ui.Rect) (ui.Point, bool) {
	host := fromUIRect(hostLayout)
	target := fromUIRect(targetLayout)
	if !validRect(host) || !validRect(target) {
		return ui.Point{}, false
	}
	at.X += float32(target.X - host.X)
	at.Y += float32(target.Y - host.Y)
	return at, true
}

func fromUIRect(rect ui.Rect) Rect {
	return Rect{X: float64(rect.X), Y: float64(rect.Y), W: float64(rect.W), H: float64(rect.H)}
}
