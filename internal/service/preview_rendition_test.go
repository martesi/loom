//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"net/http/httptest"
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
	if err != nil || again.Image == nil || encoderCalls != 1 {
		t.Fatalf("repeat rendition: outcome=%v calls=%d err=%v", again.Outcome, encoderCalls, err)
	}
	if data, err := os.ReadFile(cacheFile); err != nil || !bytes.Equal(data, fixture) {
		t.Fatalf("rendition did not publish WebP at the Wails cache key: %v", err)
	}
	<-s.Close()
	reopened, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { <-reopened.Close() })
	s = reopened
	warm, err := s.lookupRendition(t.Context(), req, encode)
	if err != nil || warm.Outcome != PreviewReady || warm.Image == nil || encoderCalls != 1 {
		t.Fatalf("new session did not reuse persisted pixels: outcome=%v calls=%d err=%v", warm.Outcome, encoderCalls, err)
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

	// The product invalidation path accepts the replacement and clears stale disk previews.
	if _, err := (&ImageService{}).InvalidateRegisteredRenditionsContext(t.Context(), repo.Path); err != nil {
		t.Fatal(err)
	}
	req.Tier = 640
	result, err = s.lookupRendition(t.Context(), req, func(_ context.Context, src, dst string, _ int, _ bool) error {
		encoderCalls++
		data, err := os.ReadFile(src)
		if err != nil || string(data) != "edited" {
			t.Errorf("incorrect refreshed rendition input: %q / %v", data, err)
		}
		return os.WriteFile(dst, fixture, 0600)
	})
	if err != nil || result.Outcome != PreviewReady || result.Image == nil || encoderCalls != 3 || result.Revision != first.Revision {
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
	if err != nil || prefetched.Outcome != PreviewReady || prefetched.Image == nil || prefetched.OriginalIssue != "" {
		t.Fatalf("warm prefetch: %v / %v", prefetched.Outcome, err)
	}
	if err := os.Remove(cacheFile); err != nil {
		t.Fatal(err)
	}
	loaded, err := session.LookupLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || loaded.Outcome != PreviewReady || loaded.Image != prefetched.Image || loaded.OriginalIssue != LightboxOriginalDecode {
		t.Fatalf("foreground lookup decoded again rather than reusing prefetched pixels: %v / %v", loaded.Outcome, err)
	}
}

func TestRenditionInvalidationFencesInFlightPublication(t *testing.T) {
	repo, _, id, _, cacheFile := snapshotFixture(t)
	if err := os.Remove(cacheFile); err != nil {
		t.Fatal(err)
	}
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	fixture := previewFixture(t)
	req := PreviewRequest{ImageID: id, Tier: 640}
	result, err := session.lookupRendition(t.Context(), req, func(_ context.Context, _, dst string, _ int, _ bool) error {
		if _, err := (&ImageService{}).InvalidateRegisteredRenditionsContext(t.Context(), repo.Path); err != nil {
			t.Fatal(err)
		}
		return os.WriteFile(dst, fixture, 0600)
	})
	if result.Outcome != PreviewMiss || !errors.Is(err, errPreviewSnapshotStale) {
		t.Fatalf("invalidated rendition was returned: %+v / %v", result, err)
	}
	if _, err := os.Stat(cacheFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalidated rendition repopulated disk: %v", err)
	}
}

func TestRenditionCachePublishesAllWailsTiers(t *testing.T) {
	repo, _, id, token, _ := snapshotFixture(t)
	source := previewFixture(t)
	calls := 0
	encode := func(_ context.Context, _, dst string, _ int, _ bool) error {
		calls++
		return os.WriteFile(dst, source, 0600)
	}
	ctx := t.Context()
	for pass := 0; pass < 2; pass++ {
		s, err := OpenPreviewSession(repo.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []int{320, 640, 1280, 2048} {
			rel, err := previewCacheName(id, tier, token)
			if err != nil {
				t.Fatal(err)
			}
			result, err := s.lookupRendition(ctx, PreviewRequest{ImageID: id, Tier: tier}, encode)
			if err != nil || result.Outcome != PreviewReady || result.Image == nil {
				t.Fatalf("pass %d, tier %d: %v / %v", pass+1, tier, result.Outcome, err)
			}
			if cached, err := os.ReadFile(filepath.Join(repo.Path, rel)); err != nil || !bytes.Equal(cached, source) {
				t.Fatalf("tier %d missing at Wails cache path: %v", tier, err)
			}
		}
		<-s.Close()
		if calls != 3 { // The fixture seeded tier 640.
			t.Fatalf("pass %d: want only three cold encodes, got %d", pass+1, calls)
		}
	}
	if _, err := repo.DB.Exec("UPDATE images SET width = 2400, height = 1600 WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	for _, tier := range []int{320, 640, 1280, 2048} {
		processor := &previewTestProcessor{}
		response := httptest.NewRecorder()
		if tier == 320 {
			path, err := repo.GetFilePath(id)
			if err != nil {
				t.Fatal(err)
			}
			ServeThumbWithProcessor(response, httptest.NewRequest("GET", thumbURL(repo.Path, id, path), nil), processor)
		} else {
			ServePreviewWithProcessor(response, httptest.NewRequest("GET", previewTestURL(t, repo.Path, id, tier), nil), processor)
		}
		if response.Code != 200 || processor.calls != 0 || !bytes.Equal(response.Body.Bytes(), source) {
			t.Fatalf("Wails tier %d did not reuse native cache: status=%d encode calls=%d", tier, response.Code, processor.calls)
		}
	}
}

func TestRenditionCacheDoesNotWriteIntoRedirectedDirectory(t *testing.T) {
	repo, _, id, _, cacheFile := snapshotFixture(t)
	cache := filepath.Dir(cacheFile)
	if err := os.RemoveAll(cache); err != nil {
		t.Fatal(err)
	}
	redirect := filepath.Join(repo.Path, "not-the-cache")
	if err := os.Mkdir(redirect, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", filepath.Base(redirect)), cache); err != nil {
		t.Skipf("cannot create directory symlink: %v", err)
	}
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	source := previewFixture(t)
	r, err := session.lookupRendition(t.Context(), PreviewRequest{ImageID: id, Tier: 640}, func(_ context.Context, _, dst string, _ int, _ bool) error {
		return os.WriteFile(dst, source, 0600)
	})
	if err != nil || r.Outcome != PreviewReady || r.Image == nil {
		t.Fatalf("cache path prevented an in-memory preview: %v / %v", r.Outcome, err)
	}
	if entries, err := os.ReadDir(redirect); err != nil || len(entries) != 0 {
		t.Fatalf("redirected directory was written: %v, %v", entries, err)
	}
}

func TestRenditionStaysVisibleWhenCacheWriteIsBusy(t *testing.T) {
	repo, _, id, _, cacheFile := snapshotFixture(t)
	if err := os.Remove(cacheFile); err != nil {
		t.Fatal(err)
	}
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	source := previewFixture(t)
	locked := false
	defer func() {
		if locked {
			previewCacheFiles.RUnlock()
		}
	}()
	r, err := session.lookupRendition(t.Context(), PreviewRequest{ImageID: id, Tier: 640}, func(_ context.Context, _, dst string, _ int, _ bool) error {
		previewCacheFiles.RLock()
		locked = true
		return os.WriteFile(dst, source, 0600)
	})
	if err != nil || !locked || r.Outcome != PreviewReady || r.Image == nil {
		t.Fatalf("a busy cache write hid a decoded preview: %v / %v", r.Outcome, err)
	}
	if _, err := os.Stat(cacheFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cache written despite busy cache lock: %v", err)
	}
}

func TestRenditionDoesNotPublishIncompleteOptionalEncoding(t *testing.T) {
	repo, _, id, _, cacheFile := snapshotFixture(t)
	if err := os.Remove(cacheFile); err != nil {
		t.Fatal(err)
	}
	s, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-s.Close() }()
	result, err := s.lookupRenditionFor(t.Context(), PreviewRequest{ImageID: id, Tier: 640}, func(_ context.Context, _, dst string, _ int, _ bool) (image.Image, bool, error) {
		if err := os.WriteFile(dst, []byte("incomplete"), 0o600); err != nil {
			return nil, false, err
		}
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), false, nil
	}, nil, false, 0, nil)
	if err != nil || result.Outcome != PreviewReady || result.Image == nil {
		t.Fatalf("optional cache failure hid decoded pixels: %v / %v", result.Outcome, err)
	}
	if _, err := os.Stat(cacheFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("incomplete encoding reached the disk cache: %v", err)
	}
}
