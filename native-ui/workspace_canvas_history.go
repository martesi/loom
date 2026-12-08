package nativeui

import "github.com/egoist/mygo/ui"

func (d *Desktop) canvasHistoryActionOnUI() func(string) {
	if !d.canvasEditReadyOnUI() {
		return nil
	}
	return d.runCanvasHistoryOnUI
}

func (d *Desktop) runCanvasHistoryOnUI(action string) {
	if !d.canvasEditReadyOnUI() {
		return
	}
	d.canvasPointer = canvasPointerGesture{}
	d.queueCanvasEditOnUI(canvasEditRequest{history: action})
}

func (d *Desktop) installCanvasHistoryShortcuts(c *ui.Context) {
	if !d.canvasEditReadyOnUI() {
		return
	}
	c.OnWindowShortcut(ui.Cmd, ui.KeyZ, func() { d.runOnUI(func() { d.runCanvasHistoryOnUI("Undo") }) })
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyZ, func() { d.runOnUI(func() { d.runCanvasHistoryOnUI("Redo") }) })
	c.OnWindowShortcut(ui.Ctrl, ui.KeyY, func() { d.runOnUI(func() { d.runCanvasHistoryOnUI("Redo") }) })
}

func canvasHistoryControls(c *ui.Context, action func(string)) {
	for _, label := range []string{"Undo", "Redo"} {
		if ui.Button(c, label).Disabled(action == nil).Clicked() && action != nil {
			action(label)
		}
	}
}
