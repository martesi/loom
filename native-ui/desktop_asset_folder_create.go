package nativeui

import (
	"errors"
	"io/fs"
	"log"
	"path/filepath"
	"slices"
	"strings"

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
	nameField  ui.Handle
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

func (d *Desktop) renderAssetFolderCreate(c *ui.Context) {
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
	open := true
	modal := ui.Modal(c, &open, func() {
		ui.Column(c).Width(350).MaxWidth(350).Padding(16).Gap(12).Background(c.Theme().Surface).Children(func() {
			ui.Text(c, "New folder").FontSize(16).FontWeight(650)
			ui.Text(c, "Create in: "+parent).Wrap()
			ui.TextInput(c, &s.name).FillWidth().Label("Folder name").Disabled(s.busy).Bind(&s.nameField)
			if s.focusName {
				s.nameField.Focus(c)
				s.focusName = false
			}
			if s.message != "" {
				ui.Text(c, s.message).Wrap()
			}
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Cancel").Disabled(s.busy).Clicked() {
					open = false
				}
				if ui.Button(c, "Create folder").Disabled(s.busy || strings.TrimSpace(s.name) == "").Clicked() {
					d.submitAssetFolderCreateOnUI(s)
				}
			})
		})
	})
	modal.Label("New folder")
	if !s.busy && (!open || modal.Dismissed()) {
		d.folderCreate = nil
		d.pageFocus.Focus(c)
	}
}
