package service

import (
	"context"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"

	"loom/internal/store"
)

func registeredPreviewTokens(ctx context.Context, repo *store.Repo) map[int64]string {
	rows, err := repo.DB.QueryContext(ctx, `SELECT id, file_path, content_hash, source_revision FROM images WHERE trashed = 0 AND import_undone = 0 AND content_hash LIKE 'stat:%' AND source_revision > 0`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	tokens := map[int64]string{}
	for rows.Next() {
		var id, rev int64
		var path, marker string
		if rows.Scan(&id, &path, &marker, &rev) != nil {
			return nil
		}
		sizeText, modText, ok := strings.Cut(strings.TrimPrefix(marker, "stat:"), ":")
		if !ok {
			continue
		}
		size, err1 := strconv.ParseInt(sizeText, 10, 64)
		nanos, err2 := strconv.ParseInt(modText, 10, 64)
		if err1 == nil && err2 == nil && size > 0 {
			tokens[id] = previewRevision(path, size, time.Unix(0, nanos), rev)
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return tokens
}

// An explicit Rescan scans the cache directory once, only for changed sources.
// The caller pins the cache and holds the operation and rendition locks.
func pruneNativePreviewRevisions(ctx context.Context, cache *os.Root, before, after map[int64]string) {
	changed := map[int64]string{}
	for id, token := range after {
		if old := before[id]; old != "" && old != token {
			changed[id] = token
		}
	}
	if len(changed) == 0 {
		return
	}
	previewCacheFiles.Lock()
	defer previewCacheFiles.Unlock()
	entries, err := fs.ReadDir(cache.FS(), ".")
	if err != nil {
		return
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		prefix, _, _ := strings.Cut(name, "-")
		id, err := strconv.ParseInt(prefix, 10, 64)
		token := changed[id]
		if err != nil || token == "" || strings.HasSuffix(name, "-"+token+".webp") || !isPurgePreviewName(name, id) {
			continue
		}
		info, err := cache.Lstat(name)
		if err == nil && info.Mode().IsRegular() {
			_ = cache.Remove(name)
		}
	}
}
