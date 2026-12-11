//go:build !linux && !windows

package service

import "context"

func (s *PreviewSession) LookupPickerCopyPNG(context.Context, PreviewRequest) (PreviewResult, bool, error) {
	return PreviewResult{}, false, nil
}

func (s *PreviewSession) lookupClipboardPosterPNG(context.Context, PreviewRequest) (PreviewResult, bool, error) {
	return PreviewResult{}, false, nil
}

func (s *PreviewSession) LookupLightboxPickerPNG(context.Context, PreviewRequest, string, int64, string) (PreviewResult, bool, error) {
	return PreviewResult{}, false, nil
}
