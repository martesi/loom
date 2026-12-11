//go:build linux || windows

package service

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLinkedLightboxUsesOnlyCurrentThumbnailCache(t *testing.T) {
	repo, _, id, token, fullCache := snapshotFixture(t)
	source := filepath.Join(repo.Path, "source.png")
	// There are no outside bytes to read. The catalog still records the
	// original, and the symlink itself remains present inside the repository.
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "nonexistent.png"), source); err != nil {
		t.Skipf("file symlink unavailable: %v", err)
	}
	row, err := repo.GetImageByID(id)
	if err != nil {
		t.Fatal(err)
	}
	s, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.CloseError() })
	req := PreviewRequest{ImageID: id, Tier: 640, RequestID: 7, Version: 12}
	noPixels := func(label string, revision int64) {
		t.Helper()
		result, err := s.LookupLightboxRendition(t.Context(), req, source, revision, row.SourceFingerprint)
		if err == nil || result.Outcome == PreviewReady || result.Image != nil {
			t.Fatalf("%s returned pixels: %+v / %v", label, result, err)
		}
	}
	noPixels("other tier is not the thumbnail", row.SourceRevision)
	cache := filepath.Join(filepath.Dir(fullCache), strings.Replace(filepath.Base(fullCache), "-640-", "-320-", 1))
	if err := os.WriteFile(cache, previewFixture(t), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := s.LookupLightboxRendition(t.Context(), req, source, row.SourceRevision, row.SourceFingerprint)
	if err != nil || result.Outcome != PreviewReady || !result.ThumbnailOnly || result.Image == nil || result.Revision != token ||
		result.Tier != req.Tier || result.RequestID != req.RequestID || result.Version != req.Version {
		t.Fatalf("current cached thumbnail did not load for the selected request: %+v / %v", result, err)
	}

	if runtime.GOOS == "linux" {
		// A joined cleanup error is not the bare confinement refusal, even
		// when errors.Is reports that the refusal is one of its causes.
		closeFailure := errors.New("injected symlink handle close failure")
		s.inner.root.closeSymlink = func(file *os.File) error {
			return errors.Join(file.Close(), errInvalidPreviewFile, closeFailure)
		}
		result, err := s.LookupLightboxRendition(t.Context(), req, source, row.SourceRevision, row.SourceFingerprint)
		s.inner.root.closeSymlink = nil
		if !errors.Is(err, closeFailure) || result.Outcome != PreviewFailed || result.Image != nil || result.ThumbnailOnly {
			t.Fatalf("cached thumbnail masked an original cleanup error: %+v / %v", result, err)
		}
	}

	req.Tier = 650
	noPixels("invalid request tier", row.SourceRevision)
	req.Tier = 640
	noPixels("different displayed catalog revision", row.SourceRevision+1)
	if _, err := repo.DB.Exec("UPDATE images SET source_revision=source_revision+1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	noPixels("stale selected row", row.SourceRevision)
	noPixels("old thumbnail cache after revision change", row.SourceRevision+1)
}
