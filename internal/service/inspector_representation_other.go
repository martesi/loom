//go:build !windows && !linux

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"os"

	"loom/internal/store"
)

func replaceInspectorRepresentation(context.Context, *store.Repo, LibraryRow, string, string, io.Reader, string) error {
	return ErrInspectorReplacementUnsupported
}

func prepareInspectorRepresentationReplay(string, *sql.Tx, json.RawMessage) (pinnedHistoryMove, error) {
	return nil, ErrInspectorReplacementUnsupported
}
func representationIdentity(*os.File) (string, error) { return "", ErrInspectorReplacementUnsupported }

func writeInspectorRepresentation(context.Context, *store.Repo, LibraryRow, string, string, io.Reader, string) (int64, error) {
	return 0, ErrInspectorReplacementUnsupported
}
