package nativeui

import (
	"math"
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
		button := ui.Button(c, control.label).Disabled(actions.ChangeCamera == nil)
		if button.Clicked() && actions.ChangeCamera != nil {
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
		button := ui.Button(c, control.label).Disabled(actions.ChangeCamera == nil)
		if button.Clicked() && actions.ChangeCamera != nil {
			actions.ChangeCamera(zoomViewport(viewport, control.factor))
		}
	}
	fit := ui.Button(c, "Fit").Disabled(actions.Fit == nil)
	if fit.Clicked() && actions.Fit != nil {
		actions.Fit()
	}
	if selection := ui.Button(c.Key("fit-selection"), "Fit selection").Disabled(actions.FitSelection == nil); selection.Clicked() && actions.FitSelection != nil {
		actions.FitSelection()
	}
	reset := ui.Button(c, "Reset camera").Disabled(actions.ChangeCamera == nil || !validViewport(viewport))
	if reset.Clicked() && actions.ChangeCamera != nil && actions.CanvasHost != nil {
		if next, ok := resetCameraViewport(viewport, actions.CanvasHost.Bounds(c)); ok {
			actions.ChangeCamera(next)
		}
	}
	ui.Textf(c, "%.0f%%", viewport.Zoom*100).FontSize(11).TextColor(theme.TextMuted)
}

func cameraStatus(c *ui.Context, actions workspaceActions, theme *ui.Theme) {
	status := actions.CameraStatus
	if status == "" {
		status = "Camera ready."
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

func resetCameraViewport(viewport service.Viewport, bounds ui.Rect) (service.Viewport, bool) {
	if !validViewport(viewport) || !finiteResetCameraBound(bounds.X) || !finiteResetCameraBound(bounds.Y) ||
		!finiteResetCameraBound(bounds.W) || !finiteResetCameraBound(bounds.H) || bounds.W <= 0 || bounds.H <= 0 {
		return service.Viewport{}, false
	}
	centerX, centerY := float64(bounds.W)/2, float64(bounds.H)/2
	reset := service.Viewport{
		X:    centerX - (centerX-viewport.X)/viewport.Zoom,
		Y:    centerY - (centerY-viewport.Y)/viewport.Zoom,
		Zoom: 1,
	}
	return reset, validViewport(reset)
}

func finiteResetCameraBound(value float32) bool {
	return !math.IsNaN(float64(value)) && !math.IsInf(float64(value), 0)
}
