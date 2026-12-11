package nativeui

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"loom/internal/service"
)

type lightboxSavePicker func(name string) (string, error)

func windowLightboxSavePicker(window *mygo.Window) lightboxSavePicker {
	if !service.LightboxExportSupported() {
		return nil
	}
	return func(name string) (string, error) {
		return mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: window, Title: "Save original", DefaultPath: name, ButtonLabel: "Save",
			Filters:           []mygo.FileFilter{{Name: "Original format", Extensions: []string{filepath.Ext(name)}}},
			CreateDirectories: true,
		})
	}
}

type lightboxExport struct {
	asset      service.LibraryRow
	generation uint64
	version    uint64
	page       workspacePage
	folder     *assetFolderView
	cancel     context.CancelFunc
}

func (d *Desktop) lightboxExportReadyOnUI(s *lightboxState, asset service.LibraryRow) bool {
	return service.LightboxExportSupported() && !s.thumbnailOnly && !d.closed && !d.loading && d.lightbox == s && s.repository == d.workspace &&
		d.lightboxSavePicker != nil && !d.mediaPickerPending &&
		d.dispatcher != nil && d.assetLifecycleCommandID == 0 && !d.paletteRescanPending &&
		asset.ID > 0 && asset.ID == s.position.id && !asset.Missing && !asset.Trashed && asset.FilePath != ""
}

func (d *Desktop) cancelLightboxExportOnUI(s *lightboxState) {
	if s.export != nil {
		s.export.cancel()
		s.export = nil
	}
	s.exportStatus = ""
}

func (d *Desktop) saveLightboxOriginalOnUI(s *lightboxState) {
	asset, ok := s.asset(s.position.id)
	if !ok || s.export != nil || d.lightboxSavePending || !d.lightboxExportReadyOnUI(s, asset) {
		return
	}
	if asset.SourceRevision <= 0 || asset.SourceFingerprint == "" {
		s.exportStatus = "Rescan the repository before saving this original."
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	req := &lightboxExport{asset: asset, generation: d.generation, version: d.assetStatusVersion,
		page: d.page, folder: d.assetFolder, cancel: cancel}
	pick, repoPath := d.lightboxSavePicker, s.repository.Repository.Path
	s.export, s.exportStatus, d.lightboxSavePending = req, "", true
	current := func() bool {
		active, ok := s.asset(s.position.id)
		return ok && ctx.Err() == nil && s.export == req &&
			d.generation == req.generation && d.assetStatusVersion == req.version && d.page == req.page &&
			d.assetFolder == req.folder && d.lightboxExportReadyOnUI(s, active) &&
			active.ID == req.asset.ID && active.FilePath == req.asset.FilePath &&
			active.SourceRevision == req.asset.SourceRevision && active.SourceFingerprint == req.asset.SourceFingerprint
	}
	d.deferUIEffect(func() {
		var ready bool
		d.runOnUI(func() {
			ready = current()
			if !ready {
				d.lightboxSavePending = false
				if s.export == req {
					d.cancelLightboxExportOnUI(s)
				}
			}
		})
		if !ready {
			return
		}
		dest, pickerErr := pick(filepath.Base(asset.FilePath))
		d.runOnUI(func() {
			d.lightboxSavePending = false
			if !current() {
				if s.export == req {
					d.cancelLightboxExportOnUI(s)
				}
				return
			}
			if pickerErr != nil || dest == "" {
				d.cancelLightboxExportOnUI(s)
				if pickerErr != nil {
					log.Printf("native lightbox export stage=picker cause_type=%T", pickerErr)
					s.exportStatus = "Could not open the save dialog."
				}
				d.deferUIEffect(d.dispatcher.Invalidate)
				return
			}
			done := d.trackNoOwnerWork()
			if done == nil {
				d.cancelLightboxExportOnUI(s)
				return
			}
			s.exportStatus = "Saving original…"
			d.deferUIEffect(d.dispatcher.Invalidate)
			go func() {
				defer done()
				err := service.SaveLightboxOriginal(ctx, repoPath, req.asset, dest)
				d.dispatch(req.generation, func() {
					if !current() {
						if d.lightbox == s && s.export == req {
							d.cancelLightboxExportOnUI(s)
						}
						return
					}
					d.cancelLightboxExportOnUI(s)
					switch {
					case err == nil:
						s.exportStatus = "Original saved."
					case errors.Is(err, service.ErrLightboxExportCleanup):
						log.Printf("native lightbox export stage=cleanup cause_type=%T", err)
						s.exportStatus = "Original saved. Temporary cleanup did not finish."
					case errors.Is(err, os.ErrExist):
						s.exportStatus = "A file with that name already exists. Choose another name."
					case errors.Is(err, service.ErrLightboxExportPath):
						s.exportStatus = "Choose a new local file with the original extension."
					case errors.Is(err, service.ErrStaleImagePath):
						s.exportStatus = "The original changed or is unavailable."
					default:
						log.Printf("native lightbox export stage=save cause_type=%T", err)
						s.exportStatus = "Could not save the original. Choose another folder and try again."
					}
					d.deferUIEffect(d.dispatcher.Invalidate)
				})
			}()
		})
	})
}
