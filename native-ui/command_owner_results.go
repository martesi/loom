package nativeui

import "loom/internal/service"

func (o *repositoryCommandOwner) setNavigationResult(id uint64, result *desktopNavigationPayload) {
	o.mu.Lock()
	if item := o.byID[id]; item != nil && item.command.kind == navigateCommand && item.status == commandRunning {
		item.navigation = result
	}
	o.mu.Unlock()
}

func (o *repositoryCommandOwner) setRescanResult(id uint64, result *desktopRescanPayload) {
	o.mu.Lock()
	if item := o.byID[id]; item != nil && item.command.kind == rescanCommand && item.status == commandRunning {
		item.rescan = result
	}
	o.mu.Unlock()
}

func (o *repositoryCommandOwner) setArrangeResult(id uint64, result *desktopArrangePayload) {
	o.mu.Lock()
	if item := o.byID[id]; item != nil && item.command.kind == arrangeCommand && item.status == commandRunning {
		item.arrange = result
	}
	o.mu.Unlock()
}

func (o *repositoryCommandOwner) setModeResult(id uint64, result *desktopModePayload) {
	o.mu.Lock()
	if item := o.byID[id]; item != nil && item.command.kind == canvasModeCommand && item.status == commandRunning {
		item.mode = result
	}
	o.mu.Unlock()
}

func (o *repositoryCommandOwner) setCameraResult(id uint64, viewport service.Viewport) {
	o.mu.Lock()
	if item := o.byID[id]; item != nil && item.command.kind == setCameraCommand && item.status == commandRunning {
		copy := viewport
		item.cameraResult = &copy
	}
	o.mu.Unlock()
}
