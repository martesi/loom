package store

import (
	"strings"
	"testing"
)

func TestFailedBranchDoesNotCapUndoSessionBoundary(t *testing.T) {
	r, err := Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.DB.Exec(`INSERT INTO operation_log(seq, kind, forward, inverse) VALUES (1, 'previous-session', '{}', '{}');
		INSERT INTO settings(scope, key, value) VALUES ('repo', 'undo_cursor', '0')`); err != nil {
		t.Fatal(err)
	}
	if err := r.PrepareOperationLog(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.DB.Exec(`CREATE TRIGGER fail_branch BEFORE INSERT ON operation_log
		WHEN NEW.kind = 'new-session' BEGIN SELECT RAISE(ABORT, 'injected branch failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := r.RecordOperation("new-session", "{}", "{}"); err == nil || !strings.Contains(err.Error(), "injected branch failure") {
		t.Fatalf("failed branch error = %v", err)
	}
	if op, err := r.PeekRedo(); err != nil || op != nil {
		t.Fatalf("rolled-back branch exposed stale redo: %+v, %v", op, err)
	}
	if _, err := r.DB.Exec(`DROP TRIGGER fail_branch`); err != nil {
		t.Fatal(err)
	}
	if err := r.RecordOperation("new-session", "{}", "{}"); err != nil {
		t.Fatal(err)
	}
	if op, err := r.PeekUndo(); err != nil || op == nil || op.Kind != "new-session" || op.Seq != 1 {
		t.Fatalf("committed replacement is not undoable: %+v, %v", op, err)
	}
	if op, err := r.PeekRedo(); err != nil || op != nil {
		t.Fatalf("committed branch retained redo: %+v, %v", op, err)
	}
}
