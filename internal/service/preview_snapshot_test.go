//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"loom/internal/store"
)

func snapshotFixture(t *testing.T) (*store.Repo, *confinedPreview, int64, string, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "source.png")
	if err := os.WriteFile(path, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	if _, err := repo.RegisterImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("images: %v %v", images, err)
	}
	path = images[0].FilePath
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	source := previewSource{path: path, size: info.Size(), modTime: info.ModTime(), revision: images[0].SourceRevision}
	token := previewRevision(source.path, source.size, source.modTime, source.revision)
	cache := renditionCachePath(filepath.Join(repo.Path, ".loom", "thumbs"), images[0].ID, 640, source)
	if err := os.WriteFile(cache, previewFixture(t), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := openConfinedPreview(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return repo, root, images[0].ID, token, cache
}

func TestPreviewSnapshotLifecycle(t *testing.T) {
	repo, root, id, token, _ := snapshotFixture(t)
	s, err := takePreviewSnapshot(context.Background(), repo, root, id, 640, token)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.bytes) == 0 {
		t.Fatal("missing bytes")
	}
	if err := s.validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s.bytes != nil || s.file != nil {
		t.Fatal("resources retained")
	}
	if err := s.validate(context.Background()); err == nil {
		t.Fatal("validated closed snapshot")
	}
}

func TestPreviewSnapshotInvalidationAndReplacement(t *testing.T) {
	for _, action := range []string{"invalidate", "replace"} {
		t.Run(action, func(t *testing.T) {
			repo, root, id, token, cache := snapshotFixture(t)
			s, err := takePreviewSnapshot(context.Background(), repo, root, id, 640, token)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if action == "invalidate" {
				if _, err := (&ImageService{}).InvalidateRenditions(repo.Path); err != nil {
					t.Fatal(err)
				}
				if _, err := previewSnapshotSource(context.Background(), repo, root, id, 640, token); err != nil {
					t.Fatalf("source token changed during cache invalidation: %v", err)
				}
			} else {
				replacePreviewCache(t, cache)
			}
			if err := s.validate(context.Background()); err == nil {
				t.Fatal("accepted replaced cache")
			}
			if s.file != nil || s.bytes != nil {
				t.Fatal("failed validation retained resources")
			}
		})
	}
}

