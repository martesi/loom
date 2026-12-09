//go:build windows

package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"loom/internal/store"
)

// Windows no-delete-share directory handles prevent a checked parent from
// being renamed or replaced before the leaf handles are moved.
type inspectorRepresentation struct {
	repoPath        string
	entry           inspectorRepresentationStep
	held            []*os.File
	parent, stash   *os.File
	prior, incoming *os.File
	stageAtStash    bool
	ownStage        bool
}

func (m *inspectorRepresentation) Close() {
	if m.incoming != nil {
		if m.stageAtStash {
			// Delete the same staged file, not a later directory entry.
			deleteFile := byte(1)
			_ = windows.NtSetInformationFile(windows.Handle(m.incoming.Fd()),
				&windows.IO_STATUS_BLOCK{}, &deleteFile, 1, windows.FileDispositionInformation)
		}
		_ = m.incoming.Close()
	}
	if m.prior != nil {
		_ = m.prior.Close()
	}
	for i := len(m.held) - 1; i >= 0; i-- {
		_ = m.held[i].Close()
	}
}

func openInspectorRepresentation(repoPath string, s inspectorRepresentationStep, initialize bool) (_ *inspectorRepresentation, err error) {
	if s.ID <= 0 || s.BeforeHash == "" || s.IncomingHash == "" || s.BeforeIdentity == "" || filepath.Dir(s.Before) != filepath.Dir(s.After) {
		return nil, ErrStaleImagePath
	}
	for _, path := range []string{s.Before, s.After} {
		if clean, err := store.MovePath(path); err != nil || clean != path {
			return nil, ErrStaleImagePath
		}
	}
	for _, name := range []string{s.Incoming, s.Outgoing} {
		if filepath.Base(name) != name || strings.ContainsAny(name, `:\/`) ||
			!strings.HasPrefix(name, "representation-") || !store.IsMediaFile(name) {
			return nil, ErrStaleImagePath
		}
	}
	root, err := openWindowsMoveRoot(repoPath)
	if err != nil {
		return nil, err
	}
	m := &inspectorRepresentation{repoPath: repoPath, entry: s, held: []*os.File{root}}
	defer func() {
		if err != nil {
			m.Close()
		}
	}()
	m.parent, err = m.pinDirectory(filepath.Dir(s.Before), false)
	if err != nil {
		return nil, errors.Join(ErrStaleImagePath, err)
	}
	m.stash, err = m.pinDirectory(inspectorRepresentationStash(s.ID), initialize)
	if err != nil {
		return nil, err
	}
	m.prior, err = openWindowsRepresentationFile(m.parent, filepath.Base(s.Before))
	if err != nil {
		return nil, errors.Join(ErrStaleImagePath, err)
	}
	return m, nil
}

func (m *inspectorRepresentation) pinDirectory(relative string, create bool) (*os.File, error) {
	dir := m.held[0]
	if relative == "." {
		return dir, nil
	}
	path := m.repoPath
	for part := range strings.SplitSeq(relative, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		const access = windows.FILE_READ_ATTRIBUTES | windows.FILE_TRAVERSE
		const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE
		disposition := uint32(windows.FILE_OPEN)
		if create {
			disposition = windows.FILE_OPEN_IF
		}
		next, err := openWindowsPinnedComponent(dir, part, true, access, share, 0, disposition)
		if err != nil {
			return nil, err
		}
		m.held = append(m.held, next)
		if !moveDirectoryMatches(next, path) {
			return nil, ErrStaleImagePath
		}
		dir = next
	}
	return dir, nil
}

func openWindowsRepresentationFile(parent *os.File, name string) (*os.File, error) {
	const access = windows.DELETE | windows.FILE_READ_ATTRIBUTES | windows.FILE_READ_DATA
	return openWindowsPreviewComponent(parent, name, false, access, windows.FILE_SHARE_READ, 1)
}

