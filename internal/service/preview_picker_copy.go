//go:build linux || windows

package service

import (
	"bytes"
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

type pickerSourceProof struct {
	row      pickerCopyRow
	info     os.FileInfo
	revision string
	data     []byte
}

func (a pickerSourceProof) matches(b pickerSourceProof) bool {
	return a.row == b.row && a.revision == b.revision && samePreviewFileVersion(a.info, b.info)
}

func (p *previewSession) verifyPickerCopySource(ctx context.Context, id int64) (string, error) {
	proof, err := p.provePickerCopy(ctx, id, false)
	return proof.revision, err
}

// The caller owns the admitted session operation. Captured bytes are from
// the same held file whose identities and digest were checked.
func (p *previewSession) provePickerCopy(ctx context.Context, id int64, capture bool) (pickerSourceProof, error) {
	if id <= 0 || p.repo == nil || p.root == nil || p.repo.DB == nil || p.repo.Path != p.root.path {
		return pickerSourceProof{}, errPreviewSnapshotInvalid
	}
	unlock, ok := tryPreviewReadLocks(ctx, p.repo.Path, id)
	if !ok {
		if ctx.Err() != nil {
			return pickerSourceProof{}, ctx.Err()
		}
		return pickerSourceProof{}, errPreviewSnapshotBusy
	}
	defer unlock()
	return p.provePickerCopyLocked(ctx, id, capture)
}

func (p *previewSession) provePickerCopyLocked(ctx context.Context, id int64, capture bool) (proof pickerSourceProof, err error) {
	row, err := p.pickerCopyRow(ctx, id)
	if err != nil {
		return pickerSourceProof{}, err
	}
	active, err := filepath.Rel(p.root.path, row.path)
	first, _, _ := strings.Cut(active, string(filepath.Separator))
	if err != nil || !filepath.IsAbs(row.path) || filepath.Clean(row.path) != row.path ||
		!filepath.IsLocal(active) || strings.EqualFold(first, ".loom") || !strings.EqualFold(filepath.Ext(active), ".png") {
		return pickerSourceProof{}, errPreviewSnapshotStale
	}
	links := uint64(1)
	var anchor string
	if row.anchor != "" {
		anchor, err = filepath.Rel(p.root.path, row.anchor)
		if err != nil || !filepath.IsAbs(row.anchor) || filepath.Clean(row.anchor) != row.anchor || !validPickerCopyAnchor(anchor) {
			return pickerSourceProof{}, errPreviewSnapshotStale
		}
		links = 2
	}
	var release []func() error
	defer func() {
		for i := len(release) - 1; i >= 0; i-- {
			if closeErr := release[i](); closeErr != nil {
				proof, err = pickerSourceProof{}, errors.Join(err, closeErr)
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
			return pickerSourceProof{}, err
		}
	}
	file, before, err := pin(active, true)
	if err != nil {
		return pickerSourceProof{}, err
	}
	if before.Size() <= 0 || before.Size() > scannedPNGByteLimit {
		return pickerSourceProof{}, errPreviewSnapshotInvalid
	}
	hash := sha256.New()
	var data bytes.Buffer
	var output io.Writer = hash
	if capture {
		output = io.MultiWriter(hash, &data)
	}
	n, err := io.Copy(output, io.LimitReader(pickerCopyReader{ctx, file}, scannedPNGByteLimit+1))
	if err != nil {
		return pickerSourceProof{}, err
	}
	if n != before.Size() || hex.EncodeToString(hash.Sum(nil)) != row.fingerprint {
		return pickerSourceProof{}, errPreviewSnapshotStale
	}
	if anchor != "" {
		if _, _, err := pin(anchor, false); err != nil {
			return pickerSourceProof{}, err
		}
	}
	_, after, err := pin(active, false)
	if err != nil {
		return pickerSourceProof{}, err
	}
	current, err := p.pickerCopyRow(ctx, id)
	if err != nil {
		return pickerSourceProof{}, err
	}
	if row != current || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return pickerSourceProof{}, errPreviewSnapshotStale
	}
	if err := ctx.Err(); err != nil {
		return pickerSourceProof{}, err
	}
	return pickerSourceProof{row, after, previewRevision(row.path, after.Size(), after.ModTime(), row.revision), data.Bytes()}, nil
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
