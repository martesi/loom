package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"loom/internal/store"
)

func TestNativePreviewDiskBudgetKeeps9000OldEntries(t *testing.T) {
	session := previewDiskFixture(t, DefaultNativePreviewDiskBudgetBytes)
	root := session.repo.Path
	now := time.Now().Truncate(time.Second).Add(-90 * 24 * time.Hour)
	content, err := base64.StdEncoding.DecodeString(fixtureWebP)
	if err != nil {
		t.Fatal(err)
	}
	for id := int64(1); id <= 9000; id++ {
		putBudgetPreviewBytes(t, root, "thumbs", id, 320, content, now)
	}
	// Exercise the writer, including the previous first-write age sweep.
	encoded := filepath.Join(t.TempDir(), "encoded.webp")
	if err := os.WriteFile(encoded, content, 0o600); err != nil {
		t.Fatal(err)
	}
	const token = "0123456789abcdef"
	for id := int64(9001); id <= 9002; id++ {
		req := PreviewRequest{ImageID: id, Tier: 320}
		session.persistNativeRendition(t.Context(), req, token, encoded)
	}
	disk := filepath.Join(systemBudgetTestCache(t, root), "thumbs")
	entries, err := os.ReadDir(disk)
	if err != nil || len(entries) != 9002 {
		t.Fatalf("under-budget valid cache changed: %d entries / %v", len(entries), err)
	}
	old := filepath.Join(disk, "1-320-"+token+".webp")
	fi, err := os.Stat(old)
	if err != nil || !fi.ModTime().Equal(now) {
		t.Fatalf("old preview time changed: %v / %v", fi, err)
	}
	if cached, err := os.ReadFile(old); err != nil || !bytes.Equal(cached, content) {
		t.Fatalf("old preview contents changed: %v", err)
	}
	previewCacheFiles.Lock()
	total, writes := nativePreviewDiskUsage.bytes, nativePreviewDiskUsage.writes
	previewCacheFiles.Unlock()
	if total != int64(9002*len(content)) || writes < 3 {
		t.Fatalf("unexpected cache accounting (second write should not rescan): bytes=%d writes=%d", total, writes)
	}
}