func representationIdentity(file *os.File) (string, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		return "", err
	}
	return fmt.Sprintf("%08x:%08x%08x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}

func (m *inspectorRepresentation) stage(data []byte) error {
	const access = windows.DELETE | windows.FILE_READ_ATTRIBUTES | windows.FILE_READ_DATA | windows.FILE_WRITE_DATA
	file, err := openWindowsPinnedComponent(m.stash, m.entry.Incoming, false, access, windows.FILE_SHARE_READ, 1, windows.FILE_CREATE)
	if err != nil {
		return err
	}
	m.incoming, m.stageAtStash, m.ownStage = file, true, true
	m.entry.IncomingIdentity, err = representationIdentity(file)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	_, err = file.Seek(0, io.SeekStart)
	return err
}

func (m *inspectorRepresentation) updateCatalog(ctx context.Context, tx *sql.Tx, sourceRevision int64) error {
	s := m.entry
	target := filepath.Join(m.repoPath, s.After)
	if err := checkInspectorMutationReady(tx); err != nil {
		return err
	}
	if err := checkInspectorCatalogCollision(tx, s.ID, target); err != nil {
		return err
	}
	for _, source := range []struct {
		file           *os.File
		hash, identity string
	}{{m.prior, s.BeforeHash, s.BeforeIdentity}, {m.incoming, s.IncomingHash, s.IncomingIdentity}} {
		if identity, err := representationIdentity(source.file); err != nil || identity != source.identity {
			return errors.Join(ErrStaleImagePath, err)
		}
		hash := sha256.New()
		if _, err := io.Copy(hash, exportReader{ctx, source.file}); err != nil {
			return err
		}
		if fmt.Sprintf("%x", hash.Sum(nil)) != source.hash {
			return ErrStaleImagePath
		}
	}
	info, err := m.incoming.Stat()
	if err != nil {
		return err
	}
	marker := fmt.Sprintf("stat:%d:%d", info.Size(), info.ModTime().UnixNano())
	result, err := tx.Exec(`
		UPDATE images
		SET file_path = ?, file_size = ?, thumb_path = NULL, width = NULL, height = NULL,
		    content_hash = ?, source_fingerprint = ?, source_revision = source_revision + 1,
		    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = ? AND file_path = ? AND source_fingerprint = ? AND trashed = 0 AND import_undone = 0
		  AND (? = 0 OR source_revision = ?)`,
		target, info.Size(), marker, s.IncomingHash, s.ID, filepath.Join(m.repoPath, s.Before),
		s.BeforeHash, sourceRevision, sourceRevision)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); n != 1 || err != nil {
		return errors.Join(ErrStaleImagePath, err)
	}
	_, err = tx.Exec(`UPDATE import_file_ownership SET active_file_identity = ?, active_sha256 = ? WHERE image_id = ?`,
		s.IncomingIdentity, s.IncomingHash, s.ID)
	return err
}

func (m *inspectorRepresentation) rename(reverse bool) error {
	s := m.entry
	if reverse {
		if err := renameWindowsPinnedFile(m.incoming, m.parent, m.stash, s.Incoming); err != nil {
			return err
		}
		return renameWindowsPinnedFile(m.prior, m.stash, m.parent, filepath.Base(s.Before))
	}
	if err := renameWindowsPinnedFile(m.prior, m.parent, m.stash, s.Outgoing); err != nil {
		return err
	}
	if err := renameWindowsPinnedFile(m.incoming, m.stash, m.parent, filepath.Base(s.After)); err != nil {
		if restoreErr := renameWindowsPinnedFile(m.prior, m.stash, m.parent, filepath.Base(s.Before)); restoreErr != nil {
			return errors.Join(store.ErrMoveUnconfirmed, err, restoreErr)
		}
		return err
	}
	m.stageAtStash = false
	return nil
}

func (m *inspectorRepresentation) compensate(cause error) error {
	if err := m.rename(true); err != nil {
		return errors.Join(store.ErrMoveUnconfirmed, cause, err)
	}
	// A failed commit restored both files. The forward operation owns only
	// the generated scratch file; history replays keep both representations.
	m.stageAtStash = m.ownStage
	return cause
}

func replaceInspectorRepresentation(ctx context.Context, repo *store.Repo, asset LibraryRow, originalIdentity, extension string, data []byte) error {
	before, err := filepath.Rel(repo.Path, asset.FilePath)
	if err != nil || !filepath.IsLocal(before) {
		return ErrStaleImagePath
	}
	oldExt := filepath.Ext(before)
	entry := inspectorRepresentationStep{
		ID: asset.ID, Before: before, After: strings.TrimSuffix(before, oldExt) + extension,
		Outgoing: "representation-" + rand.Text() + oldExt, Incoming: "representation-" + rand.Text() + extension,
		BeforeHash: asset.SourceFingerprint, IncomingHash: fmt.Sprintf("%x", sha256.Sum256(data)),
		BeforeIdentity: originalIdentity,
	}
	move, err := openInspectorRepresentation(repo.Path, entry, true)
	if err != nil {
		return err
	}
	defer move.Close()
	if err := move.stage(data); err != nil {
		return err
	}
	if err := repo.PrepareOperationLog(); err != nil {
		return err
	}
	tx, err := repo.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := move.updateCatalog(ctx, tx, asset.SourceRevision); err != nil {
		return err
	}
	forward, _ := json.Marshal(step(stepInspectorRepresentation, move.entry))
	inverse, _ := json.Marshal(step(stepInspectorRepresentation, move.entry.inverse()))
	if err := repo.RecordOperationInTx(tx, stepInspectorRepresentation, string(forward), string(inverse)); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := move.rename(false); err != nil {
		return err
	}
	if err := repo.CommitOperationLogTx(tx); err != nil {
		return move.compensate(err)
	}
	return nil
}

func prepareInspectorRepresentationReplay(repoPath string, tx *sql.Tx, raw json.RawMessage) (pinnedHistoryMove, error) {
	var entry inspectorRepresentationStep
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	move, err := openInspectorRepresentation(repoPath, entry, false)
	if err != nil {
		return nil, err
	}
	move.incoming, err = openWindowsRepresentationFile(move.stash, entry.Incoming)
	if err == nil {
		err = move.updateCatalog(context.Background(), tx, 0)
	}
	if err != nil {
		move.Close()
		return nil, err
	}
	return move, nil
}
