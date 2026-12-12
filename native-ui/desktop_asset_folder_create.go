package nativeui

import (
	"errors"
	"io/fs"
	"log"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

type assetFolderCreate struct {
	workspace  *WorkspaceData
	folder     *assetFolderView
	generation uint64
	repoPath   string
	parent     string
	selected   int64
	other      []int64
	name       string
	message    string
	busy       bool
	focusName  bool
	nameField  ui.Element
}

func (d *Desktop) assetFolderMutationReadyOnUI() bool {
	return d.assetFolderMutationReadyForSurfaceOnUI(false)
}

func (d *Desktop) assetFolderMutationReadyForSurfaceOnUI(drawer bool) bool {
	inspectorReady := d.inspector == nil ||
		drawer && d.inspector.docked && !d.inspector.busy && !d.inspector.confirm && d.inspector.move == nil
	return d.assetLifecycleReadyOnUI() && d.assetsNavigatorSurfaceCurrentOnUI(drawer) && d.assetFolder != nil &&
		!d.assetFolder.pending && !d.assetFolder.failed && d.assetFolder.mount != nil &&
		inspectorReady && !d.palette.Open && !d.promptLibrary.open && d.trashConfirmation == nil &&
		!d.paletteRescanPending && !d.mediaPickerPending
}

func (d *Desktop) newAssetFolderActionOnUI() func() {
	if !d.assetFolderMutationReadyOnUI() || d.folderCreate != nil {
		return nil
	}
	workspace, folder, generation := d.workspace, d.assetFolder, d.generation
	return func() {
		if !d.assetFolderMutationReadyOnUI() || d.folderCreate != nil ||
			d.workspace != workspace || d.assetFolder != folder || d.generation != generation {
			return
		}
		d.folderCreate = &assetFolderCreate{
			workspace: workspace, folder: folder, generation: generation,
			repoPath: workspace.Repository.Path, parent: folder.path,
			selected: d.selectedID, other: slices.Clone(d.selectedCanvasIDs), focusName: true,
		}
	}
}

func (d *Desktop) assetFolderCreateCurrentOnUI(s *assetFolderCreate) bool {
	return d.folderCreate == s && d.assetFolderMutationReadyOnUI() &&
		d.workspace == s.workspace && d.workspace.Repository.Path == s.repoPath &&
		d.assetFolder == s.folder && d.assetFolder.path == s.parent && d.generation == s.generation &&
		d.selectedID == s.selected && slices.Equal(d.selectedCanvasIDs, s.other)
}

func (d *Desktop) submitAssetFolderCreateOnUI(s *assetFolderCreate) {
	if !d.assetFolderCreateCurrentOnUI(s) || s.busy || strings.TrimSpace(s.name) == "" {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	s.busy, s.message = true, ""
	name, mount := s.name, s.folder.mount
	repoPath, parent, generation := s.repoPath, s.parent, s.generation
	go func() {
		defer done()
		err := store.CreateDirectoryInMountedParent(repoPath, parent, name, mount)
		d.dispatch(generation, func() {
			if !d.assetFolderCreateCurrentOnUI(s) {
				return
			}
			switch {
			case err == nil:
				// Update only the created directory. Do not list media or
				// replace the mounted folder, its rows, or the selection.
				if !slices.Contains(s.folder.dirs, name) {
					s.folder.dirs = append(s.folder.dirs, name)
					slices.Sort(s.folder.dirs)
				}
				d.folderCreate = nil
				d.assetFolderFocus = s.folder
			case errors.Is(err, store.ErrInvalidDirectoryName):
				s.message = "Enter a folder name without a folder path."
			case errors.Is(err, store.ErrDirectoryParentChanged):
				s.message = "The parent folder changed. Reopen it before trying again."
			case errors.Is(err, fs.ErrExist):
				s.message = "A file or folder with that name already exists."
			default:
				log.Printf("native folder operation=create cause_type=%T: %v", err, err)
				s.message = "Could not create the folder."
			}
			s.busy = false
			d.deferUIEffect(d.dispatcher.Invalidate)
		})
	}()
}

func (d *Desktop) renderAssetFolderCreate(read func() assetDialogsPresentation) {
	s := d.folderCreate
	if s == nil {
		return
	}
	if !d.assetFolderCreateCurrentOnUI(s) {
		d.folderCreate = nil
		return
	}
	parent := "Repository root"
	if s.parent != "" {
		parent = filepath.ToSlash(s.parent)
	}
	open := ui.NewSignal(true)
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label("New folder")
		ui.Column().Style(style.Width(350), style.MaxWidth(350), style.Padding(16), style.Gap(12), style.Background(style.Palette.Surface)).Children(func() {
			ui.Text("New folder").Style(style.FontSize(16), style.FontWeight(650))
			ui.Text("Create in: " + parent)
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep s.name in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			name := ui.NewSignal(s.name)
			field := ui.TextInput(name).Label("Folder name").Style(style.Width(style.Fill)).
				Disabled(func() bool { return read().createBusy }).Ref(&s.nameField)
			field.OnChange(func() { s.name = name.Get() })
			if s.focusName {
				field.AutoFocus()
				s.focusName = false
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			ui.Watch(func() bool { return read().createBusy }, func(busy, wasBusy bool) {
				if !busy && wasBusy && read().createMessage != "" {
					field.Focus()
				}
			})
			ui.DynamicOn(func() string { return read().createMessage }, func(message string) {
				if message != "" {
					ui.Text(message).Role(ui.RoleStatus)
				}
			})
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Button("Cancel").Disabled(func() bool { return read().createBusy }).OnClick(func() {
					open.Set(false)
				})
				ui.Button("Create folder").Disabled(func() bool { return read().createBusy || strings.TrimSpace(name.Get()) == "" }).OnClick(func() {
					d.runOnUI(func() { d.submitAssetFolderCreateOnUI(s) })
				})
			})
		})
	})
	d.watchDialogClose(open, func() bool { return !s.busy }, func() {
		if d.folderCreate == s {
			d.folderCreate = nil
			d.pageFocus.Focus()
		}
	})
}
