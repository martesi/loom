//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var errPickedLinkUnstableIdentity = errors.New("native Link original has no durable file identity")

// This file lives in Loom's per-user settings, never in the repository.
// The imported entry is not permission to open the path it points at.
type pickedLinkApproval struct {
	RootID, Entry, Source, ParentID, FileID, Anchor string
}

func pickedLinkApprovalPath(repo string, id int64) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "Loom", "picked-links")
	if rel, err := filepath.Rel(repo, dir); err == nil && filepath.IsLocal(rel) {
		return "", errLightboxLinkScope
	}
	key := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d", repo, id))
	return filepath.Join(dir, hex.EncodeToString(key[:])+".json"), nil
}

func checkPickedLinkDirectory(repo, name string) error {
	dir := filepath.Dir(name)
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || runtime.GOOS == "linux" && info.Mode().Perm()&0077 != 0 {
		return errLightboxLinkScope
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(repo, real); err == nil && filepath.IsLocal(rel) {
		return errLightboxLinkScope
	}
	return nil
}

func loadPickedLink(repo string, id int64) (pickedLinkApproval, error) {
	path, err := pickedLinkApprovalPath(repo, id)
	if err != nil {
		return pickedLinkApproval{}, err
	}
	if err := checkPickedLinkDirectory(repo, path); err != nil {
		return pickedLinkApproval{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return pickedLinkApproval{}, err
	}
	data, err := io.ReadAll(io.LimitReader(file, 64<<10))
	if err := errors.Join(err, file.Close()); err != nil {
		return pickedLinkApproval{}, err
	}
	var approval pickedLinkApproval
	if err := json.Unmarshal(data, &approval); err != nil {
		return pickedLinkApproval{}, err
	}
	return approval, nil
}

func rememberPickedLink(repo string, id int64, entry, anchor string, source nativeImportSource, hardlink bool) (err error) {
	defer func() {
		if err == errPickedLinkUnstableIdentity {
			err = nil // Preserve Link import on filesystems without durable identities.
		}
	}()
	if !filepath.IsAbs(source.path) || filepath.Clean(source.path) != source.path ||
		strings.HasPrefix(filepath.ToSlash(source.path), "//") || source.identity == "" {
		return errLightboxLinkScope
	}
	root, err := os.OpenRoot(repo)
	if err != nil {
		return err
	}
	defer root.Close()
	rootID, err := pickedLinkRootID(root)
	if err != nil {
		return err
	}
	approval := pickedLinkApproval{RootID: rootID, Entry: filepath.Base(entry)}
	if filepath.Join(repo, approval.Entry) != entry {
		return errLightboxLinkScope
	}
	if hardlink {
		approval.Anchor, err = filepath.Rel(repo, anchor)
		if err != nil || !validPickedLinkAnchor(approval.Anchor) {
			return errLightboxLinkScope
		}
		approval.FileID, err = pickedLinkFileID(&confinedPreview{root: root, path: repo}, approval.Anchor, source.identity)
		if err != nil {
			return err
		}
	} else {
		approval.Source = source.path
		parent, err := os.OpenRoot(filepath.Dir(source.path))
		if err != nil {
			return err
		}
		defer parent.Close()
		approval.ParentID, err = pickedLinkRootID(parent)
		if err != nil {
			return err
		}
		external := &confinedPreview{root: parent, path: filepath.Dir(source.path)}
		approval.FileID, err = pickedLinkFileID(external, filepath.Base(source.path), source.identity)
		if err != nil {
			return err
		}
	}
	path, err := pickedLinkApprovalPath(repo, id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := checkPickedLinkDirectory(repo, path); err != nil {
		return err
	}
	data, err := json.Marshal(approval)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "approval-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func pickedLinkRootID(root *os.Root) (string, error) {
	file, err := root.Open(".")
	if err != nil {
		return "", err
	}
	id, err := pickedLinkIdentity(file)
	if closeErr := file.Close(); closeErr != nil {
		return "", errors.Join(err, closeErr)
	}
	return id, err
}

func pickedLinkIdentity(file *os.File) (string, error) {
	id, _, err := pickerCopyIdentity(file)
	if err != nil {
		return "", err
	}
	return pickedLinkFileStamp(file, id)
}

func pickedLinkFileID(root *confinedPreview, name, expected string) (string, error) {
	file, release, err := pinPickerCopyName(root, name, 0, false)
	if err != nil {
		return "", err
	}
	id, _, statErr := pickerCopyIdentity(file)
	if statErr != nil || id != expected {
		return "", errors.Join(statErr, errLightboxLinkScope, release())
	}
	stamp, err := pickedLinkFileStamp(file, id)
	if closeErr := release(); closeErr != nil {
		return "", errors.Join(err, closeErr)
	}
	return stamp, err
}

func validPickedLinkAnchor(path string) bool {
	if !filepath.IsLocal(path) || filepath.Clean(path) != path {
		return false
	}
	parts := strings.Split(path, string(filepath.Separator))
	return len(parts) == 4 && parts[0] == ".loom" && parts[1] == "import-anchors"
}

// Only a current, app-approved native link can take this branch. Other links
// continue to use the contained-original or verified-cache capabilities.
func (p *previewSession) pickedLinkedOriginal(ctx context.Context, r PreviewRequest, selected previewSnapshotRow) (image.Image, *PreviewAnimation, string, bool, error) {
	approval, err := loadPickedLink(p.repo.Path, r.ImageID)
	if err != nil {
		return nil, nil, "", false, nil
	}
	ext := strings.ToLower(filepath.Ext(selected.path))
	if !lightboxStillExtension(ext) {
		return nil, nil, "", true, errLightboxLinkDecode
	}
	var data bytes.Buffer
	token, before, err := p.readPickedLink(ctx, r, selected, approval, &data, nil)
	if err != nil {
		return nil, nil, "", true, err
	}
	pixels, animation := decodeLightboxOriginal(ctx, data.Bytes(), ext)
	if err := ctx.Err(); err != nil {
		return nil, nil, "", true, err
	}
	if pixels == nil {
		return nil, nil, "", true, errLightboxLinkDecode
	}
	current, err := loadPickedLink(p.repo.Path, r.ImageID)
	if err != nil || current != approval {
		return nil, nil, "", true, errLightboxLinkScope
	}
	currentToken, _, err := p.readPickedLink(ctx, r, selected, approval, io.Discard, before)
	if err != nil || currentToken != token {
		return nil, nil, "", true, errors.Join(err, errPreviewSnapshotStale)
	}
	return pixels, animation, token, true, ctx.Err()
}

func (p *previewSession) readPickedLink(ctx context.Context, r PreviewRequest, selected previewSnapshotRow, approval pickedLinkApproval, dst io.Writer, previous os.FileInfo) (token string, info os.FileInfo, err error) {
	unlock, ok := tryPreviewReadLocks(ctx, p.repo.Path, r.ImageID)
	if !ok {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		return "", nil, errPreviewSnapshotBusy
	}
	defer unlock()
	row, token, err := p.recordedLinkedSource(ctx, r)
	if err != nil || row != selected {
		return "", nil, errors.Join(err, errPreviewSnapshotStale)
	}
	rootID, err := pickedLinkRootID(p.root.root)
	if err != nil || rootID != approval.RootID || approval.FileID == "" || !filepath.IsLocal(approval.Entry) ||
		filepath.Base(approval.Entry) != approval.Entry || filepath.Join(p.repo.Path, approval.Entry) != row.path {
		return "", nil, errors.Join(err, errLightboxLinkScope)
	}
	var closeAll []func() error
	defer func() {
		for i := len(closeAll) - 1; i >= 0; i-- {
			if closeErr := closeAll[i](); closeErr != nil {
				token, info, err = "", nil, joinRenditionErrors(err, closeErr)
			}
		}
	}()
	root, leaf := p.root, approval.Entry
	if approval.Anchor != "" {
		if !validPickedLinkAnchor(approval.Anchor) {
			return "", nil, errLightboxLinkScope
		}
		file, release, err := pinPickerCopyName(p.root, approval.Anchor, 0, false)
		if err != nil {
			return "", nil, errLightboxLinkScope
		}
		closeAll = append(closeAll, release)
		identity, err := pickedLinkIdentity(file)
		if err != nil || identity != approval.FileID {
			return "", nil, errLightboxLinkScope
		}
	} else {
		actual, err := p.root.root.Readlink(leaf)
		if err != nil || actual != approval.Source || !filepath.IsAbs(actual) || filepath.Clean(actual) != actual ||
			strings.HasPrefix(filepath.ToSlash(actual), "//") {
			return "", nil, errLightboxLinkScope
		}
		parentPath := filepath.Dir(approval.Source)
		parent, err := os.OpenRoot(parentPath)
		if err != nil {
			return "", nil, errLightboxLinkScope
		}
		closeAll = append(closeAll, parent.Close)
		id, err := pickedLinkRootID(parent)
		if err != nil || id == "" || id != approval.ParentID {
			return "", nil, errors.Join(err, errLightboxLinkScope)
		}
		root, leaf = &confinedPreview{root: parent, path: parentPath}, filepath.Base(approval.Source)
	}
	// Pin metadata first. Do not open the selected target for file data until
	// both native file handles agree with authorization.
	pinned, releasePinned, err := pinPickerCopyName(root, leaf, 0, false)
	if err != nil {
		return "", nil, errLightboxLinkScope
	}
	closeAll = append(closeAll, releasePinned)
	identity, err := pickedLinkIdentity(pinned)
	if err != nil || identity != approval.FileID {
		return "", nil, errors.Join(err, errLightboxLinkScope)
	}
	file, release, err := openPickedLinkData(root, leaf, pinned)
	if err != nil {
		return "", nil, errLightboxLinkScope
	}
	closeAll = append(closeAll, release)
	identity, err = pickedLinkIdentity(file)
	if err != nil || identity != approval.FileID {
		return "", nil, errors.Join(err, errLightboxLinkScope)
	}
	info, err = file.Stat()
	if err != nil {
		return "", nil, err
	}
	if info.Size() <= 0 {
		return "", nil, errInvalidPreviewFile
	}
	if info.Size() > scannedPNGByteLimit {
		return "", nil, errLightboxLinkSize
	}
	if previous != nil && !samePreviewFileVersion(previous, info) ||
		previewRevision(row.path, info.Size(), info.ModTime(), row.revision) != token {
		return "", nil, errPreviewSnapshotStale
	}
	if err := copyVerifiedRenditionSource(ctx, dst, file, info, row.fingerprint); err != nil {
		return "", nil, err
	}
	if approval.Anchor == "" {
		actual, err := p.root.root.Readlink(approval.Entry)
		if err != nil || actual != approval.Source {
			return "", nil, errLightboxLinkScope
		}
	}
	return token, info, ctx.Err()
}