func TestNativePreviewDiskBudgetEvictsHigherTierThenOldest(t *testing.T) {
	session := previewDiskFixture(t, 18)
	root := session.repo.Path
	now := time.Now()
	baseline := putBudgetPreview(t, root, "thumbs", 1, 320, 6, now.Add(-48*time.Hour))
	oldPromotion := putBudgetPreview(t, root, "thumbs", 2, 640, 6, now.Add(-12*time.Hour))
	newPromotion := putBudgetPreview(t, root, "previews", 3, 640, 6, now)
	highPromotion := putBudgetPreview(t, root, "previews", 4, 2048, 6, now.Add(time.Hour))
	highOlder := putBudgetPreview(t, root, "thumbs", 5, 2048, 6, now)
	other := previewDiskFixtureRoot(t)
	otherPreview := putBudgetPreview(t, other, "thumbs", 6, 2048, 40, now)
	original := filepath.Join(root, "outside-cache.webp")
	for _, untouched := range []string{original, filepath.Join(systemBudgetTestCache(t, root), "thumbs", "user-owned.webp"), filepath.Join(systemBudgetTestCache(t, root), "previews", "5-2048-0123456789abcdef.avif")} {
		if err := os.WriteFile(untouched, []byte("owner bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	linkName := filepath.Join(systemBudgetTestCache(t, root), "thumbs", "20-2048-0123456789abcdef.webp")
	hardLink := os.Link(original, linkName)
	symName := filepath.Join(systemBudgetTestCache(t, root), "previews", "21-2048-0123456789abcdef.webp")
	symLink := os.Symlink(original, symName)
	if err := PruneNativePreviewDiskCache(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{highOlder, highPromotion} {
		expectAbsentImport(t, gone)
	}
	for _, keep := range []string{baseline, oldPromotion, newPromotion, otherPreview} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("retained preview missing: %v", err)
		}
	}
	SetNativePreviewDiskBudgetBytes(12)
	if err := PruneNativePreviewDiskCache(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	expectAbsentImport(t, oldPromotion)
	expectImportBytes(t, original, "owner bytes")
	expectImportBytes(t, filepath.Join(systemBudgetTestCache(t, root), "thumbs", "user-owned.webp"), "owner bytes")
	expectImportBytes(t, filepath.Join(systemBudgetTestCache(t, root), "previews", "5-2048-0123456789abcdef.avif"), "owner bytes")
	if hardLink == nil {
		expectImportBytes(t, linkName, "owner bytes")
	}
	if symLink == nil {
		target, err := os.Readlink(symName)
		if err != nil || target != original {
			t.Fatalf("unowned symlink changed: %q / %v", target, err)
		}
	}
}

func TestNativePreviewDiskBudgetBoundsNewWrites(t *testing.T) {
	session := previewDiskFixture(t, 10)
	root := session.repo.Path
	now := time.Now()
	baseline := putBudgetPreview(t, root, "thumbs", 1, 320, 8, now)
	previous := putBudgetPreview(t, root, "thumbs", 2, 2048, 2, now)
	const token = "0123456789abcdef"
	previewPath := func(id int64, tier int) string {
		path, err := previewCacheName(id, tier, token)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Join(systemBudgetTestCache(t, root), "thumbs", filepath.Base(path))
	}
	encoded := filepath.Join(t.TempDir(), "encoded.webp")
	if err := os.WriteFile(encoded, []byte("four"), 0o600); err != nil {
		t.Fatal(err)
	}
	add := func(id int64, tier int) {
		session.persistNativeRendition(t.Context(), PreviewRequest{ImageID: id, Tier: tier}, token, encoded)
	}
	add(3, 2048)
	expectAbsentImport(t, previewPath(3, 2048))
	if _, err := os.Stat(previous); err != nil {
		t.Fatalf("discarded high-tier admission needlessly evicted an older entry: %v", err)
	}
	add(4, 320)
	expectImportBytes(t, previewPath(4, 320), "four")
	expectAbsentImport(t, baseline)
	expectAbsentImport(t, previous)
	for i := int64(5); i < 18; i++ {
		add(i, 320)
	}
	disk := filepath.Join(systemBudgetTestCache(t, root), "thumbs")
	entries, err := os.ReadDir(disk)
	if err != nil || len(entries) != 2 {
		t.Fatalf("disk grew beyond budget or leaked temp files: %d / %v", len(entries), err)
	}
	expectImportBytes(t, previewPath(16, 320), "four")
	expectImportBytes(t, previewPath(17, 320), "four")
}

func TestNativePreviewDiskBudgetReusesRecentOverflowProof(t *testing.T) {
	session := previewDiskFixture(t, 10)
	root := session.repo.Path
	now := time.Now()
	base := putBudgetPreview(t, root, "thumbs", 1, 320, 8, now)
	oldPromotion := putBudgetPreview(t, root, "thumbs", 2, 1280, 2, now)
	encoded := filepath.Join(t.TempDir(), "encoded.webp")
	setSize := func(bytes int) {
		t.Helper()
		if err := os.WriteFile(encoded, make([]byte, bytes), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id int64, tier int) string {
		t.Helper()
		const token = "0123456789abcdef"
		session.persistNativeRendition(t.Context(), PreviewRequest{ImageID: id, Tier: tier}, token, encoded)
		name, err := previewCacheName(id, tier, token)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Join(systemBudgetTestCache(t, root), "thumbs", filepath.Base(name))
	}
	expires := func() time.Time {
		previewCacheFiles.Lock()
		defer previewCacheFiles.Unlock()
		return nativePreviewDiskUsage.admissionUntil
	}

	setSize(4)
	expectAbsentImport(t, add(3, 2048))
	first := expires()
	if first.IsZero() {
		t.Fatal("first miss did not inventory disk")
	}
	setSize(3)
	expectAbsentImport(t, add(4, 1280))
	if !expires().Equal(first) {
		t.Fatal("second tier and size rescanned unchanged disk")
	}
	previewCacheFiles.Lock()
	nativePreviewDiskUsage.admissionUntil = time.Time{}
	previewCacheFiles.Unlock()
	expectAbsentImport(t, add(5, 1280))
	if expires().IsZero() || expires().Equal(first) {
		t.Fatal("expired proof was reused")
	}
	setSize(2)
	expectImportBytes(t, add(6, 1280), "\x00\x00")
	expectAbsentImport(t, oldPromotion)

	setSize(4)
	expectAbsentImport(t, add(7, 2048))
	SetNativePreviewDiskBudgetBytes(14)
	expectImportBytes(t, add(8, 2048), "\x00\x00\x00\x00")
	setSize(8)
	expectAbsentImport(t, add(9, 2048))
	if err := os.Remove(base); err != nil {
		t.Fatal(err)
	}
	changed := now.Add(time.Minute).Truncate(time.Second)
	if err := os.Chtimes(filepath.Dir(base), changed, changed); err != nil {
		t.Fatal(err)
	}
	expectImportBytes(t, add(10, 2048), "\x00\x00\x00\x00\x00\x00\x00\x00")
}

func TestNativePreviewDiskBudgetRejectsRedirectAndCancellation(t *testing.T) {
	root := previewDiskFixtureRoot(t)
	other := previewDiskFixtureRoot(t)
	protected := putBudgetPreview(t, other, "thumbs", 1, 640, 5, time.Now())
	rootCache := systemBudgetTestCache(t, root)
	if err := os.MkdirAll(rootCache, 0o700); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(rootCache, "previews")
	if err := os.Symlink(filepath.Join(systemBudgetTestCache(t, other), "thumbs"), linkPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := PruneNativePreviewDiskCache(t.Context(), root); err == nil {
		t.Fatal("accepted redirected preview directory")
	}
	if _, err := os.Stat(protected); err != nil {
		t.Fatalf("touched another repository: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := PruneNativePreviewDiskCache(ctx, root); err != context.Canceled {
		t.Fatalf("canceled prune: %v", err)
	}
}

func previewDiskFixtureRoot(t *testing.T) string {
	t.Helper()
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return repo.Path
}

func previewDiskFixture(t *testing.T, budget int64) *previewSession {
	t.Helper()
	previous := NativePreviewDiskBudgetBytes()
	SetNativePreviewDiskBudgetBytes(budget)
	t.Cleanup(func() { SetNativePreviewDiskBudgetBytes(previous) })
	session, err := openPreviewSession(previewDiskFixtureRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { <-session.Close() })
	return session
}

func putBudgetPreview(t *testing.T, root, folder string, id int64, tier, size int, mtime time.Time) string {
	t.Helper()
	return putBudgetPreviewBytes(t, root, folder, id, tier, make([]byte, size), mtime)
}

func putBudgetPreviewBytes(t *testing.T, root, folder string, id int64, tier int, content []byte, mtime time.Time) string {
	t.Helper()
	dir := filepath.Join(systemBudgetTestCache(t, root), folder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-%d-0123456789abcdef.webp", id, tier))
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	return path
}

func systemBudgetTestCache(t *testing.T, repo string) string {
	t.Helper()
	path, err := SystemPreviewCachePath(repo)
	if err != nil {
		t.Fatal(err)
	}
	return path
}
