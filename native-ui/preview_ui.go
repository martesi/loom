package nativeui

import (
	"context"
	"image"
	"image/draw"
	"math"
	"runtime"
	"sync"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"loom/internal/service"
	"loom/internal/store"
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
	repository string
	repoGen    uint64
	imageID    int64
	isVideo    bool
	tier       int
	requestID  uint64
	version    uint64
}

type desktopPreviewSession interface {
	Close() <-chan struct{}
	CloseError() error
	Lookup(context.Context, service.PreviewRequest) (service.PreviewResult, error)
}

type desktopPreview struct {
	desktop *Desktop

	mu            sync.Mutex
	repository    string
	repoGen       uint64
	selectedID    int64
	isVideo       bool
	visible       bool
	requestID     uint64
	version       uint64
	completedID   uint64
	session       desktopPreviewSession
	activeCancel  context.CancelFunc
	closed        bool
	retired       []desktopPreviewSession
	diagnostics   previewDiagnostics
	wake          chan struct{}
	stop          chan struct{}
	done          chan struct{}
	platformState func() (previewViewKind, bool)
	openSession   func(string) (desktopPreviewSession, error)
	closeSession  func(desktopPreviewSession) error
	lookup        func(context.Context, desktopPreviewSession, service.PreviewRequest) (service.PreviewResult, error)
	// afterLookup observes the identity decision; nil in the application.
	afterLookup func(previewIdentity, bool)
}

func newDesktopPreview(desktop *Desktop) *desktopPreview {
	p := &desktopPreview{
		desktop:       desktop,
		wake:          make(chan struct{}, 1),
		stop:          make(chan struct{}),
		done:          make(chan struct{}),
		platformState: func() (previewViewKind, bool) { return previewPlatformState(runtime.GOOS) },
		openSession:   func(path string) (desktopPreviewSession, error) { return service.OpenPreviewSession(path) },
		closeSession: func(session desktopPreviewSession) error {
			return session.CloseError()
		},
		lookup: func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
			return session.Lookup(ctx, request)
		},
	}
	go p.run()
	return p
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
	p.repoGen++
	p.selectedID = 0
	p.visible = false
	p.requestID++
	p.version++
	p.completedID = 0
	cancel := p.activeCancel
	p.activeCancel = nil
	if p.session != nil {
		p.retired = append(p.retired, p.session)
		p.session = nil
	}
	p.mu.Unlock()
	return func() {
		if cancel != nil {
			cancel()
		}
		p.signal()
	}
}

func (p *desktopPreview) setSelection(id int64, isVideo, visible bool) func() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	if p.selectedID == id && p.isVideo == isVideo && p.visible == visible {
		p.mu.Unlock()
		return nil
	}
	p.selectedID = id
	p.isVideo = isVideo
	p.visible = visible
	p.requestID++
	p.version++
	p.completedID = 0
	cancel := p.activeCancel
	p.activeCancel = nil
	p.mu.Unlock()
	return func() {
		if cancel != nil {
			cancel()
		}
		p.signal()
	}
}

