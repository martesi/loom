//go:build linux || windows

package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinkedPosterReadsOnlyExactCacheAndKeepsOriginalConfined(t *testing.T) {
	repo, root, id, token, cache := snapshotFixture(t)
	source := filepath.Join(repo.Path, "source.png")
	outside := t.TempDir()
	target := filepath.Join(outside, "linked-original.png")
	if err := os.Rename(source, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, source); err != nil {
		t.Skipf("file symlink unavailable: %v", err)
	}
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.CloseError() })
	request := PreviewRequest{ImageID: id, Tier: 640, RequestID: 7, Version: 12}
	assertNoImage := func(context string, result PreviewResult, err error) {
		t.Helper()
		if err == nil || result.Outcome == PreviewReady || result.Image != nil {
			t.Fatalf("%s read outside or stale pixels: %+v, %v", context, result, err)
		}
	}
	linkImage, err := repo.GetImageByID(id)
	if err != nil {
		t.Fatal(err)
	}
	result, err := session.LookupLightboxRendition(t.Context(), request, source, linkImage.SourceRevision, linkImage.SourceFingerprint)
	assertNoImage("full image of an external link", result, err)
	result, err = session.LookupPosterRendition(t.Context(), request)
	if err != nil || result.Outcome != PreviewReady || result.Image == nil || result.Revision != token ||
		result.RequestID != request.RequestID || result.Version != request.Version {
		t.Fatalf("linked poster with an exact cache: %+v, %v", result, err)
	}

	if _, err = repo.DB.Exec("UPDATE images SET source_revision=source_revision+1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	result, err = session.LookupPosterRendition(t.Context(), request)
	assertNoImage("obsolete recorded cache revision", result, err)
	if _, err = repo.DB.Exec("UPDATE images SET source_revision=source_revision-1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	result, err = session.LookupPosterRendition(t.Context(), request)
	assertNoImage("uncached external link", result, err)
	outsideCache := filepath.Join(outside, "poster.webp")
	if err := os.WriteFile(outsideCache, previewFixture(t), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideCache, cache); err != nil {
		t.Fatal(err)
	}
	result, err = session.LookupPosterRendition(t.Context(), request)
	assertNoImage("cache link pointing outside the repository", result, err)

	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	internal := filepath.Join(repo.Path, "linked-in.png")
	if err := os.Rename(target, internal); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(internal), source); err != nil {
		t.Fatal(err)
	}
	// The existing source snapshot may follow a link that stays inside.
	if _, err := root.sourceSnapshot(source); err != nil {
		t.Fatalf("internal link no longer allowed for source snapshots: %v", err)
	}
}
