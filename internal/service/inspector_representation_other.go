//go:build !windows && !linux

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"

	"loom/internal/store"
)

func replaceInspectorRepresentation(context.Context, *store.Repo, LibraryRow, string, string, []byte) error {
	return ErrInspectorReplacementUnsupported
}

func prepareInspectorRepresentationReplay(string, *sql.Tx, json.RawMessage) (pinnedHistoryMove, error) {
	return nil, ErrInspectorReplacementUnsupported
}
func representationIdentity(*os.File) (string, error) { return "", ErrInspectorReplacementUnsupported }
