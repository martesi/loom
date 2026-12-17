package nativeui

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"time"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const canvasModeIdleDelay = 150 * time.Millisecond

type canvasModeInputs struct {
	path                       string
	generation                 uint64
	source, target             string
	sourceWidth, sourceSpacing float64
	width, spacing             float64
	overview                   bool
	hostWidth, hostHeight      float64
}

func (in canvasModeInputs) packingKey() canvasModeInputs {
	if !in.overview {
		in.hostWidth, in.hostHeight = 0, 0
	}
	return in
}

type canvasModePlan struct {
	width                   float64
	boxes                   []chronolayout.Box
	expected, before, after []service.GeometryUpdate
}

func planCanvasMode(ctx context.Context, snapshot *service.LayoutSnapshot, in canvasModeInputs, restoredMode restoredCanvasPose, retry bool, calculate modeLayoutCalculator) (*canvasModePlan, error) {
	if calculate == nil {
		calculate = func(snapshot *service.LayoutSnapshot, mode string, width, spacing float64) ([]chronolayout.Box, error) {
			return layoutCanvasModeContext(ctx, snapshot, mode, width, spacing)
		}
	}
	width := in.width
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	boxes, err := calculate(snapshot, in.target, width, in.spacing)
	if err != nil {
		return nil, fmt.Errorf("build %s canvas layout: %w", in.target, err)
	}
	// Automatic View can widen a board too tall at minimum zoom.
	if in.overview && len(boxes) > 0 {
		bounds, err := validLayoutBoxBounds(boxes)
		if err != nil {
			return nil, fmt.Errorf("measure canvas overview: %w", err)
		}
		if wider := overviewPackingWidth(width, bounds.bottom-bounds.top, in.hostWidth, in.hostHeight); wider > width {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			width = wider
			boxes, err = calculate(snapshot, in.target, width, in.spacing)
			if err != nil {
				return nil, fmt.Errorf("pack wide canvas overview: %w", err)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	expected, before, after, err := modeGeometrySnapshots(ctx, snapshot, in.source, in.target, boxes, in.sourceWidth, in.sourceSpacing, restoredMode, retry)
	if err != nil {
		return nil, fmt.Errorf("build displayed canvas geometry: %w", err)
	}
	return &canvasModePlan{width, boxes, expected, before, after}, nil
}

type canvasModePrecompute struct {
	mu      sync.Mutex
	timer   *time.Timer
	job     *canvasModePreparation
	running bool
}

type canvasModePreparation struct {
	inputs       canvasModeInputs
	snapshot     *service.LayoutSnapshot // Immutable workspace snapshot.
	restored     restoredCanvasPose
	ctx          context.Context
	cancel       context.CancelFunc
	done         chan struct{}
	due, started bool
	plan         *canvasModePlan
	build        modeLayoutCalculator
}

func (p *canvasModePrecompute) invalidateLocked() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.job != nil {
		p.job.cancel()
		p.job = nil
	}
}

func (p *canvasModePrecompute) invalidate() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.invalidateLocked()
}

func (p *canvasModePrecompute) schedule(inputs canvasModeInputs, snapshot *service.LayoutSnapshot, restored restoredCanvasPose, delay time.Duration, build modeLayoutCalculator) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if job := p.job; job != nil && job.inputs.packingKey() == inputs.packingKey() &&
		job.snapshot == snapshot && sameRestoredCanvasPose(job.restored, restored) {
		return
	}
	p.invalidateLocked()
	ctx, cancel := context.WithCancel(context.Background())
	restored.edit = maps.Clone(restored.edit)
	job := &canvasModePreparation{inputs: inputs, snapshot: snapshot, restored: restored, ctx: ctx, cancel: cancel, done: make(chan struct{}), build: build}
	p.job = job
	p.timer = time.AfterFunc(delay, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.job == job {
			p.timer = nil
			job.due = true
			p.startLocked()
		}
	})
}

func (p *canvasModePrecompute) startLocked() {
	job := p.job
	if p.running || job == nil || !job.due || job.started {
		return
	}
	p.running, job.started = true, true
	go func() {
		prepared, err := planCanvasMode(job.ctx, job.snapshot, job.inputs, job.restored, false, job.build)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.running = false
		if err == nil && p.job == job {
			job.plan = prepared
		}
		close(job.done)
		p.startLocked()
	}()
}

