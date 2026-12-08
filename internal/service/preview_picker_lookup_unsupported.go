//go:build !linux && !windows

package service

import "context"

func (s *PreviewSession) LookupPickerCopyPNG(context.Context, PreviewRequest) (PreviewResult, bool, error) {
	return PreviewResult{}, false, nil
}
