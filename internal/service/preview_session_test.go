//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestPreviewSessionHitMissAndOwnership(t *testing.T) {
	repo, _, id, token, cache := snapshotFixture(t)
	s, err := openPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	img, outcome, err := s.lookup(context.Background(), id, 640, token)
	if err != nil || img == nil || outcome != previewReady {
		t.Fatalf("hit: %v", err)
	}
	if s.repo == repo {
		t.Fatal("session did not own its repository")
	}
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	if _, outcome, err := s.lookup(context.Background(), id, 640, token); outcome != previewMiss || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("miss: %v", err)
	}
	done := s.Close()
	<-done
	if s.closeErr != nil {
		t.Fatal(s.closeErr)
	}
	if err := s.repo.DB.Ping(); err == nil {
		t.Fatal("repository still open")
	}
	if _, err := s.root.sourceSnapshot(repo.Path + "/source.png"); err == nil {
		t.Fatal("root still open")
	}
	if done != s.Close() {
		t.Fatal("close not idempotent")
	}
	if _, outcome, err := s.lookup(context.Background(), id, 640, token); outcome != previewCanceled || !errors.Is(err, errPreviewSessionClosed) {
		t.Fatalf("closed: %v", err)
	}
}

func TestPreviewSessionAdmissionAndCloseDrain(t *testing.T) {
	repo, _, id, token, _ := snapshotFixture(t)
	s, err := openPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	s.slots = make(chan struct{}, 1)
	started, resume := make(chan struct{}), make(chan struct{})
	var once sync.Once
	s.root.afterOpen = func() { once.Do(func() { close(started); <-resume }) }
	result := make(chan error, 1)
	go func() { _, _, err := s.lookup(context.Background(), id, 640, token); result <- err }()
	<-started
	if _, outcome, err := s.lookup(context.Background(), id, 640, token); outcome != previewBusy || !errors.Is(err, errPreviewSessionBusy) {
		close(resume)
		t.Fatalf("admission: %v", err)
	}
	done := s.Close()
	select {
	case <-done:
		close(resume)
		t.Fatal("closed while work active")
	default:
	}
	if _, outcome, err := s.lookup(context.Background(), id, 640, token); outcome != previewCanceled || !errors.Is(err, errPreviewSessionClosed) {
		close(resume)
		t.Fatalf("closing: %v", err)
	}
	close(resume)
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("active cancellation: %v", err)
	}
	<-done
	if s.closeErr != nil {
		t.Fatal(s.closeErr)
	}
}

