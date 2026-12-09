package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"loom/internal/store"
)

// TrashPurgeTarget is an authorization for one observed Trash row and its
// filesystem entry. It is only available to the native Assets catalog.
type TrashPurgeTarget struct {
	id                                             int64
	path, trashedAt, entryIdentity, parentIdentity string
	size, mtime                                    int64
}

var ErrTrashPurgeScopeChanged = errors.New("Trash selection changed; confirm again")

func observeTrashPurgeTarget(root string, id int64, path, trashedAt string) (*TrashPurgeTarget, error) {
	target := &TrashPurgeTarget{id: id, path: path, trashedAt: trashedAt}
	parent, name, err := openPurgeParent(root, path)
	if os.IsNotExist(err) {
		return target, nil // No directory entry at selection time.
	}
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	info, err := parent.Lstat(name)
	if os.IsNotExist(err) {
		return target, nil // A formerly missing file can have a Trash row only.
	}
	if err != nil {
		return nil, err
	}
	if !purgeableFileType(info) {
		return nil, fmt.Errorf("cannot verify Trash file type for %q; review it manually", path)
	}
	if !pathInside(filepath.Join(root, ".loom", "trash"), path) {
		return nil, fmt.Errorf("asset bytes are outside repository Trash")
	}
	target.entryIdentity = store.RootFileIdentity(parent, name, info)
	target.size, target.mtime = info.Size(), info.ModTime().UnixNano()
	if target.entryIdentity == "" {
		return nil, fmt.Errorf("cannot verify Trash entry %q; review it manually", path)
	}
	dirInfo, err := parent.Stat(".")
	if err != nil {
		return nil, err
	}
	target.parentIdentity = store.RootFileIdentity(parent, ".", dirInfo)
	if target.parentIdentity == "" {
		return nil, fmt.Errorf("cannot verify Trash parent for %q", path)
	}
	return target, nil
}

// Open one component at a time, without authorizing redirects to other
// directories even when those directories are inside the repository. Each
// opened handle must match its no-follow observation.
func openPurgeParent(root, path string) (*os.Root, string, error) {
	if !pathInside(root, path) || filepath.Clean(path) != path {
		return nil, "", fmt.Errorf("purge path is outside repository")
	}
	parent, err := openPurgePathDir(root, filepath.Dir(path))
	return parent, filepath.Base(path), err
}

func openPurgePathDir(root, path string) (*os.Root, error) {
	return openPurgeRepositoryPath(root, path, "")
}

func openPurgeRepositoryPath(root, path, expectedRoot string) (*os.Root, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, errors.Join(fmt.Errorf("purge directory is outside repository"), err)
	}
	info, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	parent, err := openPurgeDirectory(info, func() (*os.Root, error) { return os.OpenRoot(root) })
	if err != nil {
		return nil, err
	}
	if expectedRoot != "" {
		actual, err := purgeDirectoryIdentity(parent)
		if err != nil || actual != expectedRoot {
			parent.Close()
			return nil, errors.Join(fmt.Errorf("purge repository directory changed"), err)
		}
	}
	if rel == "." {
		return parent, nil
	}
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		info, err := parent.Lstat(part)
		if err != nil {
			parent.Close()
			return nil, err
		}
		next, err := openPurgeDirectory(info, func() (*os.Root, error) { return parent.OpenRoot(part) })
		parent.Close()
		if err != nil {
			return nil, err
		}
		parent = next
	}
	return parent, nil
}

func openPurgeDirectory(info os.FileInfo, open func() (*os.Root, error)) (*os.Root, error) {
	if !info.IsDir() || !os.SameFile(info, info) {
		return nil, fmt.Errorf("purge directory is redirected or unverified")
	}
	dir, err := open()
	if err != nil {
		return nil, err
	}
	opened, err := dir.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		dir.Close()
		return nil, errors.Join(fmt.Errorf("purge directory changed"), err)
	}
	return dir, nil
}

type trashPurgeEntry struct {
	target                         TrashPurgeTarget
	anchor                         purgeAnchor
	sourceHash, repositoryIdentity string
}

