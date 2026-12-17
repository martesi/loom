package store

import (
	"context"
	"database/sql"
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

const libraryAssetSelectCols = imageSelectCols + `, t.name,
	EXISTS (SELECT 1 FROM relationships WHERE source_image_id = images.id)
	OR EXISTS (SELECT 1 FROM relationships WHERE derived_image_id = images.id)`

// ListLibraryAssetsContext returns Assets and their metadata from one SQLite
// snapshot, without binding every result ID back into the database.
func (r *Repo) ListLibraryAssetsContext(ctx context.Context, q LibraryQuery) ([]LibraryAsset, error) {
	rows, err := queryLibraryRows(ctx, r.DB, q, true)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var assets []LibraryAsset
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var tag sql.NullString
		var paired bool
		img, err := scanImage(rows, &tag, &paired)
		if err != nil {
			return nil, err
		}
		if len(assets) == 0 || assets[len(assets)-1].ID != img.ID {
			assets = append(assets, LibraryAsset{Image: img, Tags: []string{}, Paired: paired})
		}
		// Scan SQLite's raw TEXT or BLOB value like the old tag query. JSON
		// rejects BLOBs and can replace invalid UTF-8 in stored TEXT names.
		if tag.Valid {
			asset := &assets[len(assets)-1]
			asset.Tags = append(asset.Tags, tag.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return assets, nil
}

func (r *Repo) listImagesFilteredContext(ctx context.Context, q LibraryQuery, afterScan func()) ([]Image, error) {
	rows, err := queryLibraryRows(ctx, r.DB, q, false)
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

func queryLibraryRows(ctx context.Context, db *sql.DB, q LibraryQuery, withTags bool) (*sql.Rows, error) {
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
	order := ` ORDER BY images.created_at DESC, images.id DESC`
	if withTags {
		query = `SELECT ` + libraryAssetSelectCols + ` FROM images
			LEFT JOIN image_tags ON image_tags.image_id = images.id
			LEFT JOIN tags t ON t.id = image_tags.tag_id`
		order += `, t.name`
	}
	query += " WHERE " + strings.Join(conditions, " AND ") + order
	return db.QueryContext(ctx, query, args...)
}
