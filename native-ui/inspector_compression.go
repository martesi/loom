package nativeui

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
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
		service.InspectorImageCompressionSupported(asset.FilePath)
}

func (d *Desktop) renderInspectorCompression(c *ui.Context, s *inspectorState) {
	if _, ready := d.inspectorCompressionSourceOnUI(s); !ready {
		return
	}
	options := []string{"WebP", "JPEG", "AVIF", "PNG"}
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		disabled := s.busy || s.confirm
		ui.Select(c, &s.compressionFormat, options).Label("Compression format").Grow(1).Disabled(disabled)
		if ui.Button(c, "Compress copy").Disabled(disabled).Clicked() {
			d.startInspectorCompressionOnUI(s)
		}
	})
}

func (d *Desktop) startInspectorCompressionOnUI(s *inspectorState) {
	asset, ready := d.inspectorCompressionSourceOnUI(s)
	if !ready || s.busy || s.confirm {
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
	request := service.MediaTranscodeRequest{TargetExt: extension}
	repository := d.workspace.Repository
	d.closeInspectorOnUI()
	d.startNativeMediaImportWithContextOnUI(repository, false, func(ctx context.Context) ([]int64, error) {
		ids, err := service.CompressInspectorImageCopy(ctx, repository.Path, asset, request)
		if err != nil {
			log.Printf("native inspector operation=compress_copy cause_type=%T: %v", err, err)
			if errors.Is(err, service.ErrStaleImagePath) {
				return nil, errors.New("The original image changed. Refresh the repository and try again.")
			}
			return nil, errors.New("Could not compress the image. Check that FFmpeg is installed and the original is available.")
		}
		return ids, nil
	})
}
