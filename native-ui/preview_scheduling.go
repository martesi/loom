package nativeui

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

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
	owner   previewIdentity
	slot    int
}

func (p *desktopPreview) queueLightboxNeighbors(s *lightboxState, owner previewIdentity) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.matchesLocked(owner) {
		return
	}
	for slot, step := range [...]int{1, -1} {
		if slot == 1 && len(s.position.deck) == 2 {
			break
		}
		if asset, ok := s.asset(s.position.neighbor(step)); ok && !asset.Missing && asset.FilePath != "" {
			video := store.IsVideoFile(asset.FilePath)
			i := 0
			if p.nearby[0].request.ImageID != 0 {
				i = 1
			}
			p.nearby[i] = previewPrefetch{
				request: service.PreviewRequest{
					ImageID: asset.ID, Tier: previewTierForMedia(video), IsVideo: video,
					RequestID: owner.requestID, Version: owner.version,
				},
				source: previewSourceForSlide(asset),
				owner:  owner,
				slot:   slot,
			}
		}
	}
}

// A new selection clears the two-entry queue and cancels admitted work.
// Only the existing bounded, confined rendition is eligible for swipe display.
func (p *desktopPreview) runNearbyRendition() bool {
	p.mu.Lock()
	next := p.nearby[0]
	session, ok := p.session.(*service.PreviewSession)
	if !ok || next.request.ImageID == 0 || p.requestID != p.completedID || !p.matchesLocked(next.owner) {
		p.mu.Unlock()
		return false
	}
	p.nearby[0], p.nearby[1] = p.nearby[1], previewPrefetch{}
	ctx, cancel := context.WithCancel(context.Background())
	p.activeCancel = cancel
	p.mu.Unlock()

	result, err := session.PrefetchLightboxRendition(ctx, next.request, next.source.path, next.source.revision, next.source.fingerprint)
	current := p.matches(next.owner)
	if result.CleanupFailed {
		p.recordDiagnostic(previewDiagnosticLookup, err, true)
	}
	request := next.request
	if current && err == nil && result.Outcome == service.PreviewReady && !result.CleanupFailed && result.Image != nil &&
		result.ImageID == request.ImageID && result.Tier == request.Tier && result.IsVideo == request.IsVideo &&
		result.RequestID == request.RequestID && result.Version == request.Version {
		p.dispatchPreviewUntil(func() {
			if ctx.Err() == nil {
				p.applyLightboxNeighborOnUI(next, result)
			}
		}, ctx.Done())
	}
	cancel()
	p.mu.Lock()
	p.activeCancel = nil
	p.mu.Unlock()
	return true
}

func (p *desktopPreview) applyLightboxNeighborOnUI(next previewPrefetch, result service.PreviewResult) {
	d := p.desktop
	s := d.lightbox
	if d.closed || d.loading || s == nil || d.workspace != s.repository || d.lightboxPreview != p ||
		s.position.id != next.owner.imageID || d.assetStatusVersion != next.owner.assetStatusVersion || !p.matches(next.owner) ||
		s.position.neighbor(1-2*next.slot) != next.request.ImageID {
		return
	}
	asset, ok := s.asset(next.request.ImageID)
	if !ok || asset.Missing || previewSourceForSlide(asset) != next.source {
		return
	}
	bitmap := ui.NewBitmap(result.Image)
	w, h := asset.Width, asset.Height
	if w <= 0 || h <= 0 {
		w, h = bitmap.Size()
	}
	s.neighbors[next.slot] = lightboxNeighbor{bitmap, w, h}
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
	p.dispatchPreviewUntil(update, nil)
}

func (p *desktopPreview) dispatchPreviewUntil(update func(), canceled <-chan struct{}) {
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
	case <-canceled:
	case <-p.stop:
	}
}

// A drawer poster or a short repository lock can take the nonblocking preview
// slot while opening the viewer. Wait only for transient contention, outside
// the service budget, and stop when the slide or related tile is dismissed.
func retryLightboxBusy(ctx context.Context, lookup func() (service.PreviewResult, error)) (service.PreviewResult, error) {
	return retryPreviewBusy(ctx, lookup, 10)
}

func retryPreviewBusy(ctx context.Context, lookup func() (service.PreviewResult, error), maxRetries int) (service.PreviewResult, error) {
	const retryDelay = 60 * time.Millisecond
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
