package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"loom/internal/store"
)

func newImportBatchID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func nextImportPath(root, name string, reserved map[string]struct{}) (string, error) {
	for n := 0; ; n++ {
		candidate := name
		if n > 0 {
			ext := filepath.Ext(name)
			candidate = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), n, ext)
		}
		path := filepath.Join(root, candidate)
		if _, exists := reserved[path]; exists {
			continue
		}
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return path, nil
		} else if err != nil {
			return "", err
		}
	}
}

func createImportIntent(repo *store.Repo, batchID string, targets, anchors, checksums []string) error {
	tx, err := repo.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO import_batch_intents(batch_id, action) VALUES (?, 'publish')`, batchID); err != nil {
		return err
	}
	for i := range targets {
		if _, err := tx.Exec(`INSERT INTO import_batch_intent_files(batch_id, ordinal, target_path, anchor_path, sha256) VALUES (?, ?, ?, ?, ?)`, batchID, i, targets[i], anchors[i], checksums[i]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func writeImportStage(repo *store.Repo, batchID string, ordinal int, path string, data []byte, wantHash string) (string, error) {
	return writeImportStageFromReader(context.Background(), repo, batchID, ordinal, path, bytes.NewReader(data), int64(len(data)), wantHash)
}

func writeImportStageFromReader(ctx context.Context, repo *store.Repo, batchID string, ordinal int, path string, data io.Reader, size int64, wantHash string) (string, error) {
	return writeBufferedImportStage(ctx, repo, batchID, ordinal, path, data, size, wantHash, nil)
}

func writeBufferedImportStage(ctx context.Context, repo *store.Repo, batchID string, ordinal int, path string, data io.Reader, size int64, wantHash string, buf []byte) (string, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		return "", errors.Join(statErr, file.Close())
	}
	identity := store.FileIdentityAt(path, info)
	if identity == "" {
		return "", errors.Join(fmt.Errorf("staged import %q has no verifiable file identity", filepath.Base(path)), file.Close())
	}
	if _, err := repo.DB.Exec(`UPDATE import_batch_intent_files SET file_identity = ? WHERE batch_id = ? AND ordinal = ?`, identity, batchID, ordinal); err != nil {
		return "", errors.Join(err, file.Close())
	}
	var written int64
	var writeErr error
	if buf == nil {
		written, writeErr = io.Copy(file, data)
	} else {
		written, writeErr = io.CopyBuffer(struct{ io.Writer }{file}, data, buf)
	}
	if writeErr == nil && written != size {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	err = errors.Join(statErr, writeErr, closeErr)
	if err != nil {
		return identity, err
	}
	if err := verifyOwnedImportFile(ctx, path, identity, wantHash, fmt.Errorf("staged import %q failed byte verification", filepath.Base(path))); err != nil {
		return identity, err
	}
	if _, err := repo.DB.Exec(`UPDATE import_batch_intent_files SET stage_complete = 1 WHERE batch_id = ? AND ordinal = ? AND file_identity = ?`, batchID, ordinal, identity); err != nil {
		return identity, err
	}
	return identity, nil
}

func publishImportStage(repo *store.Repo, batchID string, ordinal int, anchorPath, targetPath, identity, hash string) (string, error) {
	var transfer importTransfer
	return publishPreparedStage(context.Background(), repo, batchID, ordinal, anchorPath, targetPath, identity, hash, &transfer, nil, os.Link)
}

func publishPreparedStage(ctx context.Context, repo *store.Repo, batchID string, ordinal int, source, target, identity, hash string, transfer *importTransfer, reserved map[string]struct{}, hardlink func(string, string) error) (string, error) {
	return publishPreparedStageWithRetry(ctx, repo, batchID, ordinal, source, target, identity, hash, transfer, reserved, hardlink, true)
}

func publishPreparedStageWithRetry(ctx context.Context, repo *store.Repo, batchID string, ordinal int, source, target, identity, hash string, transfer *importTransfer, reserved map[string]struct{}, hardlink func(string, string) error, retryCollision bool) (string, error) {
	for {
		if err := verifyOwnedImportFile(ctx, source, identity, hash, fmt.Errorf("staged import %q changed before publication", filepath.Base(source))); err != nil {
			return target, err
		}
		var err error
		if transfer.Kind == "" {
			err = hardlink(source, target)
			if err != nil && !os.IsExist(err) && linkCapabilityError(err) && !strings.HasPrefix(hash, store.ImportHardlinkProofPrefix) {
				transfer.Kind = transferRename
				if dbErr := setImportTransfer(repo, batchID, ordinal, *transfer); dbErr != nil {
					return target, errors.Join(err, dbErr)
				}
				err = renameOwnedImportEntryContext(ctx, source, target, identity, hash)
			}
		} else {
			err = renameOwnedImportEntryContext(ctx, source, target, identity, hash)
		}
		if err == nil {
			return target, nil
		}
		if !os.IsExist(err) {
			return target, fmt.Errorf("publish import %q: %w", filepath.Base(target), err)
		}
		if !retryCollision {
			return target, ErrCompressionDestinationChanged
		}
		target, err = nextImportPath(repo.Path, filepath.Base(target), reserved)
		if err != nil {
			return target, err
		}
		if _, err := repo.DB.Exec(`UPDATE import_batch_intent_files SET target_path = ? WHERE batch_id = ? AND ordinal = ?`, target, batchID, ordinal); err != nil {
			return target, err
		}
	}
}

func createImportLinkStage(repo *store.Repo, batchID string, ordinal int, source nativeImportSource, anchor string, symlink, hardlink func(string, string) error) (string, string, error) {
	if !source.currentLinkSource() {
		return "", "", fmt.Errorf("link source changed; left untouched")
	}
	if err := stageSourceLink(source.path, anchor, symlink, hardlink); err != nil {
		return "", "", err
	}
	info, err := os.Lstat(anchor)
	if err != nil {
		return "", "", err
	}
	identity := store.FileIdentityAt(anchor, info)
	if identity == "" {
		return "", "", fmt.Errorf("link has no verifiable identity")
	}
	var digest string
	if info.Mode().IsRegular() {
		if !source.matchesLinkInfo(info) {
			return "", "", fmt.Errorf("hard link source changed during import")
		}
		digest = store.ImportHardlinkProofPrefix + anchor
	} else if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(anchor)
		if err != nil {
			return "", "", err
		}
		linkPath, sourcePath := filepath.Clean(target), source.path
		if runtime.GOOS == "windows" {
			linkPath, sourcePath = windowsImportLinkDrive(linkPath), windowsImportLinkDrive(sourcePath)
		}
		if linkPath != sourcePath {
			return "", "", fmt.Errorf("symbolic link does not reference the original import path")
		}
		if linked, err := os.Stat(anchor); err != nil || !source.matchesLinkInfo(linked) {
			return "", "", errors.Join(err, errors.New("symbolic link source changed during import"))
		}
		digest = importSymlinkDigest(target)
	} else {
		return "", "", fmt.Errorf("staged link is not a regular file or symbolic link")
	}
	if !source.currentLinkSource() {
		return "", "", fmt.Errorf("link source changed; left untouched")
	}
	return identity, digest, markImportStageComplete(repo, batchID, ordinal, identity, digest)
}

// Windows Readlink can omit the extended namespace from a drive path.
// Do not equate UNC, device paths, or alternate names for the same inode.
func windowsImportLinkDrive(path string) string {
	tail := strings.TrimPrefix(path, `\\?\`)
	if len(tail) >= 3 && tail[1:3] == `:\` &&
		(('A' <= tail[0] && tail[0] <= 'Z') || ('a' <= tail[0] && tail[0] <= 'z')) {
		return strings.ToUpper(tail[:1]) + tail[1:]
	}
	return path
}

func stageSourceLink(source, anchor string, symlink, hardlink func(string, string) error) error {
	if err := symlink(source, anchor); err != nil {
		if !linkCapabilityError(err) {
			return fmt.Errorf("create symbolic import link: %w", err)
		}
		if hardErr := hardlink(source, anchor); hardErr != nil {
			return fmt.Errorf("neither symbolic nor hard import links are available: %w", errors.Join(err, hardErr))
		}
	}
	return nil
}
