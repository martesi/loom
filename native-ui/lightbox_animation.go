package nativeui

import (
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type lightboxAnimation struct {
	frames  *service.PreviewAnimation
	cycle   time.Duration
	started time.Time
	shown   int
}

func (s *lightboxState) showAnimation(animation *service.PreviewAnimation) {
	s.animation = lightboxAnimation{frames: animation}
	if animation != nil {
		for _, frame := range animation.Frames {
			s.animation.cycle += frame.Delay
		}
	}
}

func (s *lightboxState) advanceAnimation(p *ui.Painter) {
	a := &s.animation
	if a.frames == nil || a.cycle <= 0 {
		return
	}
	now := p.Now()
	if a.started.IsZero() {
		a.started = now
	}
	elapsed := now.Sub(a.started)
	frames, loops := a.frames.Frames, a.frames.LoopCount
	next := len(frames) - 1
	if loops == 0 || elapsed/a.cycle < time.Duration(max(1, loops+1)) {
		remaining := elapsed % a.cycle
		for i, frame := range frames {
			if remaining < frame.Delay {
				next = i
				p.RepaintAfter(frame.Delay - remaining)
				break
			}
			remaining -= frame.Delay
		}
	}
	if next != a.shown {
		s.bitmap.Update(frames[next].Image)
		a.shown = next
	}
}
