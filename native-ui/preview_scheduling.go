package nativeui

import (
	"context"
	"slices"
	"time"

	"loom/internal/service"
	"loom/internal/store"
)

// Publish at most one bitmap update batch per display-frame interval per worker.
// A worker already waits for the UI to finish each dispatch.
const previewUploadInterval = time.Second / 60

func (p *desktopPreview) allowPreviewUpload() bool {
	if delay := time.Until(p.lastUpload.Add(previewUploadInterval)); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-p.stop:
			return false
		case <-timer.C:
		}
	}
	p.lastUpload = time.Now()
	return true
}

type previewPrefetch struct {
	request service.PreviewRequest
	source  lightboxPreviewSource
}

func (p *desktopPreview) queueLightboxNeighbors(s *lightboxState) {
	deck := s.position.deck
	if len(deck) < 2 {
		return
	}
	index := slices.Index(deck, s.position.id)
	if index < 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.selectedID != s.position.id {
		return
	}
	for i, offset := range [...]int{1, -1} {
		if i == 1 && len(deck) == 2 {
			break
		}
		if asset, ok := s.asset(deck[(index+offset+len(deck))%len(deck)]); ok && !asset.Missing {
			video := store.IsVideoFile(asset.FilePath)
			next := previewPrefetch{
				request: service.PreviewRequest{ImageID: asset.ID, Tier: previewTierForMedia(video), IsVideo: video},
				source:  previewSourceForSlide(asset),
			}
			if p.nearby[0].request.ImageID == 0 {
				p.nearby[0] = next
			} else {
				p.nearby[1] = next
			}
		}
	}
}

// Take at most the two adjacent slides, with no bitmap upload. A new
// selection clears the queue and cancels an already admitted prefetch.
func (p *desktopPreview) runNearbyRendition() bool {
	p.mu.Lock()
	next := p.nearby[0]
	session, ok := p.session.(*service.PreviewSession)
	if p.closed || !ok || !p.visible || p.requestID != p.completedID || next.request.ImageID == 0 {
		p.mu.Unlock()
		return false
	}
	p.nearby[0], p.nearby[1] = p.nearby[1], previewPrefetch{}
	ctx, cancel := context.WithCancel(context.Background())
	p.activeCancel = cancel
	p.mu.Unlock()

	var result service.PreviewResult
	var err error
	if source := next.source; source.path != "" {
		result, err = session.PrefetchLightboxRendition(ctx, next.request, source.path, source.revision, source.fingerprint)
	} else {
		result, err = session.LookupRendition(ctx, next.request)
	}
	cancel()
	p.mu.Lock()
	p.activeCancel = nil
	p.mu.Unlock()
	if result.CleanupFailed {
		p.recordDiagnostic(previewDiagnosticLookup, err, true)
	}
	return true
}

func (p *desktopPreview) publish(identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
	if p.pickerCopy && state == previewViewReady {
		result.Image = prepareAssetPreview(result.Image)
	}
	p.dispatchPreviewOnUI(func() {
		if result.ImageID != 0 && (result.ImageID != identity.imageID || result.Tier != identity.tier || result.IsVideo != identity.isVideo || result.RequestID != identity.requestID || result.Version != identity.version) {
			return
		}
		p.present(identity, result, err, state)
	})
}

func (p *desktopPreview) dispatchPreviewOnUI(update func()) {
	ack := make(chan struct{})
	p.desktop.stateMu.Lock()
	closed, dispatcher := p.desktop.closed, p.desktop.dispatcher
	p.desktop.stateMu.Unlock()
	if closed {
		return
	}
	if dispatcher == nil || !p.allowPreviewUpload() {
		return
	}
	dispatcher.Dispatch(func() {
		p.desktop.runOnUI(func() {
			defer close(ack)
			update()
		})
	})
	select {
	case <-ack:
	case <-p.stop:
	}
}

// A drawer poster or a short repository lock can take the nonblocking preview
// slot while opening the viewer. Wait only for transient contention, outside
// the service budget, and stop when the slide or related tile is dismissed.
func retryLightboxBusy(ctx context.Context, lookup func() (service.PreviewResult, error)) (service.PreviewResult, error) {
	const retryDelay = 60 * time.Millisecond
	const maxRetries = 10
	for attempt := 0; ; attempt++ {
		result, err := lookup()
		if result.Outcome != service.PreviewBusy || result.CleanupFailed || attempt == maxRetries {
			return result, err
		}
		timer := time.NewTimer(retryDelay)
		select {
		case <-timer.C:
			if ctx.Err() == nil {
				continue
			}
		case <-ctx.Done():
			timer.Stop()
		}
		result.Outcome = service.PreviewCanceled
		return result, ctx.Err()
	}
}
