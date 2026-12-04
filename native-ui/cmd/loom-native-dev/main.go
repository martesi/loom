// Command loom-native-dev runs the opt-in MyGo repository workspace. It is
// intentionally separate from Loom's production Wails and server binaries.
package main

import (
	"context"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/native-ui"
)

type directoryPicker struct{ parent *mygo.Window }

func (p *directoryPicker) PickDirectory(_ context.Context, title string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: p.parent, Title: title, Directory: true, CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func main() {
	picker := &directoryPicker{}
	desktop := nativeui.NewDesktop(picker)
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(mygo.WindowOptions{
			Title: "Loom — Native Workspace (Development)",
			Width: 1200, Height: 800, MinWidth: 680, MinHeight: 480,
			Content: ui.View(desktop.View),
		})
		picker.parent = window
		desktop.AttachWindow(window)
	})
	if err := desktop.RunApp(mygo.App.Run); err != nil {
		log.Fatal(err)
	}
}
