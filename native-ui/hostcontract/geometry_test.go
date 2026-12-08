package hostcontract

import (
	"math"
	"testing"
)

func TestViewportCoordinateRoundTripAtOffsetsAndCameraStates(t *testing.T) {
	viewport, err := flatViewport(
		Rect{X: 23, Y: 11, W: 460, H: 370},
		Rect{X: 23, Y: 11, W: 460, H: 370},
		Rect{X: 23, Y: 11, W: 460, H: 370},
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, camera := range []Camera{{Zoom: 1}, {Pan: Point{X: 18, Y: -9}, Zoom: 1.5}, {Pan: Point{X: -42, Y: 71}, Zoom: 0.625}} {
		for _, world := range []Point{{X: 0, Y: 0}, {X: 83.25, Y: 129.5}, {X: -20, Y: 7}} {
			window, ok := viewport.ToWindow(camera, world)
			if !ok {
				t.Fatalf("ToWindow(%+v, %+v) rejected finite geometry", camera, world)
			}
			got, ok := viewport.ToWorld(camera, window)
			if !ok || math.Abs(got.X-world.X) > 1e-9 || math.Abs(got.Y-world.Y) > 1e-9 {
				t.Fatalf("round trip camera=%+v world=%+v window=%+v got=%+v ok=%t", camera, world, window, got, ok)
			}
		}
	}
}

func TestViewportCullingUsesVisibleWorldRectangle(t *testing.T) {
	viewport, err := flatViewport(Rect{X: 30, Y: 20, W: 300, H: 200}, Rect{X: 30, Y: 20, W: 300, H: 200}, Rect{X: 30, Y: 20, W: 300, H: 200})
	if err != nil {
		t.Fatal(err)
	}
	visible, ok := viewport.VisibleWorld(Camera{Pan: Point{X: -50, Y: 20}, Zoom: 2})
	if !ok || visible != (Rect{X: 25, Y: -10, W: 150, H: 100}) {
		t.Fatalf("visible world rect = %+v, ok=%t", visible, ok)
	}
	for _, tc := range []struct {
		name string
		rect Rect
		want bool
	}{
		{name: "inside", rect: Rect{X: 30, Y: 0, W: 20, H: 20}, want: true},
		{name: "crossing edge", rect: Rect{X: 170, Y: 10, W: 5, H: 5}, want: true},
		{name: "outside", rect: Rect{X: 200, Y: 0, W: 5, H: 5}},
		{name: "touching edge only", rect: Rect{X: 175, Y: 0, W: 5, H: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := visible.Intersects(tc.rect); got != tc.want {
				t.Fatalf("Intersects(%+v) = %t, want %t", tc.rect, got, tc.want)
			}
		})
	}
}

func TestNewViewportRejectsInvalidAndTransformedBounds(t *testing.T) {
	layout := Rect{X: 23, Y: 11, W: 460, H: 370}
	for _, tc := range []struct {
		name   string
		handle Rect
		layout Rect
		visual Rect
	}{
		{name: "translated ancestor", handle: layout, layout: layout, visual: Rect{X: 35, Y: 11, W: 460, H: 370}},
		{name: "scaled ancestor", handle: layout, layout: layout, visual: Rect{X: 23, Y: 11, W: 575, H: 462.5}},
		{name: "zero width", handle: Rect{X: 0, Y: 0, W: 0, H: 100}, layout: Rect{X: 0, Y: 0, W: 0, H: 100}, visual: Rect{X: 0, Y: 0, W: 0, H: 100}},
		{name: "zero height", handle: Rect{X: 0, Y: 0, W: 100, H: 0}, layout: Rect{X: 0, Y: 0, W: 100, H: 0}, visual: Rect{X: 0, Y: 0, W: 100, H: 0}},
		{name: "nan origin", handle: Rect{X: math.NaN(), Y: 0, W: 100, H: 100}, layout: Rect{X: math.NaN(), Y: 0, W: 100, H: 100}, visual: Rect{X: math.NaN(), Y: 0, W: 100, H: 100}},
		{name: "infinite size", handle: Rect{X: 0, Y: 0, W: math.Inf(1), H: 100}, layout: Rect{X: 0, Y: 0, W: math.Inf(1), H: 100}, visual: Rect{X: 0, Y: 0, W: math.Inf(1), H: 100}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := flatViewport(tc.handle, tc.layout, tc.visual); err == nil {
				t.Fatal("NewViewport accepted invalid or unsupported geometry")
			}
		})
	}
	if _, err := flatViewport(layout, layout, layout); err != nil {
		t.Fatalf("valid viewport rejected: %v", err)
	}
}

func TestNewViewportRequiresExplicitAncestorPreconditions(t *testing.T) {
	layout := Rect{X: 20, Y: 30, W: 400, H: 300}
	for _, tc := range []struct {
		name  string
		chain HostChainPreconditions
	}{
		{name: "bounds-preserving 180 degree rotation", chain: HostChainPreconditions{Unscrolled: true}},
		{name: "scrolled ancestor", chain: HostChainPreconditions{Untransformed: true}},
		{name: "both unverified", chain: HostChainPreconditions{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewViewport(layout, layout, layout, tc.chain); err == nil {
				t.Fatalf("accepted equal rectangles without verified host-chain preconditions: %+v", tc.chain)
			}
		})
	}
	if _, err := NewViewport(layout, layout, layout, HostChainPreconditions{Untransformed: true, Unscrolled: true}); err != nil {
		t.Fatalf("explicitly verified flat ancestors rejected: %v", err)
	}
}

func TestViewportRejectsInvalidCameraWithoutProducingNonFiniteCoordinates(t *testing.T) {
	valid := Rect{X: 10, Y: 20, W: 300, H: 200}
	viewport, err := flatViewport(valid, valid, valid)
	if err != nil {
		t.Fatal(err)
	}
	for _, camera := range []Camera{{Zoom: 0}, {Zoom: -1}, {Zoom: math.NaN()}, {Zoom: math.Inf(1)}, {Pan: Point{X: math.Inf(-1)}, Zoom: 1}} {
		if _, ok := viewport.ToWorld(camera, Point{X: 100, Y: 100}); ok {
			t.Fatalf("ToWorld accepted invalid camera %+v", camera)
		}
		if _, ok := viewport.VisibleWorld(camera); ok {
			t.Fatalf("VisibleWorld accepted invalid camera %+v", camera)
		}
	}
}

func flatViewport(handle, layout, visual Rect) (Viewport, error) {
	return NewViewport(handle, layout, visual, HostChainPreconditions{Untransformed: true, Unscrolled: true})
}
