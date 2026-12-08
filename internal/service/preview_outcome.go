package service

import "errors"

// The outcome, not errors.Is, is authoritative for presentation and retry.
type previewOutcome uint8

const (
	previewReady previewOutcome = iota
	previewMiss
	previewBusy
	previewCanceled
	previewFailed
)

// operation is assigned at the operation boundary. Cleanup errors are never
// interpreted as expected outcomes, regardless of their wrapped values.
func finishPreviewOutcome(operation previewOutcome, operationErr, cleanupErr, cancelErr error) (previewOutcome, error) {
	err := errors.Join(operationErr, cleanupErr, cancelErr)
	if cleanupErr != nil || operation == previewFailed || (operation == previewReady && operationErr != nil) {
		return previewFailed, err
	}
	if cancelErr != nil || operation == previewCanceled {
		return previewCanceled, err
	}
	return operation, err
}
