package store

import (
	"context"
	"strings"
)

// LibraryQuery filters repository assets by metadata and placement.
type LibraryQuery struct {
	Search    string
	Placement string
	Status    string
	TagID     int64
}

// ListImagesFiltered backs the Assets view with metadata, placement, and status filters.
func (r *Repo) ListImagesFiltered(q LibraryQuery) ([]Image, error) {
	return r.ListImagesFilteredContext(context.Background(), q)
}

// ListImagesFilteredContext backs the Assets view with context-aware metadata,
// placement, and status queries.
func (r *Repo) ListImagesFilteredContext(ctx context.Context, q LibraryQuery) ([]Image, error) {
	return r.listImagesFilteredContext(ctx, q, nil)
}

func (r *Repo) listImagesFilteredContext(ctx context.Context, q LibraryQuery, afterScan func()) ([]Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	conditions := []string{"import_undone = 0"}
	var args []any

	switch q.Status {
	case "archived":
		conditions = append(conditions, "trashed = 0 AND archived = 1")
	case "trashed":
		conditions = append(conditions, "trashed = 1")
	case "all":
		// no filter
	default:
		conditions = append(conditions, "trashed = 0 AND archived = 0")
	}

	switch q.Placement {
	case "placed":
		conditions = append(conditions, "canvas_x IS NOT NULL AND canvas_y IS NOT NULL")
	case "unplaced":
		conditions = append(conditions, "(canvas_x IS NULL OR canvas_y IS NULL)")
	}

	if q.TagID > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		conditions = append(conditions, "EXISTS (SELECT 1 FROM image_tags it WHERE it.image_id = images.id AND it.tag_id = ?)")
		args = append(args, q.TagID)
	}

	if q.Search != "" {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		like := "%" + q.Search + "%"
		conditions = append(conditions, `(
			file_path LIKE ? ESCAPE '\'
			OR COALESCE((SELECT p.text FROM prompts p WHERE p.id = images.prompt_id), '') LIKE ? ESCAPE '\'
			OR EXISTS (SELECT 1 FROM image_tags it JOIN tags t ON t.id = it.tag_id WHERE it.image_id = images.id AND t.name LIKE ? ESCAPE '\')
		)`)
		args = append(args, like, like, like)
	}

	query := `SELECT ` + imageSelectCols + ` FROM images`
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY images.created_at DESC, images.id DESC"

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := r.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var images []Image
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !rows.Next() {
			break
		}
		img, err := scanImage(rows)
		if err != nil {
			return nil, err
		}
		if afterScan != nil {
			afterScan()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		images = append(images, img)
	}
	if err := rows.Err(); err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return images, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return images, nil
}
