package service

import (
	"context"
	"errors"
	"image"
	"os"
	"syscall"
	"testing"
)

func TestCanRetrySmallerPosterPreservesNonEligibilityAndFailures(t *testing.T) {
	for _, c := range []struct {
		name    string
		outcome PreviewOutcome
		err     error
		cleanup bool
		pixels  bool
		want    bool
	}{
		{"missing tier", PreviewMiss, nil, false, false, true},
		{"linked refusal", PreviewFailed, errInvalidPreviewFile, false, false, true},
		{"bare ELOOP", PreviewFailed, syscall.ELOOP, false, false, true},
		{"single joined confinement refusal", PreviewFailed, errors.Join(errInvalidPreviewFile, nil), false, false, true},
		{"joined confinement failure", PreviewFailed, errors.Join(errInvalidPreviewFile, os.ErrPermission), false, false, false},
		{"cleanup failure", PreviewFailed, errInvalidPreviewFile, true, false, false},
		{"database or backend failure", PreviewFailed, errors.New("backend failure"), false, false, false},
		{"permission failure", PreviewFailed, os.ErrPermission, false, false, false},
		{"canceled", PreviewCanceled, context.Canceled, false, false, false},
		{"busy", PreviewBusy, nil, false, false, false},
		{"ready", PreviewReady, nil, false, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			result := PreviewResult{Outcome: c.outcome, CleanupFailed: c.cleanup}
			if c.pixels {
				result.Image = image.NewRGBA(image.Rect(0, 0, 1, 1))
			}
			if got := CanRetrySmallerPoster(result, c.err); got != c.want {
				t.Fatalf("eligible = %t, want %t", got, c.want)
			}
		})
	}
}