func TestPreviewSnapshotNoIntentionalWrites(t *testing.T) {
	repo, root, id, token, cache := snapshotFixture(t)
	var before, after int
	if err := repo.DB.QueryRow(`SELECT total_changes()`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(cache)
	if err != nil {
		t.Fatal(err)
	}
	s, err := takePreviewSnapshot(context.Background(), repo, root, id, 640, token)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := repo.DB.QueryRow(`SELECT total_changes()`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("lookup changed database rows")
	}
	current, err := os.ReadFile(cache)
	if err != nil || !bytes.Equal(contents, current) {
		t.Fatalf("cache changed: %v", err)
	}
}

func TestPreviewSnapshotRejectedInputsAndBusy(t *testing.T) {
	repo, root, id, token, _ := snapshotFixture(t)
	for _, candidate := range []string{"", "wrong"} {
		if s, err := takePreviewSnapshot(context.Background(), repo, root, id, 640, candidate); err == nil {
			s.Close()
			t.Fatal("accepted stale token")
		}
	}
	if s, err := takePreviewSnapshot(context.Background(), repo, root, id+1, 640, token); err == nil {
		s.Close()
		t.Fatal("accepted missing row")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := takePreviewSnapshot(ctx, repo, root, id, 640, token); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	unlock := store.LockRepoOperations(repo.Path)
	_, err := takePreviewSnapshot(context.Background(), repo, root, id, 640, token)
	unlock()
	if !errors.Is(err, errPreviewSnapshotBusy) {
		t.Fatalf("busy: %v", err)
	}
	if _, err := repo.DB.Exec(`UPDATE images SET trashed=1 WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if s, err := takePreviewSnapshot(context.Background(), repo, root, id, 640, token); err == nil {
		s.Close()
		t.Fatal("accepted trash")
	}
}

func TestPreviewSnapshotRevalidationFailures(t *testing.T) {
	for _, action := range []string{"trash", "revision", "source", "busy", "cancel", "remove"} {
		t.Run(action, func(t *testing.T) {
			repo, root, id, token, cache := snapshotFixture(t)
			s, err := takePreviewSnapshot(context.Background(), repo, root, id, 640, token)
			if err != nil {
				t.Fatal(err)
			}
			fd := s.file
			ctx := context.Background()
			var unlock func()
			switch action {
			case "trash":
				_, err = repo.DB.Exec(`UPDATE images SET trashed=1 WHERE id=?`, id)
			case "revision":
				_, err = repo.DB.Exec(`UPDATE images SET source_revision=source_revision+1 WHERE id=?`, id)
			case "source":
				err = os.WriteFile(filepath.Join(repo.Path, "source.png"), []byte("different size"), 0600)
			case "busy":
				unlock = store.LockRepoOperations(repo.Path)
			case "cancel":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "remove":
				err = os.Remove(cache)
			}
			if err != nil {
				if unlock != nil {
					unlock()
				}
				t.Fatal(err)
			}
			err = s.validate(ctx)
			if unlock != nil {
				unlock()
			}
			if err == nil {
				t.Fatal("accepted stale snapshot")
			}
			if action == "busy" && !errors.Is(err, errPreviewSnapshotBusy) {
				t.Fatalf("busy: %v", err)
			}
			if action == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel: %v", err)
			}
			if err := fd.Close(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("validation did not close the file: second close returned %v", err)
			}
			if s.bytes != nil {
				t.Fatal("bytes retained")
			}
		})
	}
}

func TestPreviewSnapshotSameStatUntilRescan(t *testing.T) {
	repo, root, id, token, _ := snapshotFixture(t)
	s, err := takePreviewSnapshot(context.Background(), repo, root, id, 640, token)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := filepath.Join(repo.Path, "source.png")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("change"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := s.validate(context.Background()); err != nil {
		t.Fatalf("same-stat limitation: %v", err)
	}
	if _, err := (&ImageService{}).RescanRepository(repo.Path); err != nil {
		t.Fatal(err)
	}
	if err := s.validate(context.Background()); err == nil {
		t.Fatal("rescan did not invalidate changed source")
	}
}

// Rename the live name aside before installing a same-stat replacement.
// Windows refuses some over-the-name renames while the original is open.
func replacePreviewCache(t *testing.T, cache string) {
	t.Helper()
	info, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}
	replacement := cache + ".replacement"
	if err := os.WriteFile(replacement, previewFixture(t), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(cache, cache+".pinned"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, cache); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Stat(cache); err != nil || got.Size() != info.Size() || !got.ModTime().Equal(info.ModTime()) {
		t.Fatalf("fixture replacement must preserve size and mtime: %v, %v", got, err)
	}
}

func TestPreviewSessionCacheReplacedDuringRead(t *testing.T) {
	repo, _, id, token, cache := snapshotFixture(t)
	s, err := openPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		select {
		case <-s.Close():
		case <-time.After(5 * time.Second):
			t.Error("preview session did not close")
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	s.root.cacheReader = func(file *os.File) io.Reader {
		return &gatedPreviewReader{file: file, started: started, resume: resume}
	}
	type result struct {
		outcome previewOutcome
		err     error
	}
	done := make(chan result, 1)
	go func() {
		_, outcome, err := s.lookup(ctx, id, 640, token)
		done <- result{outcome, err}
	}()
	select {
	case <-started:
	case got := <-done:
		t.Fatalf("lookup returned before reading the fixture: %+v", got)
	case <-ctx.Done():
		t.Fatal("lookup did not reach the cache reader")
	}
	replacePreviewCache(t, cache)
	release()
	select {
	case got := <-done:
		if got.outcome != previewMiss || !errors.Is(got.err, errPreviewSnapshotStale) {
			t.Fatalf("same-stat replacement did not return a stale miss: %+v", got)
		}
	case <-ctx.Done():
		t.Fatal("lookup did not finish after the cache reader was released")
	}
}

type gatedPreviewReader struct {
	file            *os.File
	started, resume chan struct{}
	gated           bool
}

func (r *gatedPreviewReader) Read(p []byte) (int, error) {
	if !r.gated {
		r.gated = true
		if len(p) > 8 {
			p = p[:8]
		}
		n, err := r.file.Read(p)
		close(r.started)
		<-r.resume
		return n, err
	}
	return r.file.Read(p)
}
