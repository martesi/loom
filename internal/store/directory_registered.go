package store

import (
	"context"
	"os"
	"path/filepath"
	"slices"
)

// ListRegisteredDirectory reads only existing catalog rows for the mounted
// directory's media entries. It does not discover files or change the catalog.
func (r *Repo) ListRegisteredDirectory(ctx context.Context, parent string, mount *os.Root) (dirs []string, rows []Image, err error) {
	dir, err := mount.Open(".")
	if err != nil {
		return nil, nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, nil, err
	}
	var paths []string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		name := entry.Name()
		if entry.IsDir() {
			if parent != "" || name != loomDirName {
				dirs = append(dirs, name)
			}
		} else if IsMediaFile(name) {
			paths = append(paths, filepath.Join(r.Path, parent, name))
		}
	}
	slices.Sort(dirs)
	images, err := r.imagesByFilePaths(ctx, paths)
	if err != nil {
		return nil, nil, err
	}
	for _, row := range images {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if row.Trashed || row.ImportUndone {
			continue
		}
		pending, err := r.importPathPending(ctx, row.FilePath)
		if err != nil {
			return nil, nil, err
		}
		if !pending {
			rows = append(rows, row)
		}
	}
	return dirs, rows, nil
}
