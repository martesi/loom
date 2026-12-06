//go:build !linux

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
