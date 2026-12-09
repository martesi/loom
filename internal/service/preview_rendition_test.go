//go:build linux || windows

package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRenditionColdCacheReusesPixelsAndRejectsReplacement(t *testing.T) {
	repo, _, id, _, cacheFile := snapshotFixture(t)
	if err := os.Remove(cacheFile); err != nil {
		t.Fatal(err)
	}
	s, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { <-s.Close() })
	fixture := previewFixture(t)
	req := PreviewRequest{ImageID: id, Tier: 640}
	encoderCalls := 0
	encode := func(_ context.Context, src, dst string, tier int, video bool) error {
		encoderCalls++
		data, err := os.ReadFile(src)
		if err != nil || string(data) != "source" || filepath.Dir(src) == repo.Path || tier != 640 || video {
			t.Errorf("incorrect detached rendition input: %q / %v", data, err)
		}
		return os.WriteFile(dst, fixture, 0600)
	}
	first, err := s.lookupRendition(t.Context(), req, encode)
	if err != nil || first.Outcome != PreviewReady || first.Image == nil || encoderCalls != 1 {
		t.Fatalf("cold rendition: outcome=%v calls=%d err=%v", first.Outcome, encoderCalls, err)
	}
	again, err := s.lookupRendition(t.Context(), req, encode)
	if err != nil || again.Image != first.Image || encoderCalls != 1 {
		t.Fatalf("repeat rendition: outcome=%v calls=%d err=%v", again.Outcome, encoderCalls, err)
	}
	if _, err := os.Stat(cacheFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rendition wrote into the repository cache: %v", err)
	}

	// A different tier is cold. Rewrite the original in place during encode,
	// preserving both stat fields used by revision tokens.
	req.Tier = 1280
	source := filepath.Join(repo.Path, "source.png")
	before, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.lookupRendition(t.Context(), req, func(ctx context.Context, src, dst string, _ int, _ bool) error {
		if err := encode(ctx, src, dst, 640, false); err != nil {
			return err
		}
		if err := os.WriteFile(source, []byte("edited"), 0600); err != nil {
			return err
		}
		return os.Chtimes(source, before.ModTime(), before.ModTime())
	})
	if result.Outcome != PreviewMiss || result.Image != nil || !errors.Is(err, errPreviewSnapshotStale) {
		t.Fatalf("stale rendition escaped: outcome=%v err=%v", result.Outcome, err)
	}

	// Explicit refresh accepts the replacement without advancing the revision.
	if _, err := repo.RefreshFingerprints(t.Context()); err != nil {
		t.Fatal(err)
	}
	req.Tier = 640
	result, err = s.lookupRendition(t.Context(), req, func(_ context.Context, src, dst string, _ int, _ bool) error {
		data, err := os.ReadFile(src)
		if err != nil || string(data) != "edited" {
			t.Errorf("incorrect refreshed rendition input: %q / %v", data, err)
		}
		return os.WriteFile(dst, fixture, 0600)
	})
	if err != nil || result.Outcome != PreviewReady || result.Image == first.Image || result.Revision != first.Revision {
		t.Fatalf("refresh reused stale decoded pixels or changed stat token: outcome=%v err=%v", result.Outcome, err)
	}
}

func TestRenditionCloseCancelsColdEncode(t *testing.T) {
	repo, _, id, _, cacheFile := snapshotFixture(t)
	if err := os.Remove(cacheFile); err != nil {
		t.Fatal(err)
	}
	s, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { <-s.Close() })
	started := make(chan struct{})
	finished := make(chan PreviewResult, 1)
	go func() {
		result, _ := s.lookupRendition(t.Context(), PreviewRequest{ImageID: id, Tier: 640},
			func(ctx context.Context, _, _ string, _ int, _ bool) error {
				close(started)
				<-ctx.Done()
				return ctx.Err()
			})
		finished <- result
	}()
	select {
	case <-started:
	case result := <-finished:
		t.Fatalf("encode never started: %+v", result)
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	done := s.Close()
	result := <-finished
	<-done
	if result.Outcome != PreviewCanceled || result.Image != nil || s.inner.renditions.used != 0 {
		t.Fatalf("closed session retained rendition: %+v", result)
	}
}

func TestLightboxRenditionPrefetchReusesWarmPixelsAndHonorsSource(t *testing.T) {
	repo, _, id, _, cacheFile := snapshotFixture(t)
	row, err := repo.GetImageByID(id)
	if err != nil {
		t.Fatal(err)
	}
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { <-session.Close() })
	req := PreviewRequest{ImageID: id, Tier: 640}
	stale, err := session.LookupLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision+1, row.SourceFingerprint)
	if stale.Image != nil || stale.Outcome != PreviewMiss || !errors.Is(err, errPreviewSnapshotStale) {
		t.Fatalf("a warm cache bypassed the displayed source guard: %v / %v", stale.Outcome, err)
	}
	prefetched, err := session.PrefetchLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || prefetched.Outcome != PreviewReady || prefetched.Image == nil {
		t.Fatalf("warm prefetch: %v / %v", prefetched.Outcome, err)
	}
	if err := os.Remove(cacheFile); err != nil {
		t.Fatal(err)
	}
	loaded, err := session.LookupLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || loaded.Outcome != PreviewReady || loaded.Image != prefetched.Image {
		t.Fatalf("foreground lookup decoded again rather than reusing prefetched pixels: %v / %v", loaded.Outcome, err)
	}
}
