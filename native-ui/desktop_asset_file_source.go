package nativeui

import (
	"slices"

	"loom/internal/service"
)

type assetFileSource struct {
	path, fingerprint string
	revision          int64
}

func fileActionSource(row service.LibraryRow) assetFileSource {
	if row.Missing || row.Trashed {
		return assetFileSource{}
	}
	return assetFileSource{row.FilePath, row.SourceFingerprint, row.SourceRevision}
}

func (d *Desktop) assetFileSourceOnUI(folder *assetFolderView, id int64) assetFileSource {
	if folder != nil {
		if i := slices.IndexFunc(folder.rows, func(row service.LibraryRow) bool { return row.ID == id }); i >= 0 {
			return fileActionSource(folder.rows[i])
		}
		return assetFileSource{}
	}
	row, _ := lightboxAsset(d.workspace, id)
	return fileActionSource(row)
}
