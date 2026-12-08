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
			info, err := mount.Stat(name)
			if err == nil && info.Mode().IsRegular() {
				paths = append(paths, filepath.Join(r.Path, parent, name))
			}
		}
	}
	slices.Sort(dirs)
	rows, err = r.imagesByFilePaths(paths)
	return dirs, slices.DeleteFunc(rows, func(row Image) bool { return row.Trashed || row.ImportUndone }), err
}
