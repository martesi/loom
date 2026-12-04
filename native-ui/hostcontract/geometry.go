// Package hostcontract defines the standalone geometry boundary for a native
// canvas host. It does not connect a renderer or persist workspace state.
package hostcontract

import (
	"errors"
	"math"
)

const boundsTolerance = 1e-3

var errInvalidGeometry = errors.New("invalid or unsupported host geometry")

type Point struct {
	X float64
	Y float64
}

type Rect struct {
	X float64
	Y float64
	W float64
	H float64
}

type Camera struct {
	Pan  Point
	Zoom float64
}

// HostChainPreconditions are facts the caller must verify for the host and
// every ancestor between the window and the host. MyGo exposes transformed element bounds,
// but equal rectangles cannot prove the absence of bounds-preserving
// transforms (such as a centered 180-degree rotation) or ancestor scrolling.
// Do not set either field true based on rectangle comparison alone.
type HostChainPreconditions struct {
	Untransformed bool
	Unscrolled    bool
}

// Viewport is a host rectangle in window DIPs. Its geometry can detect many
// unsupported coordinate spaces, but its caller must also supply verified
// ancestor preconditions because some transforms and scrolling preserve the
// host's measured rectangle.
type Viewport struct{ bounds Rect }

func NewViewport(handleLayout, elementLayout, visual Rect, chain HostChainPreconditions) (Viewport, error) {
	if !validRect(handleLayout) || !validRect(elementLayout) || !validRect(visual) ||
		!sameRect(handleLayout, elementLayout) || !sameRect(handleLayout, visual) ||
		!chain.Untransformed || !chain.Unscrolled {
		return Viewport{}, errInvalidGeometry
	}
	return Viewport{bounds: handleLayout}, nil
}

func (v Viewport) Bounds() Rect { return v.bounds }

// ContainsWindow reports membership in the viewport's half-open window-DIP
// rectangle. The right and bottom edges are outside, matching pixel bounds.
func (v Viewport) ContainsWindow(point Point) bool {
	return validRect(v.bounds) && finite(point.X) && finite(point.Y) &&
		point.X >= v.bounds.X && point.Y >= v.bounds.Y &&
		point.X < v.bounds.X+v.bounds.W && point.Y < v.bounds.Y+v.bounds.H
}

// ToWorld converts a window-DIP point to canvas coordinates. The camera maps
// world points to viewport origin + pan + zoom*world.
func (v Viewport) ToWorld(camera Camera, window Point) (Point, bool) {
	if !validRect(v.bounds) || !validCamera(camera) || !finite(window.X) || !finite(window.Y) {
		return Point{}, false
	}
	world := Point{
		X: (window.X - v.bounds.X - camera.Pan.X) / camera.Zoom,
		Y: (window.Y - v.bounds.Y - camera.Pan.Y) / camera.Zoom,
	}
	return world, finite(world.X) && finite(world.Y)
}

func (v Viewport) ToWindow(camera Camera, world Point) (Point, bool) {
	if !validRect(v.bounds) || !validCamera(camera) || !finite(world.X) || !finite(world.Y) {
		return Point{}, false
	}
	window := Point{
		X: v.bounds.X + camera.Pan.X + camera.Zoom*world.X,
		Y: v.bounds.Y + camera.Pan.Y + camera.Zoom*world.Y,
	}
	return window, finite(window.X) && finite(window.Y)
}

func (v Viewport) VisibleWorld(camera Camera) (Rect, bool) {
	if !validRect(v.bounds) || !validCamera(camera) {
		return Rect{}, false
	}
	visible := Rect{
		X: -camera.Pan.X / camera.Zoom,
		Y: -camera.Pan.Y / camera.Zoom,
		W: v.bounds.W / camera.Zoom,
		H: v.bounds.H / camera.Zoom,
	}
	return visible, validRect(visible)
}

func (r Rect) Intersects(other Rect) bool {
	return validRect(r) && validRect(other) &&
		r.X < other.X+other.W && other.X < r.X+r.W &&
		r.Y < other.Y+other.H && other.Y < r.Y+r.H
}

func validCamera(camera Camera) bool {
	return finite(camera.Pan.X) && finite(camera.Pan.Y) && finite(camera.Zoom) && camera.Zoom > 0
}

func validRect(rect Rect) bool {
	return finite(rect.X) && finite(rect.Y) && finite(rect.W) && finite(rect.H) && rect.W > 0 && rect.H > 0 &&
		finite(rect.X+rect.W) && finite(rect.Y+rect.H)
}

func sameRect(a, b Rect) bool {
	return close(a.X, b.X) && close(a.Y, b.Y) && close(a.W, b.W) && close(a.H, b.H)
}

func close(a, b float64) bool { return math.Abs(a-b) <= boundsTolerance }

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
