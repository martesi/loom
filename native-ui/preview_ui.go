package nativeui

import (
	"context"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const (
	previewTier       = 640
	previewBitmapSide = 384
)

type previewViewKind uint8

const (
	previewViewIdle previewViewKind = iota
	previewViewLoading
	previewViewReady
	previewViewMiss
	previewViewBusy
	previewViewFailed
	previewViewUnsupported
)

type previewViewState struct {
	Kind previewViewKind
	Text string
}

type previewPane struct {
	Bitmap *ui.Bitmap
	Status previewViewState
}

type previewIdentity struct {
	repository         string
	repoGen            uint64
	assetStatusVersion uint64
	imageID            int64
	isVideo            bool
	tier               int
	requestID          uint64
	version            uint64
	scannedPNG         bool
	lightboxSource     lightboxPreviewSource
}

type desktopPreviewSession interface {
	Close() <-chan struct{}
	CloseError() error
	Lookup(context.Context, service.PreviewRequest) (service.PreviewResult, error)
}

type desktopPreview struct {
	desktop    *Desktop
	present    func(previewIdentity, service.PreviewResult, error, previewViewKind)
	pickerCopy bool

	mu                  sync.Mutex
	repository          string
	repoGen             uint64
	assetStatusVersion  uint64
	selectedID          int64
	lightboxSource      lightboxPreviewSource
	scannedPNG          bool
	isVideo             bool
	visible             bool
	requestID           uint64
	version             uint64
	completedID         uint64
	session             desktopPreviewSession
	activeCancel        context.CancelFunc
	nearby              [2]previewPrefetch
	lastUpload          time.Time // worker-owned
	canvasPosters       canvasPosterBatch
	canvasPostersPaused bool
	closed              bool
	retired             []desktopPreviewSession
	diagnostics         previewDiagnostics
	wake                chan struct{}
	stop                chan struct{}
	done                chan struct{}
	platformState       func() (previewViewKind, bool)
	openSession         func(string) (desktopPreviewSession, error)
	closeSession        func(desktopPreviewSession) error
	lookup              func(context.Context, desktopPreviewSession, service.PreviewRequest) (service.PreviewResult, error)
	// afterLookup observes the identity decision; nil in the application.
	afterLookup func(previewIdentity, bool)
	// canvasPosterLookup overrides only Canvas demand in lifecycle tests.
	canvasPosterLookup func(context.Context, desktopPreviewSession, service.PreviewRequest) (service.PreviewResult, error)
}

func newDesktopPreview(desktop *Desktop) *desktopPreview {
	return newDesktopPreviewWithPresentation(desktop, desktop.applyPreviewOnUI, true)
}

func newDesktopPreviewWithPresentation(desktop *Desktop, present func(previewIdentity, service.PreviewResult, error, previewViewKind), pickerCopy bool) *desktopPreview {
	p := &desktopPreview{
		desktop:       desktop,
		present:       present,
		pickerCopy:    pickerCopy,
		wake:          make(chan struct{}, 1),
		stop:          make(chan struct{}),
		done:          make(chan struct{}),
		platformState: func() (previewViewKind, bool) { return previewPlatformState(runtime.GOOS) },
		openSession:   func(path string) (desktopPreviewSession, error) { return service.OpenPreviewSession(path) },
		closeSession: func(session desktopPreviewSession) error {
			return session.CloseError()
		},
		lookup: func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
			return lookupNativeRendition(ctx, session, request)
		},
	}
	go p.run()
	return p
}

func lookupNativeRendition(ctx context.Context, session desktopPreviewSession, req service.PreviewRequest) (service.PreviewResult, error) {
	if actual, ok := session.(*service.PreviewSession); ok {
		return actual.LookupRendition(ctx, req)
	}
	return session.Lookup(ctx, req)
}

