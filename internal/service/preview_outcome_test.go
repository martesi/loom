package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
)

type broadlyMatchingError struct{}

func (broadlyMatchingError) Error() string { return "unexpected" }
func (broadlyMatchingError) Is(error) bool { return true }

type uncomparablePreviewError []string

func (uncomparablePreviewError) Error() string { return "unexpected" }

func TestPreviewOutcomeCleanupPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		operation                    previewOutcome
		opErr, cleanupErr, cancelErr error
		want                         previewOutcome
	}{
		{"miss", previewMiss, sql.ErrNoRows, nil, nil, previewMiss},
		{"busy", previewBusy, errPreviewSnapshotBusy, nil, nil, previewBusy},
		{"miss and close", previewMiss, sql.ErrNoRows, io.ErrClosedPipe, nil, previewFailed},
		{"busy and close", previewBusy, errPreviewSnapshotBusy, io.ErrClosedPipe, nil, previewFailed},
		{"close wrapping missing", previewReady, nil, fmt.Errorf("close: %w", os.ErrNotExist), nil, previewFailed},
		{"close wrapping cancellation", previewReady, nil, fmt.Errorf("close: %w", context.Canceled), context.Canceled, previewFailed},
		{"cancel over miss", previewMiss, sql.ErrNoRows, nil, context.Canceled, previewCanceled},
		{"unexpected over cancellation", previewFailed, errors.Join(sql.ErrNoRows, broadlyMatchingError{}), nil, context.Canceled, previewFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outcome, err := finishPreviewOutcome(tc.operation, tc.opErr, tc.cleanupErr, tc.cancelErr)
			if outcome != tc.want {
				t.Fatalf("outcome %v, want %v", outcome, tc.want)
			}
			for _, cause := range []error{tc.opErr, tc.cleanupErr, tc.cancelErr} {
				if cause != nil && !errors.Is(err, cause) {
					t.Fatalf("lost cause %v: %v", cause, err)
				}
			}
		})
	}
}

func TestSnapshotOutcomeRejectsArbitraryErrorTrees(t *testing.T) {
	for _, err := range []error{
		broadlyMatchingError{},
		uncomparablePreviewError{"unexpected"},
		errors.Join(sql.ErrNoRows, io.ErrClosedPipe),
		errors.Join(errPreviewSnapshotBusy, context.Canceled),
		fmt.Errorf("unexpected wrapper: %w", os.ErrNotExist),
	} {
		if got := snapshotOperationOutcome(err); got != previewFailed {
			t.Fatalf("accepted untrusted error tree %v as %v", err, got)
		}
	}
}
