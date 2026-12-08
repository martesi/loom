// Package store owns the on-disk shape of an opened Loom repo: the hidden
// .loom/ folder (SQLite DB, thumbnail cache, trash) and the DB handle
// wrapping it.
package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"

	"loom/internal/db"
)

const loomDirName = ".loom"

type Repo struct {
	Path string
	DB   *sql.DB
}

// Bootstrap opens the repo rooted at rootPath, creating its .loom/ folder
// and running migrations if this is the first time this folder has been
// opened. Safe to call repeatedly on an already-bootstrapped repo.
func Bootstrap(rootPath string) (*Repo, error) {
	rootPath = canonicalRepoPath(rootPath)
	loomDir := filepath.Join(rootPath, loomDirName)
	for _, sub := range []string{"", "thumbs", "trash"} {
		if err := os.MkdirAll(filepath.Join(loomDir, sub), 0o755); err != nil {
			return nil, err
		}
	}

	conn, err := db.Open(filepath.Join(loomDir, "db.sqlite"))
	if err != nil {
		return nil, err
	}

	return &Repo{Path: rootPath, DB: conn}, nil
}

// OpenReadOnly opens an existing managed catalog without creating or recovering it.
func OpenReadOnly(ctx context.Context, rootPath string) (*Repo, error) {
	rootPath = canonicalRepoPath(rootPath)
	conn, err := db.OpenReadOnly(ctx, filepath.Join(rootPath, loomDirName, "db.sqlite"))
	if err != nil {
		return nil, err
	}
	return &Repo{Path: rootPath, DB: conn}, nil
}

func (r *Repo) Close() error {
	return r.DB.Close()
}

func (r *Repo) Name() string {
	return filepath.Base(r.Path)
}

func (r *Repo) ImageCount() (int, error) {
	return r.ImageCountContext(context.Background())
}

func (r *Repo) ImageCountContext(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var count int
	if err := r.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM images WHERE trashed = 0 AND import_undone = 0`).Scan(&count); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return count, nil
}

// IsRepo reports whether rootPath already has a .loom/ folder, without
// creating one.
func IsRepo(rootPath string) bool {
	info, err := os.Stat(filepath.Join(rootPath, loomDirName))
	return err == nil && info.IsDir()
}
