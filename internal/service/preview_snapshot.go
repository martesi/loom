package service

import (
	"context"
	"errors"
	"io"
	"os"
	"syscall"

	"loom/internal/store"
)

var (
	errPreviewSnapshotBusy    = errors.New("preview snapshot busy")
	errPreviewSnapshotStale   = errors.New("preview snapshot unavailable or stale")
	errPreviewSnapshotInvalid = errors.New("invalid preview snapshot")
)

type previewSnapshotRow struct {
	path, fingerprint string
	revision          int64
}

// Mark a missing path only at confined source/cache lookup boundaries. Other
// errors, including joined cleanup failures, retain their original type.
type previewMissingPath struct{ err error }

func (e *previewMissingPath) Error() string { return e.err.Error() }
func (e *previewMissingPath) Unwrap() error { return e.err }

func markPreviewMissingPath(err error) error {
	if pathErr, ok := err.(*os.PathError); ok {
		if code, ok := pathErr.Err.(syscall.Errno); ok && code == syscall.ENOENT {
			return &previewMissingPath{err}
		}
	}
	return err
}

// A snapshot has one owner and is not concurrent-safe. Its owner must Close it.
// The pinned handle prevents inode reuse, not same-inode writes or changes
// after validation. There is no cross-process or perpetual-freshness guarantee.
type previewSourceCheck func(context.Context) (previewSnapshotRow, error)

type previewSnapshot struct {
	checkSource previewSourceCheck
	repo        *store.Repo
	root        *confinedPreview
	id          int64
	tier        int
	token, name string
	row         previewSnapshotRow
	file        *os.File
	info        os.FileInfo
	bytes       []byte
	systemCache bool
}

func (s *previewSnapshot) Close() error {
	if s.file == nil {
		return nil
	}
	file := s.file
	s.file = nil
	s.bytes = nil
	s.info = nil
	return file.Close()
}

func previewSnapshotSource(ctx context.Context, repo *store.Repo, root *confinedPreview, id int64, tier int, expected string) (previewSnapshotRow, error) {
	row, token, err := previewResolveSource(ctx, repo, root, id, tier)
	if err != nil {
		return row, err
	}
	if token != expected {
		return row, errPreviewSnapshotStale
	}
	return row, nil
}

func previewResolveSource(ctx context.Context, repo *store.Repo, root *confinedPreview, id int64, tier int) (previewSnapshotRow, string, error) {
	var row previewSnapshotRow
	var trashed, undone bool
	err := repo.DB.QueryRowContext(ctx, `SELECT file_path, COALESCE(source_fingerprint, ''), source_revision, trashed, import_undone FROM images WHERE id = ?`, id).Scan(&row.path, &row.fingerprint, &row.revision, &trashed, &undone)
	if err != nil {
		return row, "", err
	}
	if trashed || undone || row.fingerprint == "" || row.revision <= 0 {
		return row, "", errPreviewSnapshotStale
	}
	if store.IsVideoFile(row.path) && tier != 320 {
		return row, "", errPreviewSnapshotInvalid
	}
	info, err := root.sourceSnapshot(row.path)
	if err != nil {
		return row, "", markPreviewMissingPath(err)
	}
	return row, previewRevision(row.path, info.Size(), info.ModTime(), row.revision), nil
}

// currentPreviewRevision runs under the same ordered try-locks used by the
// snapshot. The later snapshot and validation must recheck the returned token.
func currentPreviewRevision(ctx context.Context, repo *store.Repo, root *confinedPreview, id int64, tier int) (string, error) {
	if repo == nil || root == nil || repo.DB == nil || repo.Path != root.path {
		return "", errPreviewSnapshotInvalid
	}
	if _, err := previewCacheName(id, tier, "0000000000000000"); err != nil {
		return "", errPreviewSnapshotInvalid
	}
	unlock, ok := tryPreviewReadLocks(ctx, repo.Path, id)
	if !ok {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "", errPreviewSnapshotBusy
	}
	defer unlock()
	_, token, err := previewResolveSource(ctx, repo, root, id, tier)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return token, nil
}

func takePreviewSnapshot(ctx context.Context, repo *store.Repo, root *confinedPreview, id int64, tier int, expected string) (*previewSnapshot, error) {
	return takePreviewSnapshotWithCheck(ctx, repo, root, id, tier, expected, func(ctx context.Context) (previewSnapshotRow, error) {
		return previewSnapshotSource(ctx, repo, root, id, tier, expected)
	})
}

func takePreviewSnapshotWithCheck(ctx context.Context, repo *store.Repo, root *confinedPreview, id int64, tier int, expected string, checkSource previewSourceCheck) (snapshot *previewSnapshot, err error) {
	if repo == nil || root == nil || repo.DB == nil || repo.Path != root.path {
		return nil, errPreviewSnapshotInvalid
	}
	name, err := previewCacheName(id, tier, expected)
	if err != nil {
		return nil, errPreviewSnapshotInvalid
	}
	unlock, ok := tryPreviewReadLocks(ctx, repo.Path, id)
	if !ok {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errPreviewSnapshotBusy
	}
	defer unlock()
	row, err := checkSource(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, systemCache, err := openPreferredSnapshotCacheFile(root, name)
	if err != nil {
		return nil, markPreviewMissingPath(err)
	}
	defer func() {
		if snapshot == nil {
			if closeErr := file.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
		}
	}()
	if root.afterOpen != nil {
		root.afterOpen()
	}
	before, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errPreviewSnapshotStale
	}
	var reader io.Reader = file
	if root.cacheReader != nil {
		reader = root.cacheReader(file)
	}
	data, err := readPreviewBytes(reader, before.Size(), maxConfinedPreviewBytes)
	if err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	var current os.FileInfo
	if systemCache {
		check, err := openSnapshotCacheFile(root, name, true)
		if err != nil {
			return nil, markPreviewMissingPath(err)
		}
		current, err = check.Stat()
		if err := errors.Join(err, check.Close()); err != nil {
			return nil, err
		}
	} else {
		current, err = statPreviewFile(root, name)
		if err != nil {
			return nil, markPreviewMissingPath(err)
		}
	}
	if !samePreviewFileVersion(before, after) || !samePreviewFileVersion(after, current) {
		return nil, errPreviewSnapshotStale
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &previewSnapshot{checkSource: checkSource, repo: repo, root: root, id: id, tier: tier, token: expected, name: name, row: row, file: file, info: after, bytes: data, systemCache: systemCache}, nil
}

func samePreviewFileVersion(a, b os.FileInfo) bool {
	return a.Mode().IsRegular() && b.Mode().IsRegular() && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func (s *previewSnapshot) validate(ctx context.Context) (err error) {
	if s.file == nil {
		return errPreviewSnapshotStale
	}
	defer func() {
		if err != nil {
			if closeErr := s.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
		}
	}()
	unlock, ok := tryPreviewReadLocks(ctx, s.repo.Path, s.id)
	if !ok {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errPreviewSnapshotBusy
	}
	defer unlock()
	row, err := s.checkSource(ctx)
	if err != nil {
		return err
	}
	if row != s.row {
		return errPreviewSnapshotStale
	}
	pinned, err := s.file.Stat()
	if err != nil {
		return err
	}
	current, err := openSnapshotCacheFile(s.root, s.name, s.systemCache)
	if err != nil {
		return markPreviewMissingPath(err)
	}
	defer func() {
		if closeErr := current.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	info, err := current.Stat()
	if err != nil {
		return err
	}
	if !samePreviewFileVersion(s.info, pinned) || !samePreviewFileVersion(s.info, info) {
		return errPreviewSnapshotStale
	}
	return ctx.Err()
}
