package nativeui

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type assetFolderRenameDialog struct {
	source     *WorkspaceData
	generation uint64
	folder     *assetFolderView
	drawer     bool
	target     service.LibraryRow
	name       string
	message    string
	running    bool
	focus      bool
}

func (s *assetFolderRenameDialog) workspaceCurrent(d *Desktop) bool {
	return !d.closed && d.workspace == s.source && d.generation == s.generation
}

func (s *assetFolderRenameDialog) current(d *Desktop) bool {
	return s.workspaceCurrent(d) && d.assetsNavigatorSurfaceCurrentOnUI(s.drawer) && d.assetFolder == s.folder
}

func assetFolderRenameAllowed(row service.LibraryRow) bool {
	return row.ID > 0 && !row.Missing && !row.Trashed && row.FilePath != "" && row.FileName != ""
}

func (d *Desktop) openAssetFolderRenameOnUI(id int64, drawer bool) {
	if d.assetFolder == nil || !d.assetLifecycleReadyOnUI() || d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return
	}
	rows := d.assetMenuRowsForSurfaceOnUI(id, drawer)
	if len(rows) != 1 || !assetFolderRenameAllowed(rows[0]) {
		return
	}
	d.assetFolderRename = &assetFolderRenameDialog{
		source: d.workspace, generation: d.generation, folder: d.assetFolder, drawer: drawer, target: rows[0],
		name: rows[0].FileName, focus: true,
	}
}

func (d *Desktop) renderAssetFolderRename(read func() assetDialogsPresentation) {
	state := d.assetFolderRename
	if state == nil {
		return
	}
	// Resizing can hide the drawer while a rename is still writing.
	if !state.workspaceCurrent(d) || !state.running && !state.current(d) {
		d.assetFolderRename = nil
		return
	}
	open := ui.NewSignal(true)
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label("Rename")
		ui.Column().Style(style.Width(350), style.MaxWidth(350), style.Padding(12), style.Gap(10)).Children(func() {
			ui.Text("Rename").Style(style.FontSize(18), style.FontWeight(650))
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep state.name in a *ui.Signal and pass it
			name := ui.NewSignal(state.name)
			field := ui.TextInput(name)
			field.Label("Rename file").Style(style.Width(style.Fill)).Disabled(func() bool { return read().renameRunning })
			field.OnChange(func() { state.name = name.Get() })
			if state.focus {
				// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
				field.AutoFocus()
				state.focus = false
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			ui.Watch(func() bool { return read().renameRunning }, func(busy, wasBusy bool) {
				if !busy && wasBusy && read().renameMessage != "" {
					field.Focus()
				}
			})
			ui.DynamicOn(func() string { return read().renameMessage }, func(message string) {
				if message != "" {
					ui.Text(message).Role(ui.RoleStatus)
				}
			})
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Button("Cancel").Disabled(func() bool { return read().renameRunning }).OnClick(func() {
					open.Set(false)
				})
				ready := func() bool {
					value := strings.TrimSpace(name.Get())
					return !read().renameRunning && value != "" && value != state.target.FileName && d.assetLifecycleReadyOnUI()
				}
				submit := func() {
					d.runOnUI(func() {
						if ready() {
							d.submitAssetFolderRenameOnUI(state, strings.TrimSpace(name.Get()))
						}
					})
				}
				label := func() string {
					if read().renameRunning {
						return "Renaming…"
					}
					return "Rename"
				}
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				ui.Button(label).Disabled(func() bool { return !ready() }).OnClick(submit)
				field.OnSubmit(submit)
			})
		})
	})
	d.watchDialogClose(open, func() bool { return !state.running }, func() {
		if d.assetFolderRename == state {
			d.closeAssetFolderRenameOnUI(state)
		}
	})
}

func (d *Desktop) closeAssetFolderRenameOnUI(state *assetFolderRenameDialog) {
	d.assetFolderRename = nil
	if state.current(d) {
		state.folder.revealID = state.target.ID
		d.assetFolderFocus = state.folder
		if state.drawer {
			d.canvasDrawers.assetsRevealID = state.target.ID
		}
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) submitAssetFolderRenameOnUI(state *assetFolderRenameDialog, name string) {
	if d.assetFolderRename != state || state.running || !state.current(d) || !d.assetLifecycleReadyOnUI() {
		return
	}
	rows := d.assetMenuRowsForSurfaceOnUI(state.target.ID, state.drawer)
	if len(rows) != 1 || !assetFolderRenameAllowed(rows[0]) || rows[0].FilePath != state.target.FilePath ||
		rows[0].SourceRevision != state.target.SourceRevision || rows[0].SourceFingerprint != state.target.SourceFingerprint {
		state.message = "The selected file changed or is unavailable. Close this dialog and select it again."
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	state.running, state.message = true, ""
	path, target := state.source.Repository.Path, state.target
	go func() {
		defer done()
		updated, err := renameAssetAndReadback(path, target.ID, target.FilePath, name)
		d.dispatch(state.generation, func() {
			if !state.workspaceCurrent(d) {
				return
			}
			// Reconcile the verified write even when its initiating surface is gone.
			if updated != nil && (err == nil || errors.Is(err, service.ErrImageRenameUnconfirmed)) {
				d.updateRenamedAssetOnUI(target.FilePath, *updated)
			}
			state.running = false
			if d.assetFolderRename != state {
				return
			}
			if err == nil && updated != nil {
				d.closeAssetFolderRenameOnUI(state)
				return
			}
			state.message = renameAssetFeedback(updated, err)
			if !state.current(d) {
				d.errorText = state.message
				d.closeAssetFolderRenameOnUI(state)
			}
		})
	}()
}