func (p *desktopPreview) setRepository(path string) func() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	if p.repository == path {
		p.mu.Unlock()
		return nil
	}
	p.repository = path
	p.scannedPNG = false
	p.lightboxSource = lightboxPreviewSource{}
	p.repoGen++
	p.selectedID = 0
	p.visible = false
	p.requestID++
	p.version++
	p.completedID = 0
	p.nearby = [2]previewPrefetch{}
	cancelCanvas := p.clearCanvasPostersLocked()
	cancel := p.activeCancel
	p.activeCancel = nil
	var retired desktopPreviewSession
	if p.session != nil {
		retired = p.session
		p.retired = append(p.retired, p.session)
		p.session = nil
	}
	p.mu.Unlock()
	return func() {
		if cancelCanvas != nil {
			cancelCanvas()
		}
		if cancel != nil {
			cancel()
		}
		if retired != nil {
			retired.Close()
		}
		p.signal()
	}
}

// Only this Assets/Inspector worker gets permission after a real Rescan.
func (p *desktopPreview) enableScannedPNG(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed && p.repository == path {
		p.scannedPNG = true
	}
}

func (p *desktopPreview) lookupSelected(ctx context.Context, session desktopPreviewSession, identity previewIdentity) (service.PreviewResult, error) {
	request := service.PreviewRequest{ImageID: identity.imageID, Tier: identity.tier, IsVideo: identity.isVideo, RequestID: identity.requestID, Version: identity.version}
	if actual, ok := session.(*service.PreviewSession); ok {
		if source := identity.lightboxSource; source.path != "" {
			if result, handled, err := actual.LookupLightboxPickerPNG(ctx, request, source.path, source.revision, source.fingerprint); handled {
				return result, err
			}
			return actual.LookupLightboxRenditionWithDecoder(ctx, request, source.path, source.revision, source.fingerprint, lightboxPlatformJPEG())
		}
		if p.pickerCopy {
			if result, handled, err := actual.LookupPickerCopyPNG(ctx, request); handled {
				return result, err
			}
		}
		if identity.scannedPNG {
			if result, err := actual.LookupScannedPNG(ctx, request); result.Outcome != service.PreviewMiss {
				return result, err
			}
		}
	}
	return p.lookup(ctx, session, request)
}

func (p *desktopPreview) setSelection(id int64, isVideo, visible bool) func() {
	p.mu.Lock()
	statusVersion := p.assetStatusVersion
	p.mu.Unlock()
	return p.setSelectionForSnapshot(id, isVideo, visible, statusVersion)
}

func (p *desktopPreview) setSelectionForSnapshot(id int64, isVideo, visible bool, statusVersion uint64) func() {
	return p.setSelectionForSource(id, isVideo, visible, statusVersion, lightboxPreviewSource{})
}

func (p *desktopPreview) setSelectionForSource(id int64, isVideo, visible bool, statusVersion uint64, source lightboxPreviewSource) func() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	if p.selectedID == id && p.isVideo == isVideo && p.visible == visible && p.assetStatusVersion == statusVersion && p.lightboxSource == source {
		p.mu.Unlock()
		return nil
	}
	p.selectedID = id
	p.lightboxSource = source
	p.isVideo = isVideo
	p.visible = visible
	p.assetStatusVersion = statusVersion
	p.requestID++
	p.version++
	p.completedID = 0
	p.nearby = [2]previewPrefetch{}
	cancel := p.activeCancel
	p.activeCancel = nil
	var cancelPoster context.CancelFunc
	if visible {
		cancelPoster = p.canvasPosters.cancel
	}
	p.mu.Unlock()
	return func() {
		if cancel != nil {
			cancel()
		}
		if cancelPoster != nil {
			cancelPoster()
		}
		p.signal()
	}
}

// cancelSelection invalidates pending preview identities and detaches the active
// lookup. Its returned effect must run after releasing the Desktop UI boundary.
func (p *desktopPreview) cancelSelection() func() {
	return p.endSelection(false)
}

