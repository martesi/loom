package nativeui

import (
	"context"
	"errors"
	"strings"
)

const canvasModeErrorPrefix = "Couldn’t switch to "

func (d *Desktop) canvasModePendingTargetOnUI() string {
	if d.modeCommandID != 0 && d.modeTarget != d.currentCanvasMode() {
		return d.modeTarget
	}
	return ""
}

// Do not start alongside an already admitted write or an open modal.
func (d *Desktop) canvasModeChangeStartBlockedOnUI() bool {
	if d.competingTrashModalOnUI() || d.trashConfirmation != nil || d.paletteRescanPending ||
		d.paletteRescanCommandID != 0 || d.assetLifecycleCommandID != 0 || d.mediaPickerPending ||
		d.assetFolderMovePendingOnUI() || d.inspector != nil && d.inspector.busy && !d.inspector.reading {
		return true
	}
	return d.settingsPendingSaves != 0
}

func (d *Desktop) beginCanvasModeSwitchOnUI() {
	d.canvasPointer = canvasPointerGesture{}
	d.canvasContextMenu = nil
	d.announceCanvasModeOnUI("Switching to " + canvasModeLabel(d.modeTarget) + " mode, calculating layout.")
	if d.revealNotice != nil && strings.HasPrefix(d.revealNotice.Peek().title, canvasModeErrorPrefix) {
		d.revealNotice.Set(revealErrorNotice{})
	}
}

func (d *Desktop) reportCanvasModeFailureOnUI(target string, cause error) {
	if d.revealNotice == nil {
		return
	}
	reason := "The layout could not be updated. Try again."
	if errors.Is(cause, context.DeadlineExceeded) {
		reason = "Layout calculation timed out."
	}
	d.revealNotice.Set((revealErrorNotice{title: canvasModeErrorPrefix + canvasModeLabel(target), reason: reason, generation: d.generation}).newOccurrence())
}

func canvasModeLabel(mode string) string {
	if mode == string(workspaceToolbarEdit) {
		return "Edit"
	}
	return "View"
}

func (d *Desktop) announceCanvasModeOnUI(message string) {
	for presentation := range d.presentations {
		c := presentation.context
		d.deferUIEffect(func() { c.Post(func() { c.Announce(message) }) })
	}
}
