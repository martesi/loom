package service

import (
	"context"
	"image"
	"image/draw"
	"sync"
	"time"
)

const (
	lightboxReopenTTL      = 1500 * time.Millisecond
	maxLightboxReopenBytes = 96 << 20
)

type lightboxOriginalKey struct {
	id  int64
	row previewSnapshotRow
}

type lightboxOriginalCache struct {
	mu         sync.Mutex
	key        lightboxOriginalKey
	pixels     *image.RGBA
	picker     bool
	generation uint64
	timer      *time.Timer
}

func (c *lightboxOriginalCache) selectSource(ctx context.Context, key lightboxOriginalKey) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() == nil && c.key != key {
		c.resetLocked()
		c.key = key
	}
	return c.generation
}

func (c *lightboxOriginalCache) reuse(generation uint64, picker bool) *image.RGBA {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation == generation && picker == c.picker {
		return c.pixels
	}
	return nil
}

func (c *lightboxOriginalCache) remember(generation uint64, picker bool, pixels *image.RGBA) {
	if pixels == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation == generation {
		c.stopTimerLocked()
		c.generation++
		c.pixels, c.picker = pixels, picker
	}
}

func (c *lightboxOriginalCache) discard(generation uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation != generation {
		return false
	}
	c.resetLocked()
	return true
}

func (c *lightboxOriginalCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resetLocked()
}

func (c *lightboxOriginalCache) park(ttl time.Duration, onIdle func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++ // Fence a decode still finishing after dismiss.
	c.stopTimerLocked()
	generation := c.generation
	c.timer = time.AfterFunc(ttl, func() {
		if c.discard(generation) && onIdle != nil {
			onIdle()
		}
	})
}

func (c *lightboxOriginalCache) stopTimerLocked() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

func (c *lightboxOriginalCache) resetLocked() {
	c.generation++
	c.stopTimerLocked()
	c.key, c.pixels = lightboxOriginalKey{}, nil
}

// ParkLightboxOriginal keeps only the last verified still for an immediate
// reopen. The timer drops the reference even if the desktop stays idle,
// then runs onIdle outside the cache lock.
func (s *PreviewSession) ParkLightboxOriginal(onIdle func()) {
	s.inner.lightboxOriginals.park(lightboxReopenTTL, onIdle)
}

// Match MyGo's premultiplication and layout before presenting a still. The
// display and reopen cache can then share the same original-sized buffer.
func lightboxReopenRGBA(img image.Image) *image.RGBA {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w > maxLightboxReopenBytes/4/h {
		return nil
	}
	if rgba, ok := img.(*image.RGBA); ok && b.Min == (image.Point{}) && rgba.Stride == w*4 && cap(rgba.Pix) <= maxLightboxReopenBytes {
		return rgba
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	return rgba
}
