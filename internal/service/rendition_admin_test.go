package service

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"loom/internal/store"
)

func TestInvalidateRenditionsRefreshesSourcesAndRemovesCaches(t *testing.T) {
	repoPath := t.TempDir()
	source := filepath.Join(repoPath, "source.png")
	if err := os.WriteFile(source, []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil {
		t.Fatal(err)
	}
	_ = repo.Close()
	oldStat, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("replce"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(source, oldStat.ModTime(), oldStat.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got := persistedImageRevision(repoPath, images[0].ID); got != images[0].SourceRevision {
		t.Fatalf("cached revision = %d, want %d", got, images[0].SourceRevision)
	}
	repo, err = store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`UPDATE images SET source_revision = source_revision + 1 WHERE id = ?`, images[0].ID); err != nil {
		t.Fatal(err)
	}
	_ = repo.Close()
	cacheDir := filepath.Join(repoPath, ".loom", "thumbs")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"1-320-rev.webp", "1.avif"} {
		if err := os.WriteFile(filepath.Join(cacheDir, name), []byte("cache"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	count, err := (&ImageService{}).InvalidateRenditions(repoPath)
	if err != nil || count != 2 {
		t.Fatalf("invalidated = %d, err=%v", count, err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("source removed: %v", err)
	}
	if _, err := os.Stat(cacheDir); err != nil {
		t.Fatalf("cache directory removed: %v", err)
	}
	if len(images) != 1 {
		t.Fatalf("registered images = %d", len(images))
	}
	if got := persistedImageRevision(repoPath, images[0].ID); got != images[0].SourceRevision+1 {
		t.Fatalf("revision metadata remained stale after invalidation: %d", got)
	}
	repo, err = store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	var refreshedFingerprint string
	if err := repo.DB.QueryRow(`SELECT source_fingerprint FROM images WHERE id = ?`, images[0].ID).Scan(&refreshedFingerprint); err != nil {
		t.Fatal(err)
	}
	_ = repo.Close()
	if refreshedFingerprint == images[0].SourceFingerprint {
		t.Fatal("invalidation did not refresh the same-stat source fingerprint")
	}
}

func TestRevisionLookupCannotRepopulateAfterInvalidationClear(t *testing.T) {
	repoPath := t.TempDir()
	key := repoPath + "\x00" + "91"
	clearRenditionMetadata(repoPath)
	lookupStarted := make(chan struct{})
	allowLookup := make(chan struct{})
	lookupDone := make(chan int64, 1)
	go func() {
		lookupDone <- cachedImageRevision(key, func() (int64, error) {
			close(lookupStarted)
			<-allowLookup
			return 1, nil
		})
	}()
	<-lookupStarted
	writerStarted := make(chan struct{})
	writerDone := make(chan struct{})
	go func() {
		close(writerStarted)
		unlock := lockRenditionRepository(repoPath)
		clearRenditionMetadataLocked(repoPath)
		unlock()
		close(writerDone)
	}()
	<-writerStarted
	// The lookup holds a read lock. TryRLock succeeds while it is the only
	// holder, but returns false once the clearing writer is queued. Do not
	// release the lookup until that state proves the writer has reached Lock.
	deadline := time.Now().Add(2 * time.Second)
	for renditionRepositoryState.TryRLock() {
		renditionRepositoryState.RUnlock()
		if time.Now().After(deadline) {
			t.Fatal("metadata-clearing writer never queued behind the lookup")
		}
		runtime.Gosched()
	}
	close(allowLookup)
	if got := <-lookupDone; got != 1 {
		t.Fatalf("first revision = %d, want 1", got)
	}
	<-writerDone
	if got := cachedImageRevision(key, func() (int64, error) { return 2, nil }); got != 2 {
		t.Fatalf("revision after clear = %d, want fresh value 2", got)
	}
}

func TestRescanRepositoryRefreshesSizeWithoutEncoding(t *testing.T) {
	repoPath := t.TempDir()
	service := &ImageService{Media: &recordingMediaProcessor{}}
	if count, err := service.RescanRepository(repoPath); err != nil || count != 0 {
		t.Fatalf("empty scan = %d, %v", count, err)
	}
	path := filepath.Join(repoPath, "new.png")
	if err := os.WriteFile(path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	if count, err := service.RescanRepository(repoPath); err != nil || count != 1 {
		t.Fatalf("new scan = %d, %v", count, err)
	}
	if err := os.WriteFile(path, []byte("different size"), 0o600); err != nil {
		t.Fatal(err)
	}
	if count, err := service.RescanRepository(repoPath); err != nil || count != 1 {
		t.Fatalf("changed scan = %d, %v", count, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	changedTime := info.ModTime().Add(time.Second)
	if err := os.Chtimes(path, changedTime, changedTime); err != nil {
		t.Fatal(err)
	}
	if count, err := service.RescanRepository(repoPath); err != nil || count != 1 {
		t.Fatalf("mtime scan = %d, %v", count, err)
	}
	if service.Media.(*recordingMediaProcessor).thumbnailCalls != 0 {
		t.Fatal("rescan encoded a rendition")
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	image, err := repo.GetImageByID(1)
	_ = repo.Close()
	if err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if image.FileSize != info.Size() {
		t.Fatalf("stored size = %d, source = %d", image.FileSize, info.Size())
	}
}

func TestInvalidateRenditionsRejectsRedirectedCacheDirectory(t *testing.T) {
	path := t.TempDir()
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	protected := filepath.Join(outside, "source.webp")
	if err := os.WriteFile(protected, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(path, ".loom", "thumbs")
	if err := os.Remove(cache); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, cache); err != nil {
		t.Skipf("cannot create a directory symlink: %v", err)
	}
	if _, err := (&ImageService{}).InvalidateRenditions(path); err == nil {
		t.Fatal("redirected cache was accepted")
	}
	if got, err := os.ReadFile(protected); err != nil || string(got) != "original" {
		t.Fatalf("redirected invalidation changed a source: %q, %v", got, err)
	}
}

func TestInvalidateRegisteredRenditionsSkipsUnavailableSources(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("native rendition opening is unavailable on this platform")
	}
	path := t.TempDir()
	changed := filepath.Join(path, "changed.png")
	missing := filepath.Join(path, "missing.png")
	redirected := filepath.Join(path, "redirected.png")
	for _, name := range []string{changed, missing, redirected} {
		if err := os.WriteFile(name, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if n, err := repo.ScanAndRegisterImages(t.Context()); err != nil || n != 3 {
		t.Fatalf("register original inputs: %d, %v", n, err)
	}
	snapshot := func() map[string]store.Image {
		t.Helper()
		rows, err := repo.ListImages()
		if err != nil {
			t.Fatal(err)
		}
		result := make(map[string]store.Image, len(rows))
		for _, row := range rows {
			result[filepath.Base(row.FilePath)] = row
		}
		return result
	}
	before := snapshot()
	info, err := os.Stat(changed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(changed, []byte("replaced"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(changed, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{missing, redirected} {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outside, []byte("external"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, redirected); err != nil {
		t.Skipf("cannot create test source symlink: %v", err)
	}
	// A full media walk tries to stat this unregistered alias and fails.
	if err := os.Symlink("loop.png", filepath.Join(path, "loop.png")); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(path, ".loom", "thumbs", "corrupt.webp")
	if err := os.WriteFile(cache, []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := (&ImageService{}).InvalidateRegisteredRenditionsContext(t.Context(), path); err != nil || n != 1 {
		t.Fatalf("clear generated cache: %d, %v", n, err)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("generated preview was not removed: %v", err)
	}
	after := snapshot()
	if len(after) != len(before) {
		t.Fatalf("registered count changed: %d", len(after))
	}
	for _, name := range []string{"missing.png", "redirected.png"} {
		if after[name].SourceFingerprint != before[name].SourceFingerprint {
			t.Fatalf("invalidation refreshed unavailable source %q", name)
		}
	}
	want, _, err := store.FingerprintFile(t.Context(), changed)
	if err != nil || after["changed.png"].SourceFingerprint != want ||
		after["changed.png"].SourceRevision != before["changed.png"].SourceRevision {
		t.Fatalf("registered source baseline did not refresh without changing the revision: %v", err)
	}

	// A redirected cache must be rejected before fingerprints change.
	cacheDir := filepath.Dir(cache)
	if err := os.Remove(cacheDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), cacheDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(changed, []byte("modified"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&ImageService{}).InvalidateRegisteredRenditionsContext(t.Context(), path); err == nil {
		t.Fatal("native invalidation accepted a redirected cache")
	}
	if got := snapshot()["changed.png"].SourceFingerprint; got != want {
		t.Fatal("redirected invalidation updated the registered fingerprint")
	}
}
