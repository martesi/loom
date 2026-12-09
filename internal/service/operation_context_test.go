package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestPrepareOperationRepoLeavesLaterMaintenanceForNextCaller(t *testing.T) {
	for _, tc := range []struct {
		name                string
		cancelAtBoundary    int
		wantRefs, wantQueue int
	}{
		{"after intent recovery", 2, 1, 0},
		{"after history retirement", 3, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, err := store.Bootstrap(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer repo.Close()
			anchor := filepath.Join(repo.Path, ".loom", "import-anchors", "retired", "missing.png")
			// Before this fresh process's boundary. Retirement queues the
			// already-missing private anchor; cleanup then removes that row.
			if _, err := repo.DB.Exec(`
				INSERT INTO import_replay_refs (seq, image_id, anchor_path, file_identity, sha256)
				VALUES (0, 1, ?, '', '')`, anchor); err != nil {
				t.Fatal(err)
			}
			assertState := func(wantRefs, wantQueue int) {
				t.Helper()
				var refs, queue int
				err := repo.DB.QueryRow(`SELECT
					(SELECT COUNT(*) FROM import_replay_refs),
					(SELECT COUNT(*) FROM import_cleanup_queue)`).Scan(&refs, &queue)
				if err != nil || refs != wantRefs || queue != wantQueue {
					t.Fatalf("maintenance state: refs=%d queue=%d, want refs=%d queue=%d; %v", refs, queue, wantRefs, wantQueue, err)
				}
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			err = prepareOperationRepo(&cancelAtOperationBoundary{Context: ctx, cancel: cancel, remaining: tc.cancelAtBoundary}, repo)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled preparation returned %v", err)
			}
			assertState(tc.wantRefs, tc.wantQueue)

			if err := prepareOperationRepo(t.Context(), repo); err != nil {
				t.Fatal(err)
			}
			assertState(0, 0)
		})
	}
}

// Trigger cancellation at a phase boundary without timers or pausing a
// transaction halfway through its writes.
type cancelAtOperationBoundary struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
}

func (c *cancelAtOperationBoundary) Err() error {
	c.remaining--
	if c.remaining == 0 {
		c.cancel()
	}
	return c.Context.Err()
}
