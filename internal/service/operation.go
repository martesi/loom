package service

import (
	"context"
	"errors"

	"loom/internal/store"
)

// openOperationRepo establishes the per-repository coordinator before opening
// the database. Every undo-aware mutation keeps this lock until its state
// change and operation-log append (or compensation) have both completed.
func openOperationRepo(repoPath string) (*store.Repo, func(), error) {
	return openOperationRepoContext(context.Background(), repoPath)
}

func openOperationRepoContext(ctx context.Context, repoPath string) (*store.Repo, func(), error) {
	unlock, err := store.LockRepoOperationsContext(ctx, repoPath)
	if err != nil {
		return nil, nil, err
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		unlock()
		return nil, nil, err
	}
	if err := prepareOperationRepo(ctx, repo); err != nil {
		_ = repo.Close()
		unlock()
		return nil, nil, err
	}
	return repo, unlock, nil
}

func prepareOperationRepo(ctx context.Context, repo *store.Repo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// An unresolved external Move rolls back independently of ordinary
	// repository reads; its durable record keeps affected paths hidden.
	if err := recoverImportIntents(repo); err != nil && !errors.Is(err, errImportMoveRecoveryDeferred) {
		return err
	}
	// Finish each phase without cancellation so its own compensation and
	// durable writes complete. A canceled folder need not start the next one.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := repo.RetireImportHistoryBeforeSession(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := finishImportCleanup(repo); err != nil {
		return err
	}
	return ctx.Err()
}
