package nativeui

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/media"
	"loom/internal/service"
	"loom/internal/store"
)

func (d *Desktop) inspectorCompressionSourceOnUI(s *inspectorState) (service.LibraryRow, bool) {
	if d.inspector != s || !d.inspectorFileSelectionReadyOnUI() ||
		!d.inspectorScopeCurrentOnUI(s.scope) || len(s.records) != 1 || len(s.scope.ids) != 1 ||
		d.mediaPickerPending || d.lightboxSavePending || d.folderCreate != nil ||
		(d.assetFolder != nil && d.assetFolder.pending) {
		return service.LibraryRow{}, false
	}
	image := s.records[0].image
	var asset service.LibraryRow
	if s.scope.folder != nil {
		rows := s.scope.folder.rows
		if index := slices.IndexFunc(rows, func(row service.LibraryRow) bool { return row.ID == image.ID }); index >= 0 {
			asset = rows[index]
		}
	} else {
		asset, _ = lightboxAsset(d.workspace, image.ID)
	}
	rel, err := filepath.Rel(s.scope.path, asset.FilePath)
	return asset, err == nil && filepath.IsLocal(rel) && asset.ID == s.scope.ids[0] &&
		asset.FilePath == image.FilePath && !asset.Missing && !image.Missing && !asset.Trashed &&
		asset.SourceRevision > 0 && asset.SourceFingerprint != "" &&
		service.InspectorCompressionSupported(asset.FilePath)
}

func (d *Desktop) renderInspectorCompression(c *ui.Context, s *inspectorState) {
	asset, ready := d.inspectorCompressionSourceOnUI(s)
	if !ready {
		return
	}
	if s.confirmCompression {
		ui.Text(c, "Replace the original? Undo restores the previous file.")
		ui.Row(c).Gap(6).Children(func() {
			if ui.Button(c, "Cancel replacement").Clicked() {
				s.confirmCompression = false
			}
			if ui.Button(c, "Confirm replacement").Disabled(s.busy || s.confirm).Clicked() {
				d.startInspectorCompressionOnUI(s, true)
			}
		})
		return
	}
	options := []string{"WebP", "JPEG", "AVIF", "PNG"}
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		disabled := s.busy || s.confirm
		if store.IsVideoFile(asset.FilePath) {
			ui.Text(c, "MP4: primary video and audio")
		} else {
			ui.Select(c, &s.compressionFormat, options).Label("Compression format").Grow(1).Disabled(disabled)
		}
		if ui.Button(c, "Compress copy").Disabled(disabled).Clicked() {
			d.startInspectorCompressionOnUI(s, false)
		}
		if service.InspectorReplacementSupported() && ui.Button(c, "Replace original").Disabled(disabled).Clicked() {
			s.confirmCompression = true
		}
	})
}

func (d *Desktop) startInspectorCompressionOnUI(s *inspectorState, replace bool) {
	asset, ready := d.inspectorCompressionSourceOnUI(s)
	if !ready || s.busy || s.confirm || replace != s.confirmCompression || replace && !service.InspectorReplacementSupported() {
		return
	}
	extension := ".webp"
	switch s.compressionFormat {
	case "JPEG":
		extension = ".jpg"
	case "AVIF":
		extension = ".avif"
	case "PNG":
		extension = ".png"
	}
	if store.IsVideoFile(asset.FilePath) {
		extension = ".mp4"
	}
	request := service.MediaTranscodeRequest{TargetExt: extension}
	repository := d.workspace.Repository
	operation := "compress_copy"
	if replace {
		operation = "compress_replace"
	}
	d.closeInspectorOnUI()
	d.startNativeMediaImportWithContextOnUI(repository, false, func(ctx context.Context) ([]int64, error) {
		ids, err := service.CompressInspectorMedia(ctx, repository.Path, asset, request, replace)
		if err != nil {
			log.Printf("native inspector operation=%s cause_type=%T: %v", operation, err, err)
			if errors.Is(err, service.ErrStaleImagePath) {
				if extension == ".mp4" {
					return nil, errors.New("The original video changed. Refresh the repository and try again.")
				}
				return nil, errors.New("The original image changed. Refresh the repository and try again.")
			}
			if errors.Is(err, media.ErrAnimatedStillReplacement) {
				return nil, errors.New("This image is animated. Make a compressed copy to keep the original animation.")
			}
			if errors.Is(err, media.ErrNonPrimaryVideoStreams) {
				return nil, errors.New("This video has extra tracks. Make a compressed copy to keep the full original.")
			}
			if errors.Is(err, store.ErrMoveUnconfirmed) {
				return nil, errors.New("Replacement could not finish. Reopen the repository before trying again.")
			}
			if errors.Is(err, store.ErrMoveCollision) {
				return nil, errors.New("That name is in use. Choose another format or compress a copy.")
			}
			return nil, errors.New("Could not compress the media. Check FFmpeg, the source, and available space.")
		}
		return ids, nil
	})
}
