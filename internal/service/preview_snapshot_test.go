//go:build linux

package service

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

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
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	token := previewRevision(path, info.Size(), info.ModTime(), images[0].SourceRevision)
	cache := renditionCachePath(filepath.Join(dir, ".loom", "thumbs"), images[0].ID, 640, previewSource{path: path, size: info.Size(), modTime: info.ModTime(), revision: images[0].SourceRevision})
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
				tmp := cache + ".replacement"
				if err := os.WriteFile(tmp, previewFixture(t), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(tmp, cache); err != nil {
					t.Fatal(err)
				}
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
			if _, err := fd.Stat(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("file not closed: %v", err)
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