// take runs on the command owner, after the click reads authoritative state.
// Adopt a matching ongoing calculation rather than run two identical solves.
// A click before the idle job starts uses today's synchronous calculation.
func (p *canvasModePrecompute) take(inputs canvasModeInputs, snapshot *service.LayoutSnapshot, restore restoredCanvasPose) *canvasModePlan {
	p.mu.Lock()
	job := p.job
	if job == nil || !job.started || job.inputs.packingKey() != inputs.packingKey() ||
		!sameRestoredCanvasPose(job.restored, restore) || !sameCanvasModeSnapshot(job.snapshot, snapshot) {
		p.invalidateLocked()
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()
	select {
	case <-job.done:
	case <-job.ctx.Done():
		return nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job != job {
		return nil
	}
	plan := job.plan
	p.invalidateLocked()
	return plan
}

func sameRestoredCanvasPose(a, b restoredCanvasPose) bool {
	return a.view == b.view && maps.Equal(a.edit, b.edit)
}

func sameCanvasModeSnapshot(a, b *service.LayoutSnapshot) bool {
	if a == nil || b == nil || a.Revision != b.Revision || len(a.Images) != len(b.Images) || len(a.Relationships) != len(b.Relationships) {
		return false
	}
	for i, image := range a.Images {
		other := b.Images[i]
		if image.ID != other.ID || !sameModeGeometry(image.Geometry, other.Geometry) {
			return false
		}
	}
	for i, rel := range a.Relationships {
		other := b.Relationships[i]
		if rel.ID != other.ID || rel.SourceImageID != other.SourceImageID || rel.DerivedImageID != other.DerivedImageID ||
			rel.PairingOrder != other.PairingOrder {
			return false
		}
	}
	return true
}

// Called after the UI commits a new Canvas snapshot, packing setting, or host
// arrangement. The worker only sees read-only inputs, never widgets or SQL.
func (d *Desktop) scheduleCanvasModePrecomputeOnUI() {
	// Never interfere with a transition which can adopt the current job.
	if d.modeCommandID != 0 {
		return
	}
	d.stateMu.Lock()
	generation := d.generation
	d.stateMu.Unlock()
	if !d.canChangeCanvasModeOnUI() || d.modeLayoutCalculate != nil || d.workspace.Canvas.Layout == nil ||
		d.workspace.Canvas.Layout.Revision == "" || d.modeRetry.appliesTo(d.workspace.Repository.Path, generation) {
		d.cancelCanvasModePrecomputeOnUI()
		return
	}
	w := d.workspace
	bounds := d.canvasHost.Bounds()
	fallback := float64(bounds.W) / w.Viewport.Zoom
	source := normalizeCanvasMode(w.Mode)
	target := string(workspaceToolbarView)
	if source == target {
		target = string(workspaceToolbarEdit)
	}
	width, err := resolveModeLayoutWidth(target, w.LayoutWidthSetting, fallback)
	if err != nil {
		d.cancelCanvasModePrecomputeOnUI()
		return
	}
	// Check the sampled/committed width without sampling or mutating the
	// mounted workspace from this speculative path.
	sourceWidth := fallback
	if validModeLayoutWidth(w.CanvasLayoutWidth) {
		sourceWidth = w.CanvasLayoutWidth
	} else if validModeLayoutWidth(w.SampledCanvasLayoutWidth) {
		sourceWidth = w.SampledCanvasLayoutWidth
	} else if width, err := resolveModeLayoutWidth(string(workspaceToolbarEdit), "", fallback); err == nil {
		sourceWidth = width
	}
	if !validModeLayoutWidth(sourceWidth) {
		d.cancelCanvasModePrecomputeOnUI()
		return
	}
	spacing := w.ConfiguredGroupSpacing
	if !finiteCanvasValue(spacing) || spacing <= 0 {
		spacing = arrangeDefaultGroupSpacing
	}
	_, explicit := parsePositiveCanvasWidth(w.LayoutWidthSetting)
	inputs := canvasModeInputs{
		path: w.Repository.Path, generation: generation, source: source, target: target,
		sourceWidth: sourceWidth, sourceSpacing: workspaceCanvasGroupSpacing(w), width: width, spacing: spacing,
		overview:  target == string(workspaceToolbarView) && !explicit,
		hostWidth: float64(bounds.W), hostHeight: float64(bounds.H),
	}
	d.modePrecompute.schedule(inputs, w.Canvas.Layout, w.restoredCanvasPoseForMode(source), canvasModeIdleDelay, nil)
}

func (d *Desktop) cancelCanvasModePrecomputeOnUI() {
	d.modePrecompute.invalidate()
}
