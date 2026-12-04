package main

import (
	"errors"
	"testing"
)

func TestSelectedFolderPreservesCancelAndErrors(t *testing.T) {
	if got, err := selectedFolder(nil, nil); got != "" || err != nil {
		t.Fatalf("cancel result = %q, %v", got, err)
	}
	wantErr := errors.New("dialog failed")
	if got, err := selectedFolder(nil, wantErr); got != "" || !errors.Is(err, wantErr) {
		t.Fatalf("dialog error result = %q, %v", got, err)
	}
	const repo = "/tmp/Loom Repo — 東京"
	if got, err := selectedFolder([]string{repo}, nil); got != repo || err != nil {
		t.Fatalf("selection = %q, %v", got, err)
	}
}
