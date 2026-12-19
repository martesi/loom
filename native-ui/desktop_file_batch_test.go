package nativeui

import (
	"context"
	"errors"
	"testing"

	"loom/internal/service"
)

func TestNativeFileBatchShowsProgressAndCancels(t *testing.T) {
	d, dispatch, tester, _ := openCanvasPointerFixture(t)
	var ctx context.Context
	var job *nativeFileBatch
	d.runOnUI(func() { ctx, job = d.beginNativeFileBatchOnUI("Copying", 101) })
	tester.Frame()
	if !tester.HasText("Copying 0 / 101 files") {
		t.Fatalf("missing progress: %v", tester.Texts())
	}
	d.fileBatchReporter(job)(service.FileBatchProgress{Phase: "Copying", Done: 32, Total: 101})
	awaitRepositoryPhase(t, dispatch, func() bool { return job.Done != 32 }, tester.Frame, "clipboard progress")
	tester.Frame()
	if !tester.HasText("Copying 32 / 101 files") {
		t.Fatalf("missing updated progress: %v", tester.Texts())
	}
	if err := tester.Click("Cancel file operation"); err != nil {
		t.Fatalf("cancel: %v / %v", err, tester.Texts())
	}
	tester.Frame()
	if !errors.Is(ctx.Err(), context.Canceled) || !tester.HasText("Cancelling…") {
		t.Fatalf("cancel did not reach the worker: %v / %v", ctx.Err(), tester.Texts())
	}
	d.runOnUI(func() { d.finishNativeFileBatchOnUI(job) })
	tester.Frame()
	if tester.HasText("Cancelling…") || d.nativeFileBatch != nil {
		t.Fatal("completed file operation left its progress control mounted")
	}
}
