//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestPublicPreviewHitMissAndIdentity(t *testing.T) {
	repo, _, id, _, cache := snapshotFixture(t)
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	request := PreviewRequest{ImageID: id, Tier: 640, RequestID: 123, Version: 7, IsVideo: true}
	result, err := session.Lookup(context.Background(), request)
	if err != nil || result.Outcome != PreviewReady || result.Image == nil || result.ImageID != request.ImageID || result.Tier != request.Tier || result.IsVideo != request.IsVideo || result.RequestID != request.RequestID || result.Version != request.Version || result.Revision == "" {
		t.Fatalf("hit: %+v %v", result, err)
	}
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	result, err = session.Lookup(context.Background(), request)
	if result.Outcome != PreviewMiss || result.Image != nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("miss: %+v %v", result, err)
	}
}

func TestPublicPreviewNoIntentionalWritesAndFailure(t *testing.T) {
	repo, _, id, _, cache := snapshotFixture(t)
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	var before, after int
	if err := session.inner.repo.DB.QueryRow(`SELECT total_changes()`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	cacheBytes, err := os.ReadFile(cache)
	if err != nil {
		t.Fatal(err)
	}
	result, err := session.Lookup(context.Background(), PreviewRequest{ImageID: id, Tier: 640})
	if err != nil || result.Outcome != PreviewReady || result.CleanupFailed {
		t.Fatalf("lookup: %v %v", result.Outcome, err)
	}
	if err := session.inner.repo.DB.QueryRow(`SELECT total_changes()`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(cache)
	if err != nil || before != after || !bytes.Equal(cacheBytes, current) {
		t.Fatalf("lookup mutated data: %v", err)
	}
	closeErr := errors.New("cleanup failure")
	session.inner.afterSnapshotClose = func() error { return errors.Join(os.ErrNotExist, closeErr) }
	result, err = session.Lookup(context.Background(), PreviewRequest{ImageID: id, Tier: 640})
	if result.Outcome != PreviewFailed || !result.CleanupFailed || result.Image != nil || !errors.Is(err, closeErr) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("critical error: %v %v", result.Outcome, err)
	}
}

func TestPublicPreviewCloseHookIsPerSession(t *testing.T) {
	repo, _, _, _, _ := snapshotFixture(t)
	hookErr := errors.New("injected per-session close failure")
	withHook, err := OpenPreviewSessionWithHooks(repo.Path, PreviewSessionHooks{
		AfterClose: func() error { return hookErr },
	})
	if err != nil {
		t.Fatal(err)
	}
	withoutHook, err := OpenPreviewSession(repo.Path)
	if err != nil {
		_ = withHook.CloseError()
		t.Fatal(err)
	}
	if err := withHook.CloseError(); !errors.Is(err, hookErr) {
		t.Fatalf("hooked session close error = %v, want injected close failure", err)
	}
	if err := withoutHook.CloseError(); err != nil {
		t.Fatalf("unhooked session inherited another instance's close failure: %v", err)
	}
}

func TestPublicPreviewRescanChangesRevision(t *testing.T) {
	repo, _, id, _, _ := snapshotFixture(t)
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	request := PreviewRequest{ImageID: id, Tier: 640}
	before, err := session.Lookup(context.Background(), request)
	if err != nil || before.Outcome != PreviewReady {
		t.Fatalf("before: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo.Path, "source.png"), []byte("changed source"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&ImageService{}).RescanRepository(repo.Path); err != nil {
		t.Fatal(err)
	}
	after, err := session.Lookup(context.Background(), request)
	if after.Outcome != PreviewMiss || after.Image != nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("after rescan: %v %v", after.Outcome, err)
	}
	row, err := repo.GetImageByID(id)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(row.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	token := previewRevision(row.FilePath, info.Size(), info.ModTime(), row.SourceRevision)
	cache := renditionCachePath(filepath.Join(repo.Path, ".loom", "thumbs"), id, 640, previewSource{path: row.FilePath, size: info.Size(), modTime: info.ModTime(), revision: row.SourceRevision})
	if err := os.WriteFile(cache, previewFixture(t), 0600); err != nil {
		t.Fatal(err)
	}
	after, err = session.Lookup(context.Background(), request)
	if err != nil || after.Outcome != PreviewReady || after.Revision != token || after.Revision == before.Revision {
		t.Fatalf("new revision: %v %v", after.Outcome, err)
	}
}

func TestPublicPreviewRevisionRechecked(t *testing.T) {
	repo, _, id, _, _ := snapshotFixture(t)
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	session.inner.afterRevision = func() {
		_, err = repo.DB.Exec(`UPDATE images SET source_revision = source_revision + 1 WHERE id = ?`, id)
	}
	result, lookupErr := session.Lookup(context.Background(), PreviewRequest{ImageID: id, Tier: 640})
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != PreviewMiss || result.Image != nil || !errors.Is(lookupErr, errPreviewSnapshotStale) {
		t.Fatalf("stale: %+v %v", result, lookupErr)
	}
}

func TestPublicPreviewCancellationAndClose(t *testing.T) {
	repo, _, id, _, _ := snapshotFixture(t)
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := session.Lookup(ctx, PreviewRequest{ImageID: id, Tier: 640})
	if result.Outcome != PreviewCanceled || result.Image != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %+v %v", result, err)
	}
	done := session.Close()
	<-done
	if done != session.Close() {
		t.Fatal("close not idempotent")
	}
	result, err = session.Lookup(context.Background(), PreviewRequest{ImageID: id, Tier: 640})
	if result.Outcome != PreviewCanceled || result.Image != nil || !errors.Is(err, errPreviewSessionClosed) {
		t.Fatalf("closed: %+v %v", result, err)
	}
}

func TestPublicPreviewBusyAndCloseDrain(t *testing.T) {
	repo, _, id, _, _ := snapshotFixture(t)
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	session.inner.slots = make(chan struct{}, 1)
	started, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer func() {
		release()
		select {
		case <-session.Close():
		case <-time.After(5 * time.Second):
			t.Error("preview session did not close")
		}
	}()
	var once sync.Once
	session.inner.root.afterOpen = func() { once.Do(func() { close(started); <-resume }) }
	type lookupResult struct {
		result PreviewResult
		err    error
	}
	done := make(chan lookupResult, 1)
	go func() {
		result, err := session.Lookup(context.Background(), PreviewRequest{ImageID: id, Tier: 640})
		done <- lookupResult{result, err}
	}()
	select {
	case <-started:
	case result := <-done:
		t.Fatalf("lookup returned before opening the fixture: %+v", result)
	case <-time.After(5 * time.Second):
		t.Fatal("lookup did not open the fixture")
	}
	busy, err := session.Lookup(context.Background(), PreviewRequest{ImageID: id, Tier: 640, RequestID: 4, Version: 9})
	if busy.Outcome != PreviewBusy || busy.Image != nil || busy.RequestID != 4 || busy.Version != 9 || !errors.Is(err, errPreviewSessionBusy) {
		t.Fatalf("busy: %+v %v", busy, err)
	}
	closed := session.Close()
	select {
	case <-closed:
		t.Fatal("close returned before work drained")
	default:
	}
	release()
	result := <-done
	if result.result.Outcome != PreviewCanceled || result.result.Image != nil || !errors.Is(result.err, context.Canceled) {
		t.Fatalf("draining work: %+v %v", result.result, result.err)
	}
	<-closed
	if err := session.CloseError(); err != nil {
		t.Fatal(err)
	}
}

func TestPublicPreviewInvalidArgumentsFail(t *testing.T) {
	repo, _, id, _, _ := snapshotFixture(t)
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-session.Close() }()
	if (PreviewResult{}).Outcome != PreviewFailed {
		t.Fatal("zero result must fail closed")
	}
	for _, request := range []PreviewRequest{{ImageID: 0, Tier: 640}, {ImageID: id, Tier: 42}} {
		result, err := session.Lookup(context.Background(), request)
		if result.Outcome != PreviewFailed || result.Image != nil || !errors.Is(err, errPreviewSnapshotInvalid) {
			t.Fatalf("invalid: %+v %v", result, err)
		}
	}
}