func (p *desktopPreview) parkLightboxSelection() func() {
	return p.endSelection(true)
}

func (p *desktopPreview) endSelection(parkLightbox bool) func() {
	p.mu.Lock()
	var cancel context.CancelFunc
	var lightbox *service.PreviewSession
	if !p.closed {
		if parkLightbox {
			lightbox, _ = p.session.(*service.PreviewSession)
		}
		p.selectedID = 0
		p.lightboxSource = lightboxPreviewSource{}
		p.visible = false
		p.requestID++
		p.version++
		p.completedID = 0
		p.nearby = [2]previewPrefetch{}
		cancel = p.activeCancel
		p.activeCancel = nil
	}
	retired := p.requestID
	p.mu.Unlock()
	return func() {
		if cancel != nil {
			cancel()
		}
		if lightbox != nil {
			p.mu.Lock()
			if p.requestID == retired && p.session == lightbox {
				lightbox.ParkLightboxOriginal(func() { p.retireIdleLightbox(lightbox, retired) })
			}
			p.mu.Unlock()
		}
		p.signal()
	}
}

func (p *desktopPreview) retireIdleLightbox(session desktopPreviewSession, retired uint64) {
	p.mu.Lock()
	if p.closed || p.visible || p.requestID != retired || p.session != session {
		p.mu.Unlock()
		return
	}
	p.session = nil
	p.retired = append(p.retired, session)
	p.mu.Unlock()
	session.Close()
	p.signal()
}

func (p *desktopPreview) close() func() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.repoGen++
	p.requestID++
	p.version++
	cancelCanvas := p.clearCanvasPostersLocked()
	cancel := p.activeCancel
	p.activeCancel = nil
	var retired desktopPreviewSession
	if p.session != nil {
		retired = p.session
		p.retired = append(p.retired, p.session)
		p.session = nil
	}
	close(p.stop)
	p.mu.Unlock()
	return func() {
		if cancelCanvas != nil {
			cancelCanvas()
		}
		if cancel != nil {
			cancel()
		}
		if retired != nil {
			retired.Close()
		}
		p.signal()
	}
}

func (p *desktopPreview) wait(ctx context.Context) error {
	select {
	case <-p.done:
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.diagnostics.err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *desktopPreview) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *desktopPreview) current() (previewIdentity, desktopPreviewSession, bool, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	identity := previewIdentity{
		repository: p.repository, repoGen: p.repoGen, assetStatusVersion: p.assetStatusVersion,
		imageID: p.selectedID, isVideo: p.isVideo, tier: previewTierForMedia(p.isVideo),
		requestID: p.requestID, version: p.version, scannedPNG: p.scannedPNG, lightboxSource: p.lightboxSource,
	}
	return identity, p.session, p.visible && p.repository != "" && p.selectedID > 0 && p.requestID != p.completedID, p.closed
}

func (p *desktopPreview) matches(identity previewIdentity) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.matchesLocked(identity)
}

// matchesLocked is called with p.mu held. The Desktop UI boundary fences this
// identity check against navigation results and Close.
func (p *desktopPreview) matchesLocked(identity previewIdentity) bool {
	return !p.closed && p.repository == identity.repository && p.repoGen == identity.repoGen &&
		p.assetStatusVersion == identity.assetStatusVersion && p.selectedID == identity.imageID &&
		p.isVideo == identity.isVideo && p.visible && identity.tier == previewTierForMedia(identity.isVideo) &&
		p.requestID == identity.requestID && p.version == identity.version && p.lightboxSource == identity.lightboxSource
}

