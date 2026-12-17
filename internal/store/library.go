package store

import (
	"context"
	"database/sql"
	"encoding/json"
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

// LibraryAsset carries the metadata that the Assets views display for a row.
type LibraryAsset struct {
	Image
	Tags   []string
	Paired bool
}

const libraryAssetSelectCols = imageSelectCols + `,
	(SELECT json_group_array(t.name ORDER BY t.name) FROM image_tags it
	 JOIN tags t ON t.id = it.tag_id WHERE it.image_id = images.id),
	EXISTS (SELECT 1 FROM relationships WHERE source_image_id = images.id)
	OR EXISTS (SELECT 1 FROM relationships WHERE derived_image_id = images.id)`

// ListLibraryAssetsContext returns Assets and their metadata from one SQLite
// snapshot, without binding every result ID back into the database.
func (r *Repo) ListLibraryAssetsContext(ctx context.Context, q LibraryQuery) ([]LibraryAsset, error) {
	return queryLibraryImages(ctx, r.DB, q, libraryAssetSelectCols, func(rows *sql.Rows) (LibraryAsset, error) {
		asset := LibraryAsset{Tags: []string{}}
		var tags string
		var err error
		asset.Image, err = scanImage(rows, &tags, &asset.Paired)
		if err == nil && tags != "[]" {
			err = json.Unmarshal([]byte(tags), &asset.Tags)
		}
		return asset, err
	})
}

func (r *Repo) listImagesFilteredContext(ctx context.Context, q LibraryQuery, afterScan func()) ([]Image, error) {
	return queryLibraryImages(ctx, r.DB, q, imageSelectCols, func(rows *sql.Rows) (Image, error) {
		img, err := scanImage(rows)
		if err == nil && afterScan != nil {
			afterScan()
		}
		return img, err
	})
}

func queryLibraryImages[T any](ctx context.Context, db *sql.DB, q LibraryQuery,
	columns string, scan func(*sql.Rows) (T, error),
) ([]T, error) {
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

	query := `SELECT ` + columns + ` FROM images`
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY images.created_at DESC, images.id DESC"

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var images []T
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !rows.Next() {
			break
		}
		img, err := scan(rows)
		if err != nil {
			return nil, err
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
