package service

import (
	"context"
	"image"
	"image/color"
	"testing"
	"time"
)

func TestLightboxOriginalCacheDropsOneBufferOnSelectionAndIdle(t *testing.T) {
	var cache lightboxOriginalCache
	t.Cleanup(cache.clear)
	a, b := lightboxOriginalKey{id: 1}, lightboxOriginalKey{id: 2}
	pixels := image.NewRGBA(image.Rect(0, 0, 3, 2))
	gen := cache.selectSource(t.Context(), a)
	cache.remember(gen, false, pixels)
	if got := cache.reuse(cache.selectSource(t.Context(), a), false); got != pixels {
		t.Fatal("same selection did not share exactly one buffer")
	}
	if got := cache.reuse(cache.selectSource(t.Context(), a), true); got != nil {
		t.Fatal("an ordinary still was reused as an owned Picker Copy")
	}
	gen = cache.selectSource(t.Context(), a)
	cache.park(time.Hour, nil)
	if got := cache.reuse(gen, false); got != nil {
		t.Fatal("a retired request accessed the parked selection")
	}
	if got := cache.reuse(cache.selectSource(t.Context(), a), false); got != pixels {
		t.Fatal("immediate reopen lost the parked original")
	}
	gen = cache.selectSource(t.Context(), a)
	next := cache.selectSource(t.Context(), b)
	cache.remember(gen, false, pixels)
	if got := cache.reuse(next, false); got != nil {
		t.Fatal("late A request repopulated the cache under B")
	}
	cache.remember(next, false, pixels)
	idle := make(chan struct{})
	cache.park(15*time.Millisecond, func() { close(idle) })
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	cache.selectSource(canceled, a) // A canceled worker must not reset B's idle timer.
	select {
	case <-idle:
		cache.mu.Lock()
		released := cache.pixels == nil && cache.timer == nil
		cache.mu.Unlock()
		if !released {
			t.Fatal("idle callback ran before releasing the original")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("late canceled selection disabled idle retirement")
	}
}

func TestLightboxReopenRGBAUsesRendererLayoutWithinByteBudget(t *testing.T) {
	shared := image.NewRGBA(image.Rect(0, 0, 2, 3))
	if got := lightboxReopenRGBA(shared); got != shared {
		t.Fatal("a display-ready buffer was copied")
	}
	bounds := image.Rect(4, 7, 6, 10)
	img := image.NewNRGBA(bounds)
	img.SetNRGBA(4, 7, color.NRGBA{R: 220, G: 50, B: 18, A: 127})
	got := lightboxReopenRGBA(img)
	if got == nil || got.Bounds() != shared.Bounds() || got.RGBAAt(0, 0) != color.RGBAModel.Convert(img.At(4, 7)) {
		t.Fatalf("premultiplied renderer layout or source alpha changed: %v", got)
	}
	oversized := &image.RGBA{Rect: image.Rect(0, 0, 6000, 4200)}
	if got := lightboxReopenRGBA(oversized); got != nil {
		t.Fatal("oversized image reached allocation")
	}
}
