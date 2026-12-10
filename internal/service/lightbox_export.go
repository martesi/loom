package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"loom/internal/store"
)

var (
	ErrLightboxExportPath    = errors.New("choose a new local file with the original extension")
	ErrLightboxExportCleanup = errors.New("original saved, but export cleanup failed")
)

// LightboxExportSupported reports whether the host can publish from a held file.
func LightboxExportSupported() bool {
	return runtime.GOOS == "linux" || runtime.GOOS == "windows"
}

// SaveLightboxOriginal copies the current registered source without reading or
// updating its preview cache. Publish only after the original is rechecked.
func SaveLightboxOriginal(ctx context.Context, repoPath string, asset LibraryRow, dest string) error {
	return saveLightboxOriginal(ctx, repoPath, asset, dest, nil)
}

// expectedIdentity captures the exact staged source for guarded replacement.
func saveLightboxOriginal(ctx context.Context, repoPath string, asset LibraryRow, dest string, expectedIdentity *string) (err error) {
	id, expected := asset.ID, asset.FilePath
	if asset.SourceRevision <= 0 || asset.SourceFingerprint == "" {
		return ErrStaleImagePath
	}
	published := false
	defer func() {
		if published && err != nil {
			err = errors.Join(ErrLightboxExportCleanup, err)
		}
	}()
	ext := filepath.Ext(expected)
	if !LightboxExportSupported() || id <= 0 || !filepath.IsAbs(dest) || filepath.Clean(dest) != dest ||
		!strings.EqualFold(ext, filepath.Ext(dest)) || !validExportName(filepath.Base(dest)) {
		return ErrLightboxExportPath
	}
	// Saving or staging an original is a foreground action. Brief preview
	// reads use the same gate, but must not make the action fail spuriously.
	unlock, err := store.LockRepoOperationsContext(ctx, repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	repo, err := store.OpenReadOnly(ctx, repoPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, repo.Close()) }()
	current, err := repo.GetImageByID(id)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(repo.Path, expected)
	if err != nil || !filepath.IsLocal(relative) || exportPrivatePath(relative) ||
		!exportMatchesSource(current, asset) || !store.IsMediaFile(relative) {
		return ErrStaleImagePath
	}
	root, err := os.OpenRoot(repo.Path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	sourceDir, err := openExportDirectory(root, filepath.Dir(relative))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, sourceDir.Close()) }()
	name := filepath.Base(relative)
	entry, err := sourceDir.Lstat(name)
	if err != nil || !entry.Mode().IsRegular() {
		return errors.Join(ErrStaleImagePath, err)
	}
	source, before, err := openRegularNativeSource(sourceDir, name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	if !samePreviewFileVersion(entry, before) || before.Size() == 0 {
		return ErrStaleImagePath
	}
	if expectedIdentity != nil {
		*expectedIdentity, err = representationIdentity(source)
		if err != nil || *expectedIdentity == "" {
			return errors.Join(ErrStaleImagePath, err)
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	parentPath, leaf := filepath.Dir(dest), filepath.Base(dest)
	parent, err := openAbsoluteExportDirectory(parentPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	if _, err := parent.Lstat(leaf); !os.IsNotExist(err) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	stageName := ".loom-export-" + rand.Text()
	if err := parent.Mkdir(stageName, 0o700); err != nil {
		return err
	}
	info, err := parent.Lstat(stageName)
	if err != nil || info.Mode().Type() != os.ModeDir {
		return errors.Join(ErrLightboxExportPath, err)
	}
	stage, err := parent.OpenRoot(stageName)
	if err != nil {
		return errors.Join(err, removeExportEntry(parent, stageName, info))
	}
	defer func() { err = errors.Join(err, removeExportEntry(parent, stageName, info), stage.Close()) }()
	openedStage, err := stage.Stat(".")
	if err != nil || !os.SameFile(info, openedStage) {
		return errors.Join(ErrLightboxExportPath, err)
	}
	out, err := stage.OpenFile("original", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	staged, err := out.Stat()
	if err != nil {
		return errors.Join(err, out.Close())
	}
	defer func() { err = errors.Join(err, removeExportEntry(stage, "original", staged), out.Close()) }()
	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(out, digest), io.LimitReader(exportReader{ctx, source}, before.Size()))
	if err == nil {
		err = out.Sync()
	}
	if err != nil {
		return err
	}
	// Reopen only the checked parent and compare the named source after streaming.
	fresh, err := openExportDirectory(root, filepath.Dir(relative))
	if err != nil {
		return err
	}
	after, statErr := fresh.Lstat(name)
	if err := errors.Join(statErr, fresh.Close()); err != nil {
		return err
	}
	if written != before.Size() || !samePreviewFileVersion(before, after) ||
		asset.SourceFingerprint != hex.EncodeToString(digest.Sum(nil)) {
		return ErrStaleImagePath
	}
	freshRow, err := repo.GetImageByID(id)
	if err != nil {
		return err
	}
	if !exportMatchesSource(freshRow, asset) {
		return ErrStaleImagePath
	}
	resolved, err := openAbsoluteExportDirectory(parentPath)
	if err != nil {
		return err
	}
	publishDir, err := parent.Open(".")
	if err != nil {
		return errors.Join(err, resolved.Close())
	}
	defer func() { err = errors.Join(err, publishDir.Close()) }()
	originalParent, originalErr := publishDir.Stat()
	resolvedParent, resolvedErr := resolved.Stat(".")
	if err := errors.Join(originalErr, resolvedErr, resolved.Close()); err != nil {
		return err
	}
	namedStage, dirErr := parent.Lstat(stageName)
	namedFile, fileErr := stage.Lstat("original")
	if err := errors.Join(dirErr, fileErr); err != nil {
		return err
	}
	if !os.SameFile(originalParent, resolvedParent) || !os.SameFile(info, namedStage) ||
		!namedFile.Mode().IsRegular() || !os.SameFile(staged, namedFile) || namedFile.Size() != written {
		return ErrLightboxExportPath
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Publish the pinned staging inode, with no destination replacement.
	if err := publishLightboxExport(out, publishDir, leaf); err != nil {
		return err
	}
	published = true
	return nil
}

func exportMatchesSource(current store.Image, expected LibraryRow) bool {
	return current.ID == expected.ID && current.FilePath == expected.FilePath &&
		!current.Trashed && !current.ImportUndone && current.SourceRevision == expected.SourceRevision &&
		current.SourceFingerprint == expected.SourceFingerprint
}

func openAbsoluteExportDirectory(path string) (*os.Root, error) {
	volume := filepath.VolumeName(path)
	if len(volume) > 2 {
		return nil, ErrLightboxExportPath
	}
	anchor := volume + string(filepath.Separator)
	relative, err := filepath.Rel(anchor, path)
	if err != nil || exportPrivatePath(relative) {
		return nil, ErrLightboxExportPath
	}
	root, err := os.OpenRoot(anchor)
	if err != nil {
		return nil, err
	}
	result, err := openExportDirectory(root, relative)
	if err := errors.Join(err, root.Close()); err != nil {
		if result != nil {
			err = errors.Join(err, result.Close())
		}
		return nil, err
	}
	return result, nil
}

// Walk each plain directory entry and compare it to its opened handle. A
// symlink/reparse point or a substituted directory never redirects the copy.
func openExportDirectory(root *os.Root, relative string) (*os.Root, error) {
	return openPlainDirectory(root, relative, false)
}

func openPlainDirectory(root *os.Root, relative string, create bool) (*os.Root, error) {
	if !filepath.IsLocal(relative) {
		return nil, ErrLightboxExportPath
	}
	current, err := root.OpenRoot(".")
	if err != nil || relative == "." {
		return current, err
	}
	for part := range strings.SplitSeq(relative, string(filepath.Separator)) {
		if create {
			if err := current.Mkdir(part, 0o700); err != nil && !os.IsExist(err) {
				return nil, errors.Join(err, current.Close())
			}
		}
		entry, err := current.Lstat(part)
		if err != nil || entry.Mode().Type() != os.ModeDir {
			return nil, errors.Join(ErrLightboxExportPath, err, current.Close())
		}
		next, err := current.OpenRoot(part)
		if err := errors.Join(err, current.Close()); err != nil {
			if next != nil {
				err = errors.Join(err, next.Close())
			}
			return nil, err
		}
		got, err := next.Stat(".")
		if err != nil || !os.SameFile(entry, got) {
			return nil, errors.Join(ErrLightboxExportPath, err, next.Close())
		}
		current = next
	}
	return current, nil
}

func exportPrivatePath(relative string) bool {
	for part := range strings.SplitSeq(relative, string(filepath.Separator)) {
		if strings.EqualFold(part, ".loom") {
			return true
		}
	}
	return false
}

func validExportName(name string) bool {
	if runtime.GOOS == "windows" &&
		(strings.ContainsAny(name, `<>"|?*`) || strings.IndexFunc(name, unicode.IsControl) >= 0) {
		return false
	}
	stem, _, _ := strings.Cut(name, ".")
	return name != "." && filepath.IsLocal(name) && !strings.ContainsAny(name, `/\\:`) &&
		strings.TrimRight(name, " .") == name && (stem == "" || filepath.IsLocal(strings.TrimRight(stem, " ")))
}

// Remove only the entry still identified as this export's stage.
func removeExportEntry(root *os.Root, name string, expected os.FileInfo) error {
	found, err := root.Lstat(name)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !os.SameFile(expected, found) {
		return errors.Join(ErrLightboxExportPath, err)
	}
	return root.Remove(name)
}

type exportReader struct {
	ctx context.Context
	in  io.Reader
}

func (r exportReader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.in.Read(data)
}
