package nativeui

import (
	"errors"
	"fmt"
	"log"

	"loom/internal/service"
)

type previewDiagnostics struct {
	count    uint64
	retained []error
	nextTail int
}

func (d *previewDiagnostics) add(err error) {
	if err == nil {
		return
	}
	d.count++
	if len(d.retained) < maxPreviewDiagnosticsRetained {
		d.retained = append(d.retained, err)
		return
	}
	// Keep early context and a rolling sample of recent failures without
	// retaining one error object for every lookup over the window lifetime.
	const firstSamples = maxPreviewDiagnosticsRetained / 2
	index := firstSamples + d.nextTail
	d.retained[index] = err
	d.nextTail = (d.nextTail + 1) % (maxPreviewDiagnosticsRetained - firstSamples)
}

func (d previewDiagnostics) err() error {
	if d.count == 0 {
		return nil
	}
	return previewShutdownError{count: d.count, retained: append([]error(nil), d.retained...)}
}

type previewShutdownError struct {
	count    uint64
	retained []error
}

func (e previewShutdownError) Error() string {
	return fmt.Sprintf("native preview recorded %d failure(s); %d representative diagnostic(s) retained: %v", e.count, len(e.retained), errors.Join(e.retained...))
}

func (e previewShutdownError) Unwrap() []error { return append([]error(nil), e.retained...) }

func (p *desktopPreview) recordFailure(identity previewIdentity, result service.PreviewResult, err error) {
	if result.Outcome != service.PreviewFailed {
		return
	}
	if err == nil {
		err = errors.New("preview service returned PreviewFailed without a diagnostic")
	}
	diagnostic := fmt.Errorf("native cached preview failed image_id=%d tier=%d: %w", identity.imageID, identity.tier, err)
	log.Print(diagnostic)
	p.recordDiagnostic(diagnostic)
}

func (p *desktopPreview) recordDiagnostic(err error) {
	if err == nil {
		return
	}
	p.mu.Lock()
	p.diagnostics.add(err)
	p.mu.Unlock()
}
