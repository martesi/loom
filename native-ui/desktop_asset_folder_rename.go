package nativeui

import (
	"errors"
	"strings"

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

func (d *Desktop) renderAssetFolderRename(c *ui.Context) {
	state := d.assetFolderRename
	if state == nil {
		return
	}
	// Resizing can hide the drawer while a rename is still writing.
	if !state.workspaceCurrent(d) || !state.running && !state.current(d) {
		d.assetFolderRename = nil
		return
	}
	open := true
	dialog := ui.Modal(c, &open, func() {
		ui.Column(c).Width(350).MaxWidth(350).Padding(12).Gap(10).Children(func() {
			ui.Text(c, "Rename").FontSize(18).FontWeight(650)
			field := ui.TextInput(c, &state.name).FillWidth().Label("Rename file").Disabled(state.running)
			if state.focus {
				field.Focus()
				state.focus = false
			}
			if state.message != "" {
				ui.Text(c, state.message).Role(ui.RoleStatus).Wrap()
			}
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Cancel").Disabled(state.running).Clicked() {
					open = false
				}
				name := strings.TrimSpace(state.name)
				ready := !state.running && name != "" && name != state.target.FileName && d.assetLifecycleReadyOnUI()
				label := "Rename"
				if state.running {
					label = "Renaming…"
				}
				if (ui.Button(c, label).Disabled(!ready).Clicked() || field.Submitted()) && ready {
					d.submitAssetFolderRenameOnUI(state, name)
				}
			})
		})
	})
	dialog.Label("Rename")
	if !state.running && (!open || dialog.Dismissed()) {
		d.closeAssetFolderRenameOnUI(state)
	}
}

func (d *Desktop) closeAssetFolderRenameOnUI(state *assetFolderRenameDialog) {
	d.assetFolderRename = nil
	if state.current(d) {
		state.folder.revealID = state.target.ID
		d.assetFolderFocus = state.folder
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
