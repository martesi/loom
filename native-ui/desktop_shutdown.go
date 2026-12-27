package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"time"
)

// Close invalidates pending callbacks and cancels work when the native window
// closes. Services that do not accept contexts may finish, but cannot publish.
func (d *Desktop) Close() {
	d.runOnUI(d.closeOnUI)
}

func (d *Desktop) closeOnUI() {
	d.stateMu.Lock()
	if d.closed {
		d.stateMu.Unlock()
		return
	}
	d.closed = true
	if d.nativeFileBatch != nil {
		d.deferUIEffect(d.nativeFileBatch.cancel)
	}
	d.generation++
	clipboardStage := d.takeClipboardStageLocked()
	cancel := d.cancel
	d.cancel = nil
	activeID := d.activeID
	d.activeID = 0
	arrangeID := d.arrangeCommandID
	archiveID := d.assetLifecycleCommandID
	modeID := d.modeCommandID
	owner := d.owner
	preview := d.preview
	ready := make(chan struct{})
	noOwnerWorkDone := make(chan struct{})
	d.shutdownReady = ready
	d.noOwnerWorkDone = noOwnerWorkDone
	d.stateMu.Unlock()
	d.cancelCanvasModePrecomputeOnUI()
	d.cancelAssetTagCatalogOnUI()
	d.cancelPaletteRescanOnUI()
	d.closeInspectorOnUI()
	d.dismissLightboxOnUI()
	d.resetAssetFolderOnUI()
	d.trashConfirmation = nil
	if d.lightboxPreview != nil {
		d.deferUIEffect(d.lightboxPreview.close())
	}
	d.filterNotice = ""
	d.arrangeStatus = ""
	d.modeStatus = ""
	d.modeRetry = modeGeometryRetryState{}
	d.modeCommandRetry = false
	d.resetAssetListSelectionOnUI()
	d.assetStatus = assetStatusActive
	d.assetStatusVersion++
	d.assetTagFilterKey = 0
	d.savedAssetTag = nil
	d.assetTagFilterCatalog = assetTagFilterCatalog{}
	d.pairingFilter = pairingAll
	d.availabilityFilter = availabilityAllActive
	d.tagFilterKey = 0
	d.tagFilterCatalog = assetTagFilterCatalog{}
	d.assetSort = assetsNewestFirst
	d.assetOrder = nil
	d.assetOrderStatus = assetStatusActive
	d.undatedAssetCount = false
	d.bumpPaletteContextOnUI()
	d.resetRetainedPostersOnUI()
	var previewEffect func()
	if preview != nil {
		previewEffect = preview.close()
	}
	d.deferUIEffect(func() {
		removeUnpublishedClipboard(clipboardStage)
		if cancel != nil {
			cancel()
		}
		var shutdownDone <-chan struct{}
		if owner != nil {
			shutdownDone = owner.Shutdown("native-window", activeID, arrangeID, modeID, archiveID)
		}
		if previewEffect != nil {
			previewEffect()
		}
		go func() {
			d.noOwnerWork.Wait()
			close(noOwnerWorkDone)
		}()
		d.stateMu.Lock()
		d.shutdownDone = shutdownDone
		close(ready)
		d.stateMu.Unlock()
	})
}

