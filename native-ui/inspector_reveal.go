package nativeui

import (
	"context"
	"log"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderInspectorShowInFileManager(c *ui.Context, owner *inspectorState) {
	if d.revealInFileManager == nil || len(owner.records) != 1 {
		return
	}
	_, path := d.assetFolderRevealTargetOnUI()
	if ui.Button(c, "Show in File Manager").Disabled(path == "" || owner.busy || owner.confirm).Clicked() {
		d.showInFileManagerOnUI(owner)
	}
}

func (d *Desktop) showInFileManagerOnUI(owner *inspectorState) {
	scope, path := d.assetFolderRevealTargetOnUI()
	open := d.revealInFileManager
	if path == "" || open == nil || d.inspector != owner || d.palette.Open ||
		owner != nil && (owner.busy || owner.confirm) {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	revision := d.paletteContextRevision
	current := func() bool {
		_, live := d.assetFolderRevealTargetOnUI()
		return d.paletteContextRevision == revision && live == path && !d.palette.Open &&
			d.inspector == owner && d.inspectorScopeCurrentOnUI(scope)
	}
	showError := func(err error, message string) {
		if !current() {
			return
		}
		log.Printf("native inspector operation=reveal_file cause_type=%T: %v", err, err)
		if owner != nil {
			owner.message = message
		} else {
			d.errorText = message
		}
	}
	go func() {
		defer done()
		err := service.CheckAssetFileLocation(context.Background(), scope.path, scope.ids[0], path)
		d.dispatch(scope.generation, func() {
			if !current() {
				return
			}
			if err != nil {
				showError(err, "Could not show the file. Check that it is still available.")
				return
			}
			d.deferUIEffect(func() {
				go func() {
					if err := open(path); err != nil {
						d.dispatch(scope.generation, func() {
							showError(err, "Could not start the system file manager.")
						})
					}
				}()
			})
		})
	}()
}