func TestPreviewSessionCacheReplacedDuringRead(t *testing.T) {
	repo, _, id, token, cache := snapshotFixture(t)
	s, err := openPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-s.Close() }()
	started, resume := make(chan struct{}), make(chan struct{})
	s.root.cacheReader = func(file *os.File) io.Reader {
		return &gatedPreviewReader{file: file, started: started, resume: resume}
	}
	result := make(chan error, 1)
	go func() { _, _, err := s.lookup(context.Background(), id, 640, token); result <- err }()
	<-started
	tmp := cache + ".replacement"
	if err := os.WriteFile(tmp, previewFixture(t), 0600); err != nil {
		close(resume)
		t.Fatal(err)
	}
	if err := os.Rename(tmp, cache); err != nil {
		close(resume)
		t.Fatal(err)
	}
	close(resume)
	if err := <-result; err == nil {
		t.Fatal("accepted replaced cache")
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

func TestPreviewSessionRepositoryIdentityAndCancellation(t *testing.T) {
	repoA, _, idA, tokenA, _ := snapshotFixture(t)
	repoB, _, idB, tokenB, _ := snapshotFixture(t)
	if idA != idB {
		t.Fatal("fixture IDs differ")
	}
	a, err := openPreviewSession(repoA.Path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := openPreviewSession(repoB.Path)
	if err != nil {
		<-a.Close()
		t.Fatal(err)
	}
	defer func() { <-a.Close(); <-b.Close() }()
	if _, outcome, err := b.lookup(context.Background(), idB, 640, tokenA); outcome != previewMiss || !errors.Is(err, errPreviewSnapshotStale) {
		t.Fatalf("foreign token: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, outcome, err := a.lookup(ctx, idA, 640, tokenA); outcome != previewCanceled || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	if _, outcome, err := a.lookup(context.Background(), idA, 640, tokenA); err != nil || outcome != previewReady {
		t.Fatalf("first repo: %v", err)
	}
	if _, outcome, err := b.lookup(context.Background(), idB, 640, tokenB); err != nil || outcome != previewReady {
		t.Fatalf("second repo: %v", err)
	}
}

func TestPreviewSessionGlobalAdmission(t *testing.T) {
	repoA, _, _, _, _ := snapshotFixture(t)
	repoB, _, _, _, _ := snapshotFixture(t)
	a, err := openPreviewSession(repoA.Path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := openPreviewSession(repoB.Path)
	if err != nil {
		<-a.Close()
		t.Fatal(err)
	}
	defer func() { <-a.Close(); <-b.Close() }()
	if err := a.admit(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer func() { <-previewSessionGlobalSlots; <-a.slots; a.work.Done() }()
	if err := b.admit(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer func() { <-previewSessionGlobalSlots; <-b.slots; b.work.Done() }()
	if err := a.admit(context.Background()); !errors.Is(err, errPreviewSessionBusy) {
		t.Fatalf("global admission: %v", err)
	}
}

func TestPreviewSessionCleanupFailureAndCancellation(t *testing.T) {
	repo, _, id, token, _ := snapshotFixture(t)
	s, err := openPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-s.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closeErr := fmt.Errorf("close failed: %w", os.ErrNotExist)
	s.afterSnapshotClose = func() error { cancel(); return closeErr }
	img, outcome, err := s.lookup(ctx, id, 640, token)
	if img != nil || outcome != previewFailed || !errors.Is(err, closeErr) || !errors.Is(err, context.Canceled) {
		t.Fatalf("cleanup/cancellation: image=%v outcome=%v error=%v", img != nil, outcome, err)
	}
}

func TestPreviewSessionRootMismatchFails(t *testing.T) {
	repo, _, id, token, _ := snapshotFixture(t)
	s, err := openPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-s.Close() }()
	s.root.path += "-different"
	img, outcome, err := s.lookup(context.Background(), id, 640, token)
	if img != nil || outcome != previewFailed || !errors.Is(err, errPreviewSnapshotInvalid) {
		t.Fatalf("mismatch: %v %v", outcome, err)
	}
}

func TestPreviewSessionInvalidArgumentsFail(t *testing.T) {
	repo, _, id, token, _ := snapshotFixture(t)
	s, err := openPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-s.Close() }()
	for _, tc := range []struct {
		id    int64
		tier  int
		token string
	}{
		{0, 640, token}, {id, 42, token}, {id, 640, ""},
	} {
		img, outcome, err := s.lookup(context.Background(), tc.id, tc.tier, tc.token)
		if img != nil || outcome != previewFailed || !errors.Is(err, errPreviewSnapshotInvalid) {
			t.Fatalf("invalid arguments: %v %v", outcome, err)
		}
	}
}

func TestPreviewSessionDisappearingSymlink(t *testing.T) {
	for _, closeFails := range []bool{false, true} {
		t.Run(fmt.Sprintf("close-fails-%v", closeFails), func(t *testing.T) {
			repo, _, id, token, cache := snapshotFixture(t)
			if err := os.Rename(cache, cache+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Base(cache)+".old", cache); err != nil {
				t.Fatal(err)
			}
			s, err := openPreviewSession(repo.Path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { <-s.Close() }()
			s.root.beforeReadlink = func() {
				if err := os.Remove(cache); err != nil {
					t.Error(err)
				}
			}
			closeErr := errors.New("close failure")
			if closeFails {
				s.root.closeSymlink = func(file *os.File) error { return errors.Join(file.Close(), closeErr) }
			}
			img, outcome, err := s.lookup(context.Background(), id, 640, token)
			want := previewMiss
			if closeFails {
				want = previewFailed
			}
			if img != nil || outcome != want || !errors.Is(err, os.ErrNotExist) || (closeFails && !errors.Is(err, closeErr)) {
				t.Fatalf("outcome=%v error=%v", outcome, err)
			}
		})
	}
}

func TestPreviewSessionAdmissionCancellationCause(t *testing.T) {
	repo, _, id, token, _ := snapshotFixture(t)
	s, err := openPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.slots <- struct{}{}
	s.slots <- struct{}{}
	s.afterAdmissionFailure = cancel
	img, outcome, err := s.lookup(ctx, id, 640, token)
	<-s.slots
	<-s.slots
	if img != nil || outcome != previewCanceled || !errors.Is(err, errPreviewSessionBusy) || !errors.Is(err, context.Canceled) {
		t.Fatalf("busy and cancel: %v %v", outcome, err)
	}
	s.afterAdmissionFailure = nil
	<-s.Close()
	img, outcome, err = s.lookup(context.Background(), id, 640, token)
	if img != nil || outcome != previewCanceled || !errors.Is(err, errPreviewSessionClosed) || !errors.Is(err, context.Canceled) {
		t.Fatalf("closed and cancel: %v %v", outcome, err)
	}
}
