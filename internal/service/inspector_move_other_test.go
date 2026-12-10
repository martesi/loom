//go:build !windows && !linux

package service

import (
	"errors"
	"testing"
)

func TestInspectorMoveFailsClosedWithoutHandleBasedRename(t *testing.T) {
	if InspectorMoveSupported() {
		t.Fatal("guarded Move was enabled on an unsupported host")
	}
	if source, err := PrepareInspectorMove(t.Context(), t.TempDir(), 1, "a.png", "identity", "album/a.png"); source != nil || !errors.Is(err, ErrInspectorMoveUnsupported) {
		t.Fatalf("guarded Move = %+v, %v", source, err)
	}
}
