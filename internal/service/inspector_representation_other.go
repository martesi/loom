//go:build !windows

package service

import (
	"context"
	"database/sql"
	"encoding/json"

	"loom/internal/store"
)

func replaceInspectorRepresentation(context.Context, *store.Repo, LibraryRow, string, []byte) error {
	return ErrInspectorReplacementUnsupported
}

func prepareInspectorRepresentationReplay(string, *sql.Tx, json.RawMessage) (pinnedHistoryMove, error) {
	return nil, ErrInspectorReplacementUnsupported
}
