package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func awaitInspectorReady(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for desktop.inspector != nil && desktop.inspector.busy {
		select {
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-timer.C:
			t.Fatal("Inspector did not finish loading")
		}
	}
	if desktop.inspector == nil || len(desktop.inspector.records) == 0 {
		t.Fatalf("Inspector did not read selected records: %q", tester.Texts())
	}
}

// The queued test dispatcher does not run UI callbacks on its own. After
// Wait returns the read is complete, but the write is still unadmitted.
func waitInspectorWorker(t *testing.T, desktop *Desktop) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		desktop.noOwnerWork.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("Inspector worker did not finish its current stage")
	}
}

func drainInspectorUpdates(dispatcher *queuedDispatcher) {
	for {
		select {
		case update := <-dispatcher.updates:
			update()
		default:
			return
		}
	}
}
