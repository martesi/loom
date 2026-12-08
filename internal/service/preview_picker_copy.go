//go:build linux || windows

package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type pickerCopyRow struct {
	path, anchor, fingerprint, identity string
	revision                            int64
}

func (p *previewSession) pickerCopyRow(ctx context.Context, id int64) (pickerCopyRow, error) {
	var row pickerCopyRow
	err := p.repo.DB.QueryRowContext(ctx, `SELECT i.file_path, o.anchor_path, i.source_fingerprint, o.active_file_identity, i.source_revision
		FROM images i JOIN import_file_ownership o ON o.image_id = i.id
		WHERE i.id = ? AND i.trashed = 0 AND i.import_undone = 0 AND o.picker_copy = 1
		  AND i.source_fingerprint = o.active_sha256
		  AND (o.anchor_path = '' OR (o.active_file_identity = o.file_identity AND o.active_sha256 = o.sha256))`, id).
		Scan(&row.path, &row.anchor, &row.fingerprint, &row.identity, &row.revision)
	if err == sql.ErrNoRows {
		return row, errPreviewSnapshotStale
	}
	if err != nil {
		return row, err
	}
	if !pickerCopyHex(row.fingerprint, sha256.Size*2) || row.identity == "" || row.revision <= 0 {
		return row, errPreviewSnapshotStale
	}
	return row, nil
}

// verifyPickerCopySource returns only the canonical revision, not source bytes.
// The caller owns the admitted session operation. The repository lock and
// held descriptors fence this proof, not later use.
func (p *previewSession) verifyPickerCopySource(ctx context.Context, id int64) (revision string, err error) {
	if id <= 0 || p.repo == nil || p.root == nil || p.repo.DB == nil || p.repo.Path != p.root.path {
		return "", errPreviewSnapshotInvalid
	}
	unlock, ok := tryPreviewReadLocks(ctx, p.repo.Path, id)
	if !ok {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errPreviewSnapshotBusy
	}
	defer unlock()
	row, err := p.pickerCopyRow(ctx, id)
	if err != nil {
		return "", err
	}
	active, err := filepath.Rel(p.root.path, row.path)
	first, _, _ := strings.Cut(active, string(filepath.Separator))
	if err != nil || !filepath.IsAbs(row.path) || filepath.Clean(row.path) != row.path ||
		!filepath.IsLocal(active) || strings.EqualFold(first, ".loom") || !strings.EqualFold(filepath.Ext(active), ".png") {
		return "", errPreviewSnapshotStale
	}
	links := uint64(1)
	var anchor string
	if row.anchor != "" {
		anchor, err = filepath.Rel(p.root.path, row.anchor)
		if err != nil || !filepath.IsAbs(row.anchor) || filepath.Clean(row.anchor) != row.anchor || !validPickerCopyAnchor(anchor) {
			return "", errPreviewSnapshotStale
		}
		links = 2
	}
	var release []func() error
	defer func() {
		for i := len(release) - 1; i >= 0; i-- {
			if closeErr := release[i](); closeErr != nil {
				revision, err = "", errors.Join(err, closeErr)
			}
		}
	}()
	pin := func(path string, read bool) (*os.File, os.FileInfo, error) {
		file, closeName, err := pinPickerCopyName(p.root, path, links, read)
		if err != nil {
			return nil, nil, err
		}
		release = append(release, closeName)
		identity, count, err := pickerCopyIdentity(file)
		if err != nil {
			return nil, nil, err
		}
		if identity != row.identity || count != links {
			return nil, nil, errPreviewSnapshotStale
		}
		info, err := file.Stat()
		return file, info, err
	}
	if anchor != "" {
		if _, _, err := pin(anchor, false); err != nil {
			return "", err
		}
	}
	file, before, err := pin(active, true)
	if err != nil {
		return "", err
	}
	if before.Size() <= 0 || before.Size() > scannedPNGByteLimit {
		return "", errPreviewSnapshotInvalid
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(pickerCopyReader{ctx, file}, scannedPNGByteLimit+1))
	if err != nil {
		return "", err
	}
	if n != before.Size() || hex.EncodeToString(hash.Sum(nil)) != row.fingerprint {
		return "", errPreviewSnapshotStale
	}
	if anchor != "" {
		if _, _, err := pin(anchor, false); err != nil {
			return "", err
		}
	}
	_, after, err := pin(active, false)
	if err != nil {
		return "", err
	}
	current, err := p.pickerCopyRow(ctx, id)
	if err != nil {
		return "", err
	}
	if row != current || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return "", errPreviewSnapshotStale
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return previewRevision(row.path, after.Size(), after.ModTime(), row.revision), nil
}

func validPickerCopyAnchor(path string) bool {
	parts := strings.Split(path, string(filepath.Separator))
	if len(parts) != 4 || parts[0] != ".loom" || parts[1] != "import-anchors" ||
		!pickerCopyHex(parts[2], 32) || len(parts[3]) != 3 || strings.Trim(parts[3], "0123456789") != "" {
		return false
	}
	ordinal, err := strconv.Atoi(parts[3])
	return err == nil && ordinal < maxClipboardItems
}

func pickerCopyHex(value string, length int) bool {
	return len(value) == length && strings.Trim(value, "0123456789abcdef") == ""
}

type pickerCopyReader struct {
	ctx context.Context
	in  io.Reader
}

func (r pickerCopyReader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.in.Read(data)
}
