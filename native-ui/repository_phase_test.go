package nativeui

import (
	"testing"
	"time"
)

// Repository setup and rescan use real SQLite connections, whose busy timeout
// permits a 5s lock wait. Bound the whole phase, not each dispatcher gap.
func awaitRepositoryPhase(t *testing.T, dispatcher *queuedDispatcher, pending func() bool, afterUpdate func(), description string) {
	t.Helper()
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for pending() {
		select {
		case update := <-dispatcher.updates:
			update()
			if afterUpdate != nil {
				afterUpdate()
			}
		case <-deadline.C:
			t.Fatalf("timed out applying %s to the UI", description)
		}
	}
}
