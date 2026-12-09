package store

import (
	"context"
	"strings"
)

// PairedImagesContext reports which requested images have a persisted edge,
// including edges to trashed or otherwise out-of-scope endpoints.
func (r *Repo) PairedImagesContext(ctx context.Context, ids []int64) (map[int64]bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	paired := make(map[int64]bool)
	if len(ids) == 0 {
		return paired, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		args[i] = id
	}
	rows, err := r.DB.QueryContext(ctx, `
		SELECT images.id
		FROM images
		WHERE images.id IN (`+strings.Repeat("?,", len(ids)-1)+`?)
		AND (
			EXISTS (SELECT 1 FROM relationships WHERE source_image_id = images.id)
			OR EXISTS (SELECT 1 FROM relationships WHERE derived_image_id = images.id)
		)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		paired[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return paired, ctx.Err()
}