// cancelSelection invalidates pending preview identities and detaches the active
// lookup. Its returned effect must run after releasing the Desktop UI boundary.
func (p *desktopPreview) cancelSelection() func() {
	p.mu.Lock()
	var cancel context.CancelFunc
	if !p.closed {
		p.selectedID = 0
		p.visible = false
		p.requestID++
		p.version++
		p.completedID = 0
		cancel = p.activeCancel
		p.activeCancel = nil
	}
	p.mu.Unlock()
	return func() {
		if cancel != nil {
			cancel()
		}
		p.signal()
	}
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
	cancel := p.activeCancel
	p.activeCancel = nil
	if p.session != nil {
		p.retired = append(p.retired, p.session)
		p.session = nil
	}
	close(p.stop)
	p.mu.Unlock()
	return func() {
		if cancel != nil {
			cancel()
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
	identity := previewIdentity{repository: p.repository, repoGen: p.repoGen, imageID: p.selectedID, isVideo: p.isVideo, tier: previewTierForMedia(p.isVideo), requestID: p.requestID, version: p.version}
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
	return !p.closed && p.repository == identity.repository && p.repoGen == identity.repoGen && p.selectedID == identity.imageID && p.isVideo == identity.isVideo && p.visible && identity.tier == previewTierForMedia(identity.isVideo) && p.requestID == identity.requestID && p.version == identity.version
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
			<-p.wake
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
		result, err := p.lookup(ctx, session, service.PreviewRequest{ImageID: identity.imageID, Tier: identity.tier, IsVideo: identity.isVideo, RequestID: identity.requestID, Version: identity.version})
		cancel()
		p.mu.Lock()
		p.activeCancel = nil
		current := !p.closed && p.repository == identity.repository && p.repoGen == identity.repoGen && p.selectedID == identity.imageID && p.isVideo == identity.isVideo && p.visible && p.requestID == identity.requestID && p.version == identity.version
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

func (p *desktopPreview) publish(identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
	ack := make(chan struct{})
	update := func() {
		defer close(ack)
		if result.ImageID != 0 && (result.ImageID != identity.imageID || result.Tier != identity.tier || result.IsVideo != identity.isVideo || result.RequestID != identity.requestID || result.Version != identity.version) {
			return
		}
		p.desktop.applyPreviewOnUI(identity, result, err, state)
	}
	p.desktop.stateMu.Lock()
	closed, dispatcher := p.desktop.closed, p.desktop.dispatcher
	p.desktop.stateMu.Unlock()
	if closed {
		return
	}
	if dispatcher == nil {
		return
	}
	dispatcher.Dispatch(func() { p.desktop.runOnUI(update) })
	select {
	case <-ack:
	case <-p.stop:
	}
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
	if goos != "linux" {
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

func (d *Desktop) selectedAssetIsVideo() bool {
	if d.workspace == nil || d.selectedID <= 0 {
		return false
	}
	for _, asset := range d.workspace.Assets {
		if asset.ID == d.selectedID {
			return store.IsVideoFile(asset.FilePath)
		}
	}
	return false
}

func (d *Desktop) ensurePreviewBitmap() {
	if d.previewBitmap != nil {
		return
	}
	d.previewPixels = image.NewRGBA(image.Rect(0, 0, previewBitmapSide, previewBitmapSide))
	d.previewBitmap = ui.NewBitmap(d.previewPixels)
}

func (d *Desktop) clearPreviewBitmap() {
	if d.previewBitmap == nil || d.previewPixels == nil {
		return
	}
	clear(d.previewPixels.Pix)
	d.previewBitmap.Update(d.previewPixels)
}

func (d *Desktop) applyPreview(identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
	d.runOnUI(func() { d.applyPreviewOnUI(identity, result, err, state) })
}

func (d *Desktop) applyPreviewOnUI(identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
	d.stateMu.Lock()
	closed := d.closed
	d.stateMu.Unlock()
	if closed {
		return
	}
	isVideo := d.selectedAssetIsVideo()
	if d.preview != nil {
		d.preview.mu.Lock()
	}
	current := d.preview != nil && d.preview.matchesLocked(identity)
	if d.preview != nil {
		d.preview.mu.Unlock()
	}
	if !current || d.workspace == nil || d.workspace.Repository.Path != identity.repository || d.page != assetsPage || d.selectedID != identity.imageID || identity.isVideo != isVideo || identity.tier != previewTierForMedia(isVideo) {
		return
	}
	d.ensurePreviewBitmap()
	d.previewStatus = previewViewState{Kind: state}
	switch state {
	case previewViewReady:
		if result.Image == nil || d.previewBitmap == nil || d.previewPixels == nil {
			d.previewStatus = previewViewState{Kind: previewViewFailed}
			break
		}
		copyIntoPreview(d.previewPixels, result.Image)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewMiss:
		d.previewStatus.Text = "No cached preview is available. This view does not generate previews."
		clear(d.previewPixels.Pix)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewBusy:
		d.previewStatus.Text = "The cached preview is busy. Switch assets and return here to retry."
		clear(d.previewPixels.Pix)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewUnsupported:
		d.previewStatus.Text = "Cached previews are unavailable on this platform."
		clear(d.previewPixels.Pix)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewFailed:
		d.previewStatus.Text = "The cached preview could not be read."
		clear(d.previewPixels.Pix)
		d.previewBitmap.Update(d.previewPixels)
	case previewViewIdle:
		d.previewStatus.Text = ""
	}
}

func copyIntoPreview(dst *image.RGBA, src image.Image) {
	clear(dst.Pix)
	bounds := src.Bounds()
	if bounds.Empty() {
		return
	}
	scale := math.Min(float64(dst.Bounds().Dx())/float64(bounds.Dx()), float64(dst.Bounds().Dy())/float64(bounds.Dy()))
	w := max(1, int(math.Round(float64(bounds.Dx())*scale)))
	h := max(1, int(math.Round(float64(bounds.Dy())*scale)))
	dx := (dst.Bounds().Dx() - w) / 2
	dy := (dst.Bounds().Dy() - h) / 2
	xdraw.BiLinear.Scale(dst, image.Rect(dx, dy, dx+w, dy+h), src, bounds, draw.Src, nil)
}
