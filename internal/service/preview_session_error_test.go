package service

import (
	"database/sql"
	"errors"
	"io"
	"os"
	"testing"
)

func TestPreviewSessionErrorPreservesJoinedCauses(t *testing.T) {
	for _, operation := range []struct {
		outcome previewOutcome
		err     error
	}{
		{previewMiss, sql.ErrNoRows},
		{previewMiss, os.ErrNotExist},
		{previewBusy, errPreviewSnapshotBusy},
	} {
		outcome, err := finishPreviewOutcome(operation.outcome, operation.err, io.ErrClosedPipe, nil)
		if outcome != previewFailed || !errors.Is(err, operation.err) || !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("lost classification or causes: %v %v", outcome, err)
		}
	}
}