// WaitForShutdown waits for accepted repository operations and the close
// barrier to reach terminal outcomes. It returns failures from active work,
// accepted repository commands, and accepted Settings writes that fail during
// the shutdown drain.
// Call it after the app event loop.
func (d *Desktop) WaitForShutdown(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("native desktop shutdown wait requires a context")
	}
	d.stateMu.Lock()
	owner, done, ready, noOwnerWorkDone := d.owner, d.shutdownDone, d.shutdownReady, d.noOwnerWorkDone
	d.stateMu.Unlock()
	if ready != nil {
		select {
		case <-ready:
		case <-ctx.Done():
			return ctx.Err()
		}
		d.stateMu.Lock()
		done = d.shutdownDone
		d.stateMu.Unlock()
	}
	var shutdownErrors []error
	noOwnerWorkDrained := noOwnerWorkDone == nil
	if noOwnerWorkDone != nil {
		select {
		case <-noOwnerWorkDone:
			noOwnerWorkDrained = true
		case <-ctx.Done():
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native desktop work may still be running: %w", ctx.Err()))
		}
	}
	if noOwnerWorkDrained {
		d.settingsQueueMu.Lock()
		sequences := make([]uint64, 0, len(d.settingsShutdownErrors))
		for sequence := range d.settingsShutdownErrors {
			sequences = append(sequences, sequence)
		}
		sort.Slice(sequences, func(i, j int) bool { return sequences[i] < sequences[j] })
		for _, sequence := range sequences {
			shutdownErrors = append(shutdownErrors, d.settingsShutdownErrors[sequence])
		}
		d.settingsQueueMu.Unlock()
	}
	if owner != nil {
		if done == nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native desktop shutdown was not requested"))
		} else {
			select {
			case <-done:
			case <-ctx.Done():
				shutdownErrors = append(shutdownErrors, fmt.Errorf("accepted native repository work may still be running: %w", ctx.Err()))
			}
		}
	}
	if d.preview != nil {
		if err := d.preview.wait(ctx); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native preview shutdown failed: %w", err))
		}
	}
	if d.lightboxPreview != nil {
		if err := d.lightboxPreview.wait(ctx); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native lightbox shutdown failed: %w", err))
		}
	}
	if owner == nil || done == nil {
		return errors.Join(shutdownErrors...)
	}
	outcome, ok := owner.shutdownOutcome()
	if !ok {
		select {
		case <-done:
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native command owner drained without a shutdown outcome"))
		default:
		}
		return errors.Join(shutdownErrors...)
	}
	if outcome.Status != commandSucceeded {
		if outcome.Err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native shutdown barrier ended with status %s: %w", outcome.Status, outcome.Err))
		} else {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native shutdown barrier ended with status %s", outcome.Status))
		}
	}
	if count, operation := owner.shutdownFailureSummary(); count > 0 {
		if operation.Err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("%d accepted repository command(s) failed during shutdown; representative command %d ended with status %s: %w", count, operation.ID, operation.Status, operation.Err))
		} else {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("%d accepted repository command(s) failed during shutdown; representative command %d ended with status %s", count, operation.ID, operation.Status))
		}
	}
	return errors.Join(shutdownErrors...)
}

// RunApp runs the native event loop, then waits until all accepted repository
// work reaches a terminal outcome. It deliberately has no shutdown deadline:
// returning early could interrupt a filesystem/database mutation. The wait
// starts only after the UI loop returns, so it does not block UI dispatch.
func (d *Desktop) RunApp(run func() error) error {
	if run == nil {
		return fmt.Errorf("native desktop app runner is required")
	}
	return d.runApp(run, 0, nil)
}

func (d *Desktop) runApp(run func() error, waitLimit time.Duration, onWaitLimit func()) (err error) {
	defer func() {
		panicValue := recover()
		d.Close()
		ctx := context.Background()
		cancel := func() {}
		if waitLimit > 0 {
			ctx, cancel = context.WithTimeout(ctx, waitLimit)
		}
		shutdownErr := d.WaitForShutdown(ctx)
		cancel()
		if errors.Is(shutdownErr, context.DeadlineExceeded) {
			if onWaitLimit != nil {
				onWaitLimit()
			}
			// A test deadline, or a future bounded status wait, is not permission
			// to exit while accepted work can still be mutating repository state.
			shutdownErr = d.WaitForShutdown(context.Background())
		}
		if panicValue != nil {
			if shutdownErr != nil {
				// The return value is lost while a panic is unwinding. Preserve the
				// diagnostic on stderr before re-panicking with the original value.
				log.Printf("native desktop shutdown failed while unwinding application panic: %v", shutdownErr)
			}
			panic(panicValue)
		}
		err = errors.Join(err, shutdownErr)
	}()
	return run()
}
