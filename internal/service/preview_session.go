package service

import (
	"context"
	"database/sql"
	"errors"
	"image"
	"path/filepath"
	"sync"

	"loom/internal/store"
)

var (
	errPreviewSessionClosed   = errors.New("preview session closed")
	errPreviewSessionBusy     = errors.New("preview session busy")
	errPreviewSessionMiss     = errors.New("preview unavailable")
	previewSessionGlobalSlots = make(chan struct{}, 2)
)

// The selected repository and its database are trusted during opening.
// Bootstrap may create directories, run migrations and perform SQLite WAL
// bookkeeping. Root confinement does not establish adversarial DB identity.
// Returned images belong to the caller; retaining them is not budgeted here.
type previewSession struct {
	repo                  *store.Repo
	root                  *confinedPreview
	slots                 chan struct{}
	ctx                   context.Context
	cancel                context.CancelFunc
	mu                    sync.Mutex
	closing               bool
	work                  sync.WaitGroup
	renditions            decodedRenditions
	lightboxOriginals     lightboxOriginalCache
	writtenPreviews       uint64 // guarded by previewCacheFiles
	done                  chan struct{}
	closeErr              error
	afterClose            func() error
	afterSnapshotClose    func() error
	afterAdmissionFailure func()
	afterRevision         func()
}

func openPreviewSession(selectedPath string) (*previewSession, error) {
	if selectedPath == "" {
		return nil, errPreviewSessionMiss
	}
	absolute, err := filepath.Abs(selectedPath)
	if err != nil {
		return nil, err
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, err
	}
	if !store.IsRepo(canonical) {
		return nil, errPreviewSessionMiss
	}
	root, err := openConfinedPreview(canonical)
	if err != nil {
		return nil, err
	}
	repo, err := store.Bootstrap(canonical)
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	if repo.Path != root.path {
		return nil, errors.Join(errPreviewSnapshotInvalid, repo.Close(), root.Close())
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &previewSession{repo: repo, root: root, slots: make(chan struct{}, 2), ctx: ctx, cancel: cancel, done: make(chan struct{})}, nil
}

// Close signals cancellation immediately and returns a completion channel.
// Closing waits for accepted work; IO, SQLite and decoding have no hard deadline.
func (s *previewSession) Close() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closing {
		s.closing = true
		s.cancel()
		s.lightboxOriginals.clear()
		go func() {
			s.work.Wait()
			s.renditions = decodedRenditions{}
			s.closeErr = errors.Join(s.repo.Close(), s.root.Close())
			if s.afterClose != nil {
				s.closeErr = errors.Join(s.closeErr, s.afterClose())
			}
			close(s.done)
		}()
	}
	return s.done
}

func (s *previewSession) admit(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return errPreviewSessionClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return errPreviewSessionBusy
	}
	select {
	case previewSessionGlobalSlots <- struct{}{}:
	default:
		<-s.slots
		return errPreviewSessionBusy
	}
	s.work.Add(1)
	return nil
}

func (s *previewSession) lookup(ctx context.Context, id int64, tier int, token string) (img image.Image, outcome previewOutcome, err error) {
	img, _, outcome, _, err = s.lookupRevision(ctx, id, tier, token, false)
	return img, outcome, err
}

func (s *previewSession) lookupRevision(ctx context.Context, id int64, tier int, token string, resolve bool) (img image.Image, revision string, outcome previewOutcome, cleanupFailed bool, err error) {
	if err := s.admit(ctx); err != nil {
		if s.afterAdmissionFailure != nil {
			s.afterAdmissionFailure()
		}
		status := previewFailed
		if err == errPreviewSessionBusy {
			status = previewBusy
		}
		cancelErr := errors.Join(ctx.Err(), s.ctx.Err())
		if cancelErr != nil {
			if status == previewBusy || err == errPreviewSessionClosed || err == context.Canceled || err == context.DeadlineExceeded {
				status = previewCanceled
			}
			err = errors.Join(err, cancelErr)
		}
		return nil, "", status, false, err
	}
	defer func() { <-previewSessionGlobalSlots; <-s.slots; s.work.Done() }()
	return s.lookupRevisionAdmitted(ctx, id, tier, token, resolve)
}

func (s *previewSession) lookupRevisionAdmitted(ctx context.Context, id int64, tier int, token string, resolve bool) (img image.Image, revision string, outcome previewOutcome, cleanupFailed bool, err error) {
	var cleanupErr error
	defer func() {
		cleanupFailed = cleanupErr != nil
		cancelErr := ctx.Err()
		if cancelErr == nil {
			cancelErr = s.ctx.Err()
		}
		outcome, err = finishPreviewOutcome(outcome, err, cleanupErr, cancelErr)
		if outcome != previewReady {
			img = nil
			revision = ""
		}
	}()
	workCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer func() { stop(); cancel() }()
	if err := s.ctx.Err(); err != nil {
		return nil, "", previewCanceled, false, err
	}
	if resolve {
		token, err = currentPreviewRevision(workCtx, s.repo, s.root, id, tier)
		if err != nil {
			return nil, "", snapshotOperationOutcome(err), false, err
		}
		if s.afterRevision != nil {
			s.afterRevision()
		}
	}
	snapshot, err := takePreviewSnapshot(workCtx, s.repo, s.root, id, tier, token)
	if err != nil {
		return nil, "", snapshotOperationOutcome(err), false, err
	}
	defer func() {
		cleanupErr = snapshot.Close()
		if s.afterSnapshotClose != nil {
			cleanupErr = errors.Join(cleanupErr, s.afterSnapshotClose())
		}
	}()
	img, err = decodePreviewWebP(workCtx, snapshot.bytes)
	if err != nil {
		if err == context.Canceled || err == context.DeadlineExceeded {
			return nil, "", previewCanceled, false, err
		}
		return nil, "", previewFailed, false, err
	}
	if err := snapshot.validate(workCtx); err != nil {
		return nil, "", snapshotOperationOutcome(err), false, err
	}
	if err := workCtx.Err(); err != nil {
		return nil, "", previewCanceled, false, err
	}
	if err := s.ctx.Err(); err != nil {
		return nil, "", previewCanceled, false, err
	}
	return img, token, previewReady, false, nil
}

// Only exact, documented operation errors are expected. Joined errors and
// arbitrary wrappers fail closed because they may include cleanup failures.
func snapshotOperationOutcome(err error) previewOutcome {
	switch err {
	case errPreviewSnapshotBusy:
		return previewBusy
	case errPreviewSnapshotStale, sql.ErrNoRows:
		return previewMiss
	case context.Canceled, context.DeadlineExceeded:
		return previewCanceled
	}
	if _, ok := err.(*previewMissingPath); ok {
		return previewMiss
	}
	return previewFailed
}

func (p *previewSession) pickerCopyPathRow(ctx context.Context, id int64) (string, error) {
	return p.ownedPNGCopyPathRow(ctx, id, false)
}

func (p *previewSession) ownedPNGCopyPathRow(ctx context.Context, id int64, clipboard bool) (path string, err error) {
	// Use ordinary preview handling for rescanned or oversized clipboard files.
	err = p.repo.DB.QueryRowContext(ctx, `SELECT i.file_path FROM images i
		JOIN import_file_ownership o ON o.image_id = i.id WHERE i.id = ?
		AND CASE WHEN ? THEN o.clipboard_png = 1 AND i.source_fingerprint = o.active_sha256
		AND i.file_size BETWEEN 1 AND ?
		ELSE o.picker_copy = 1 END`, id, clipboard, scannedPNGByteLimit).Scan(&path)
	return path, err
}
