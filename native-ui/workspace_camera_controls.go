package nativeui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func cameraControls(c *ui.Context, viewport service.Viewport, actions workspaceActions, theme *ui.Theme) {
	controls := []struct {
		label string
		shift float64
	}{
		{label: "←", shift: 120}, {label: "→", shift: -120}, {label: "↑", shift: 0}, {label: "↓", shift: 0},
	}
	for i, control := range controls {
		if ui.Button(c, control.label).Clicked() && actions.ChangeCamera != nil {
			next := viewport
			switch i {
			case 0:
				next.X += control.shift
			case 1:
				next.X += control.shift
			case 2:
				next.Y += 120
			case 3:
				next.Y -= 120
			}
			actions.ChangeCamera(next)
		}
	}
	for _, control := range []struct {
		label  string
		factor float64
	}{{"−", 1 / 1.2}, {"+", 1.2}} {
		if ui.Button(c, control.label).Clicked() && actions.ChangeCamera != nil {
			actions.ChangeCamera(zoomViewport(viewport, control.factor))
		}
	}
	if ui.Button(c, "Reset camera").Clicked() && actions.ChangeCamera != nil {
		// Keep reset's origin behavior until this toolbar can read committed
		// canvas-host bounds and prove the Wails reset center across resizes.
		actions.ChangeCamera(service.Viewport{Zoom: 1})
	}
	ui.Textf(c, "%.0f%%", viewport.Zoom*100).FontSize(11).TextColor(theme.TextMuted)
	status := "Camera ready."
	if actions.CameraStatus != "" {
		status = actions.CameraStatus
	}
	statusColor := theme.TextMuted
	if strings.HasPrefix(status, "Camera not saved:") {
		statusColor = theme.Danger
	}
	ui.Text(c, status).FontSize(11).TextColor(statusColor)
}

func zoomViewport(viewport service.Viewport, factor float64) service.Viewport {
	viewport.Zoom = max(0.05, min(4.0, viewport.Zoom*factor))
	return viewport
}
