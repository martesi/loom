//go:build !linux && !windows

package service

import (
	"context"
	"image"
)

func rememberPickedLink(string, int64, string, string, nativeImportSource, bool) error {
	return nil
}

func (*previewSession) pickedLinkedOriginal(context.Context, PreviewRequest, previewSnapshotRow) (image.Image, *PreviewAnimation, string, bool, error) {
	return nil, nil, "", false, nil
}
