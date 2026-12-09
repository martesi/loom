//go:build !linux && !windows

package service

import (
	"errors"
	"os"
)

var errConfinedPreviewUnsupported = errors.New("confined preview unavailable on this platform")

func openPreviewRoot(string) (*os.Root, error) { return nil, errConfinedPreviewUnsupported }
func openPreviewFile(*confinedPreview, string) (*os.File, error) {
	return nil, errConfinedPreviewUnsupported
}
func openPreviewSource(*confinedPreview, string) (*os.File, error) {
	return nil, errConfinedPreviewUnsupported
}

func statPreviewFile(*confinedPreview, string) (os.FileInfo, error) {
	return nil, errConfinedPreviewUnsupported
}

func openRenditionSource(p *confinedPreview, path string) (*os.File, error) {
	return openPreviewFile(p, path)
}
