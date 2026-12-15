//go:build !linux && !windows

package service

import "os"

func pinLightboxLinkTarget(*confinedPreview, string) (*os.File, error) {
	return nil, errInvalidPreviewFile
}

func openPinnedLightboxLinkTarget(*confinedPreview, *os.File) (*os.File, error) {
	return nil, errInvalidPreviewFile
}
