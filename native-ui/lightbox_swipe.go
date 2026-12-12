package nativeui

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	lightboxSwipeIntent   = 30
	lightboxSwipeDuration = 500 * time.Millisecond
	lightboxWheelGap      = 300 * time.Millisecond
)

type lightboxSwipe struct {
	press          bool
	startX, startY float32
	draggingSince  time.Time
	dragOffset     float32
	wheelAt        time.Time
	wheelIntent    float64
	wheelOffset    float64
	wheeling       bool
	wheelLocked    bool
}

func (s *lightboxSwipe) resetPointer() {
	s.press = false
	s.draggingSince = time.Time{}
	s.dragOffset = 0
}

func (s *lightboxSwipe) resetWheel() {
	s.wheelAt = time.Time{}
	s.wheeling, s.wheelLocked = false, false
	s.wheelIntent, s.wheelOffset = 0, 0
}

// Interrupted gestures must start over. Keep a completed trackpad
// swipe locked until its remaining packets stop.
func (s *lightboxSwipe) resetUnfinished() {
	s.resetPointer()
	if !s.wheelLocked {
		s.resetWheel()
	}
}

func (s *lightboxState) zoomAtCenter(target float64) {
	before := s.camera.zoom
	s.camera.changeZoom(target, 0, 0)
	if s.camera.zoom != before {
		s.swipe.resetUnfinished()
	}
}

// Wails' carousel starts after horizontal intent, commits a quick or
// long drag on release, and treats trackpad motion as one gesture.
func (s *lightboxSwipe) input(event surfaceInput, width float32) (step int, handled bool) {
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	switch event.Kind {
	case ui.InputPointerDown:
		if event.Button != 0 {
			return 0, false
		}
		s.resetPointer()
		s.press, s.startX, s.startY = true, event.X, event.Y
		return 0, true
	case inputPointerMove:
		if !s.press {
			return 0, false
		}
		dx, dy := math.Abs(float64(event.X-s.startX)), math.Abs(float64(event.Y-s.startY))
		if s.draggingSince.IsZero() {
			if dx > lightboxSwipeIntent && dx > dy {
				s.startX = event.X
				s.draggingSince = event.Time
			}
		} else {
			s.dragOffset = event.X - s.startX
		}
		return 0, true
	case ui.InputPointerUp:
		if !s.press || event.Button != 0 {
			return 0, false
		}
		started := s.draggingSince
		s.resetPointer()
		dx := float64(event.X - s.startX)
		distance := math.Abs(dx)
		if !event.Canceled && !started.IsZero() &&
			(distance > 0.3*float64(width) || distance > 5 && event.Time.Sub(started) < lightboxSwipeDuration) {
			return lightboxSwipeDirection(dx), true
		}
		return 0, true
	case inputScroll:
		dx, dy := float64(event.DX), float64(event.DY)
		if event.Mods&ui.Ctrl != 0 || dx == 0 || math.Abs(dy) > math.Abs(dx) {
			return 0, false
		}
		gap := lightboxSwipeDuration
		if s.wheelLocked {
			gap = lightboxWheelGap
		} else if s.wheeling {
			gap *= 2
		}
		if event.Time.Sub(s.wheelAt) > gap {
			s.resetWheel()
		}
		s.wheelAt = event.Time
		if event.Momentum || s.wheelLocked || s.press {
			return 0, true
		}
		if !s.wheeling {
			s.wheelIntent += dx
			s.wheeling = math.Abs(s.wheelIntent) > lightboxSwipeIntent
			return 0, true
		}
		s.wheelOffset -= dx
		if math.Abs(s.wheelOffset) > 0.2*float64(width) {
			s.wheelLocked = true
			return lightboxSwipeDirection(s.wheelOffset), true
		}
		return 0, true
	}
	return 0, false
}

func (s *lightboxSwipe) paintOffset(p *ui.Painter) float32 {
	if s.press {
		return s.dragOffset
	}
	if !s.wheeling || s.wheelLocked || s.wheelOffset == 0 {
		return 0
	}
	// An incomplete trackpad swipe has no release event. Redraw once
	// when the carousel's inactivity window closes, with no offset.
	remaining := s.wheelAt.Add(2 * lightboxSwipeDuration).Sub(p.Now())
	if remaining <= 0 {
		return 0
	}
	p.RepaintAfter(remaining)
	return float32(s.wheelOffset)
}

func lightboxSwipeDirection(offset float64) int {
	if offset < 0 {
		return 1
	}
	return -1
}

func (d *Desktop) lightboxStageInput(s *lightboxState, event surfaceInput) (handled bool) {
	d.runOnUI(func() {
		if d.lightbox != s || s.bitmap == nil {
			return
		}
		zoomBefore := s.camera.zoom
		if handled = s.camera.input(event); handled {
			// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
			if zoomBefore != s.camera.zoom || s.camera.zoom > 1 ||
				event.Kind == inputZoom || event.Kind == ui.InputPointerDown {
				s.swipe.resetUnfinished()
			}
			return
		}
		if s.camera.zoom != 1 || len(s.position.deck) < 2 {
			return
		}
		var step int
		step, handled = s.swipe.input(event, s.camera.viewport.W)
		if step != 0 {
			d.stepLightboxOnUI(step)
		}
	})
	return handled
}