func (p *desktopPreview) run() {
	defer close(p.done)
	defer p.drainSessions()
	for {
		identity, session, requested, closed := p.current()
		if closed {
			return
		}
		if !requested {
			p.drainRetiredSessions()
			if p.runCanvasPoster() || p.runNearbyRendition() {
				continue
			}
			<-p.wake
			continue
		}
		if identity.isVideo {
			p.markCompleted(identity.requestID)
			p.publish(identity, service.PreviewResult{Outcome: service.PreviewMiss}, nil, previewViewMiss)
			continue
		}
		if kind, supported := p.platformState(); !supported {
			p.markCompleted(identity.requestID)
			p.publish(identity, service.PreviewResult{}, nil, kind)
			continue
		}
		if session == nil {
			p.drainRetiredSessions()
			opened, err := p.openSession(identity.repository)
			if err != nil {
				p.markCompleted(identity.requestID)
				p.recordDiagnostic(previewDiagnosticOpen, err, false)
				p.publish(identity, service.PreviewResult{}, err, previewViewFailed)
				continue
			}
			p.mu.Lock()
			if p.closed || p.repoGen != identity.repoGen || p.repository != identity.repository {
				p.mu.Unlock()
				if err := p.closeSession(opened); err != nil {
					p.recordDiagnostic(previewDiagnosticSessionClose, err, true)
				}
				continue
			}
			p.session = opened
			p.mu.Unlock()
			continue
		}

		ctx, cancel := context.WithCancel(context.Background())
		p.mu.Lock()
		if p.closed || p.repoGen != identity.repoGen || p.requestID != identity.requestID || p.session != session {
			p.mu.Unlock()
			cancel()
			continue
		}
		p.activeCancel = cancel
		p.mu.Unlock()
		var result service.PreviewResult
		var err error
		if identity.lightboxSource.path != "" {
			result, err = retryLightboxBusy(ctx, func() (service.PreviewResult, error) {
				return p.lookupSelected(ctx, session, identity)
			})
		} else {
			result, err = p.lookupSelected(ctx, session, identity)
		}
		cancel()
		p.mu.Lock()
		p.activeCancel = nil
		current := p.matchesLocked(identity)
		if current {
			p.completedID = identity.requestID
		}
		p.mu.Unlock()
		if p.afterLookup != nil {
			p.afterLookup(identity, current)
		}
		p.recordFailure(identity, result, err)
		if !current {
			continue
		}
		p.publish(identity, result, err, previewStateFor(result.Outcome))
	}
}

func (p *desktopPreview) markCompleted(requestID uint64) {
	p.mu.Lock()
	if p.requestID == requestID {
		p.completedID = requestID
	}
	p.mu.Unlock()
}

func (p *desktopPreview) drainSessions() {
	for {
		p.mu.Lock()
		sessions := append([]desktopPreviewSession(nil), p.retired...)
		p.retired = nil
		p.mu.Unlock()
		if len(sessions) == 0 {
			return
		}
		for _, session := range sessions {
			if err := p.closeSession(session); err != nil {
				p.recordDiagnostic(previewDiagnosticSessionClose, err, true)
			}
		}
	}
}

func (p *desktopPreview) drainRetiredSessions() {
	p.mu.Lock()
	sessions := append([]desktopPreviewSession(nil), p.retired...)
	p.retired = nil
	p.mu.Unlock()
	for _, session := range sessions {
		if err := p.closeSession(session); err != nil {
			p.recordDiagnostic(previewDiagnosticSessionClose, err, true)
		}
	}
}

func previewStateFor(outcome service.PreviewOutcome) previewViewKind {
	switch outcome {
	case service.PreviewReady:
		return previewViewReady
	case service.PreviewMiss:
		return previewViewMiss
	case service.PreviewBusy:
		return previewViewBusy
	case service.PreviewCanceled:
		return previewViewIdle
	default:
		return previewViewFailed
	}
}

func previewPlatformState(goos string) (previewViewKind, bool) {
	if goos != "linux" && goos != "windows" {
		return previewViewUnsupported, false
	}
	return previewViewLoading, true
}

func previewTierForMedia(isVideo bool) int {
	if isVideo {
		return 320
	}
	return previewTier
}