// PurgeConfirmedTrash deletes only the selected Trash rows and their verified
// entries. Committed is true even if removal of verified files or caches
// fails after commit. This entry does not run discovery or unrelated retention,
// cleanup or import recovery. The Wails PurgeImages service is unchanged.
func PurgeConfirmedTrash(path string, targets []TrashPurgeTarget) (committed bool, err error) {
	if len(targets) == 0 {
		return false, ErrTrashPurgeScopeChanged
	}
	unlock := store.LockRepoOperations(path)
	defer unlock()
	repo, err := store.Bootstrap(path)
	if err != nil {
		return false, err
	}
	defer repo.Close()
	ids, err := commitConfirmedTrash(repo, targets)
	if err != nil {
		return false, err
	}
	return true, cleanupCommittedTrash(repo, ids)
}

// This transaction is the durable authorization boundary. It never writes
// to the filesystem and can survive a stop before the first cleanup.
func commitConfirmedTrash(repo *store.Repo, targets []TrashPurgeTarget) ([]int64, error) {
	tx, err := repo.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Prevent another connection from restoring or changing any eligible
	// row between validation and commit.
	if _, err := tx.Exec("UPDATE images SET id = id WHERE 0"); err != nil {
		return nil, err
	}
	entries, err := preflightConfirmedTrash(tx, repo.Path, targets)
	if err != nil {
		return nil, err
	}
	root, err := openPurgePathDir(repo.Path, repo.Path)
	if err != nil {
		return nil, err
	}
	rootIdentity, err := purgeDirectoryIdentity(root)
	root.Close()
	if err != nil {
		return nil, err
	}
	cachePath := filepath.Join(repo.Path, ".loom", "thumbs")
	cache, err := openPurgeRepositoryPath(repo.Path, cachePath, rootIdentity)
	if err != nil {
		return nil, err
	}
	cacheIdentity, err := purgeDirectoryIdentity(cache)
	cache.Close()
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(entries))
	for i := range entries {
		entry := &entries[i]
		entry.anchor, err = deletePurgedImageTx(tx, entry.target.id, false)
		if err != nil {
			return nil, err
		}
		target := entry.target
		if _, err := tx.Exec(`INSERT INTO trash_purge_cleanup (
			image_id, source_path, source_identity, source_parent_identity, source_size, source_mtime_ns, source_sha256,
			anchor_path, anchor_identity, anchor_sha256, repository_identity, cache_identity
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, target.id, target.path, target.entryIdentity, target.parentIdentity,
			target.size, target.mtime, entry.sourceHash, entry.anchor.path, entry.anchor.identity, entry.anchor.hash, rootIdentity, cacheIdentity); err != nil {
			return nil, err
		}
		ids = append(ids, target.id)
	}
	// No file is removed before SQLite makes both the deletion
	// and its exact cleanup authorization durable.
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

// PendingTrashCleanup reads only the exact IDs of prior committed purges.
// Opening a repository never executes their cleanup.
func PendingTrashCleanup(ctx context.Context, path string) ([]int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	repo, err := store.OpenReadOnly(ctx, path)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	rows, err := repo.DB.QueryContext(ctx, "SELECT image_id FROM trash_purge_cleanup ORDER BY image_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RetryConfirmedTrashCleanup acts only on the committed IDs the user saw.
// Missing records are already complete; a newer record is never swept in.
func RetryConfirmedTrashCleanup(path string, ids []int64) error {
	unlock := store.LockRepoOperations(path)
	defer unlock()
	repo, err := store.Bootstrap(path)
	if err != nil {
		return err
	}
	defer repo.Close()
	return cleanupCommittedTrash(repo, ids)
}

func preflightConfirmedTrash(tx *sql.Tx, root string, targets []TrashPurgeTarget) ([]trashPurgeEntry, error) {
	entries := make([]trashPurgeEntry, 0, len(targets))
	seen := make(map[int64]bool, len(targets))
	for _, target := range targets {
		if target.id <= 0 || seen[target.id] {
			return nil, ErrTrashPurgeScopeChanged
		}
		seen[target.id] = true
		var path, trashedAt string
		var trashed, undone bool
		err := tx.QueryRow(`SELECT file_path, COALESCE(trashed_at, ''), trashed, import_undone
			FROM images WHERE id=?`, target.id).Scan(&path, &trashedAt, &trashed, &undone)
		if err == sql.ErrNoRows || err == nil && (!trashed || undone || path != target.path || trashedAt != target.trashedAt) {
			return nil, ErrTrashPurgeScopeChanged
		}
		if err != nil {
			return nil, err
		}
		now, err := observeTrashPurgeTarget(root, target.id, path, trashedAt)
		if err != nil || *now != target {
			return nil, errors.Join(ErrTrashPurgeScopeChanged, err)
		}
		var identity, hash string
		err = tx.QueryRow("SELECT active_file_identity, active_sha256 FROM import_file_ownership WHERE image_id=?", target.id).Scan(&identity, &hash)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if err == nil && target.entryIdentity != "" {
			if identity != target.entryIdentity {
				return nil, ErrTrashPurgeScopeChanged
			}
			if err := confirmOwnedTrashFile(root, trashPurgeEntry{target: target, sourceHash: hash}, nil); err != nil {
				return nil, errors.Join(ErrTrashPurgeScopeChanged, err)
			}
		}
		entries = append(entries, trashPurgeEntry{target: target, sourceHash: hash})
	}
	return entries, nil
}

func cleanupCommittedTrash(repo *store.Repo, ids []int64) error {
	var cleanupErr error
	for _, id := range uniqueImageIDs(ids) {
		var entry trashPurgeEntry
		target := &entry.target
		target.id = id
		var sourceDone bool
		var cacheIdentity string
		err := repo.DB.QueryRow(`SELECT source_path, source_identity, source_parent_identity, source_size, source_mtime_ns, source_sha256, source_done,
			anchor_path, anchor_identity, anchor_sha256, repository_identity, cache_identity FROM trash_purge_cleanup WHERE image_id=?`, id).
			Scan(&target.path, &target.entryIdentity, &target.parentIdentity, &target.size, &target.mtime, &entry.sourceHash, &sourceDone,
				&entry.anchor.path, &entry.anchor.identity, &entry.anchor.hash, &entry.repositoryIdentity, &cacheIdentity)
		if err == sql.ErrNoRows {
			continue
		}
		if err == nil && !sourceDone {
			err = completeCommittedTrashSource(repo, entry)
		}
		if err == nil {
			err = cleanupConfirmedTrash(repo, entry, cacheIdentity)
		}
		if err == nil {
			_, err = repo.DB.Exec("DELETE FROM trash_purge_cleanup WHERE image_id=?", id)
		}
		if err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("cleanup purged asset %d: %w", id, err))
		}
	}
	return cleanupErr
}

func completeCommittedTrashSource(repo *store.Repo, entry trashPurgeEntry) error {
	tx, err := repo.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A previous purge authorizes bytes, not a newly cataloged asset.
	// Hold the same SQLite writer reservation as Trash/Restore through
	// the path checks, physical cleanup, and durable acknowledgment.
	if _, err := tx.Exec("UPDATE images SET id = id WHERE 0"); err != nil {
		return err
	}
	var sourceDone bool
	err = tx.QueryRow(`SELECT source_done FROM trash_purge_cleanup WHERE image_id=? AND source_path=? AND source_identity=?`,
		entry.target.id, entry.target.path, entry.target.entryIdentity).Scan(&sourceDone)
	if err == sql.ErrNoRows || err == nil && sourceDone {
		return nil // Another process already completed or removed the record.
	}
	if err != nil {
		return err
	}
	if entry.target.entryIdentity != "" {
		if err := confirmOwnedTrashFile(repo.Path, entry, tx); err != nil {
			return err
		}
	}
	// Later assets may reuse the name while cache/anchor cleanup is
	// pending. Never inspect that name once source cleanup is complete.
	if _, err := tx.Exec("UPDATE trash_purge_cleanup SET source_done=1 WHERE image_id=?", entry.target.id); err != nil {
		return err
	}
	return tx.Commit()
}

// confirmOwnedTrashFile verifies an exact entry in its still-valid parent.
// The caller holds the SQLite writer reservation for every removal. A
// separate process with write access to the same directory can still race
// the final lookup of this exact leaf; identity and unlink are not atomic.
func confirmOwnedTrashFile(root string, entry trashPurgeEntry, removalTx *sql.Tx) error {
	target := entry.target
	if !pathInside(filepath.Join(root, ".loom", "trash"), target.path) {
		return fmt.Errorf("purged file path is outside repository Trash")
	}
	parent, err := openPurgeRepositoryPath(root, filepath.Dir(target.path), entry.repositoryIdentity)
	name := filepath.Base(target.path)
	if err != nil {
		return err
	}
	defer parent.Close()
	dirInfo, err := parent.Stat(".")
	if err != nil {
		return err
	}
	if target.parentIdentity == "" || store.RootFileIdentity(parent, ".", dirInfo) != target.parentIdentity {
		return fmt.Errorf("Trash parent changed; leave file untouched")
	}
	info, err := parent.Lstat(name)
	if removalTx != nil && os.IsNotExist(err) {
		return nil // The parent is still owned; an earlier attempt may have removed this leaf.
	}
	if err != nil {
		return err
	}
	if !purgeableFileType(info) {
		return fmt.Errorf("Trash entry is not an eligible file; leave it untouched")
	}
	if removalTx != nil {
		claims, err := currentPurgeClaims(removalTx)
		if err != nil {
			return err
		}
		if err := claims.reject(target.path, target.entryIdentity); err != nil {
			return err
		}
	}
	if info.Size() != target.size || info.ModTime().UnixNano() != target.mtime ||
		!matchesRootedPurgeFile(root, parent, name, info, target.entryIdentity, entry.sourceHash) {
		return fmt.Errorf("Trash file changed or cannot be verified; leave it untouched")
	}
	if removalTx == nil {
		return nil
	}
	return parent.Remove(name)
}

func cleanupConfirmedTrash(repo *store.Repo, entry trashPurgeEntry, cacheIdentity string) error {
	// Replacement stashes have no owned-entry manifest. Their numeric
	// directory name is not authorization to delete their contents.
	err := removeConfirmedPurgePreviews(repo, entry.target.id, entry.repositoryIdentity, cacheIdentity)
	if entry.anchor.path != "" {
		if !pathInside(filepath.Join(repo.Path, ".loom", "import-anchors"), entry.anchor.path) {
			err = errors.Join(err, fmt.Errorf("import anchor is outside repository cache"))
		} else {
			err = errors.Join(err, removeConfirmedPurgeAnchor(repo, entry.anchor, entry.repositoryIdentity))
		}
	}
	return err
}

func removeConfirmedPurgeAnchor(repo *store.Repo, anchor purgeAnchor, rootIdentity string) error {
	tx, err := repo.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE images SET id = id WHERE 0"); err != nil {
		return err
	}
	claims, err := currentPurgeClaims(tx)
	if err != nil {
		return err
	}
	if err := claims.reject(anchor.path, anchor.identity); err != nil {
		return err
	}
	parent, err := openPurgeRepositoryPath(repo.Path, filepath.Dir(anchor.path), rootIdentity)
	name := filepath.Base(anchor.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer parent.Close()
	info, err := parent.Lstat(name)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if anchor.hash == "" || !matchesRootedPurgeFile(repo.Path, parent, name, info, anchor.identity, anchor.hash) {
		return fmt.Errorf("cannot verify import anchor %q; review it manually", anchor.path)
	}
	return parent.Remove(name)
}

func purgeDirectoryIdentity(dir *os.Root) (string, error) {
	info, err := dir.Stat(".")
	if err != nil {
		return "", err
	}
	if identity := store.RootFileIdentity(dir, ".", info); identity != "" {
		return identity, nil
	}
	return "", fmt.Errorf("cannot verify purge directory")
}
