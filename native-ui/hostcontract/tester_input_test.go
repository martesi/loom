package hostcontract

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTesterInputUsesTargetLocalCoordinatesCaptureAndTopmostHit(t *testing.T) {
	var host ui.Element
	var bounds Rect
	var rootEvents, lowerEvents, upperEvents []ui.PointerEvent
	var selected string
	upperMovedOutside := false
	view := func() {
		root := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Ref(&host).OnPointer(func(event ui.PointerEvent) {
			rootEvents = append(rootEvents, event)
		})

		root.Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(40), s.Top(30), s.Width(100), s.Height(80)).OnPointer(func(event ui.PointerEvent) {
				lowerEvents = append(lowerEvents, event)
			})
			ui.Box().Style(s.Position(s.Absolute), s.Left(40), s.Top(30), s.Width(100), s.Height(80)).Focusable().OnPointer(func(event ui.PointerEvent) {
				upperEvents = append(upperEvents, event)
				switch event.Kind {
				case ui.PointerPress:
					upperMovedOutside = false
				case ui.PointerMove:
					upperMovedOutside = event.X < 0 || event.X > 100 || event.Y < 0 || event.Y > 80
				case ui.PointerRelease:
					if !(event.Kind == ui.PointerCancel) && !upperMovedOutside && event.X >= 0 && event.X <= 100 && event.Y >= 0 && event.Y <= 80 {
						selected = "top"
					}
				}
			})
		})
	}
	tester := ui.NewTester(view, 500, 400)
	tester.SetInsets(14, 10, 20, 24)
	tester.Frame()
	bounds = fromUIRect(host.Bounds())

	windowPoint := func(x, y float32) (float32, float32) {
		return float32(bounds.X) + x, float32(bounds.Y) + y
	}
	x, y := windowPoint(50, 40)
	tester.ClickAt(ui.Point{X: x, Y: y})
	if selected != "top" {
		t.Fatalf("overlap selection = %q, want topmost element", selected)
	}
	if len(lowerEvents) != 0 || len(upperEvents) < 2 || len(rootEvents) != 0 {
		t.Fatalf("overlap dispatch lower=%d upper=%d parent=%d; want topmost only with no pointer bubbling", len(lowerEvents), len(upperEvents), len(rootEvents))
	}
	var pointerEvents int
	for _, event := range upperEvents {
		if event.Kind != ui.PointerPress && event.Kind != ui.PointerRelease {
			continue
		}
		pointerEvents++
		if event.X != 10 || event.Y != 10 {
			t.Fatalf("target-local pointer = (%g,%g), want (10,10)", event.X, event.Y)
		}
	}
	if pointerEvents != 2 {
		t.Fatalf("pointer dispatch count = %d, want down and up", pointerEvents)
	}

	selected = ""
	upperEvents = nil
	x, y = windowPoint(50, 40)
	tester.Press(ui.Point{X: x, Y: y}, 0)
	outsideX, outsideY := windowPoint(float32(bounds.W+30), float32(bounds.H+30))
	tester.MoveTo(ui.Point{X: outsideX, Y: outsideY})
	tester.Release(ui.Point{X: outsideX, Y: outsideY})
	if len(upperEvents) < 3 || upperEvents[len(upperEvents)-1].Kind != ui.PointerRelease {
		t.Fatalf("captured drag events = %+v; want pointer release after leaving bounds", upperEvents)
	}
	last := upperEvents[len(upperEvents)-1]
	if last.X <= 100 || last.Y <= 80 || selected != "" {
		t.Fatalf("outside release = (%g,%g), selection=%q; want captured local coordinates outside and no selection", last.X, last.Y, selected)
	}

	upperEvents = nil
	x, y = windowPoint(50, 40)
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.CancelPress()
	if len(upperEvents) < 2 || upperEvents[len(upperEvents)-1].Kind != ui.PointerCancel || selected != "" {
		t.Fatalf("canceled press events=%+v selection=%q; want canceled release and no selection", upperEvents, selected)
	}
}

func TestTesterClipsFocusTargetsAtEveryViewportEdge(t *testing.T) {
	// This contract covers pointer targeting and focus after a visible edge
	// control is clicked. It does not claim to constrain MyGo's Tab traversal
	// across the host's descendants.
	var host ui.Element
	var bounds Rect
	clicked := map[string]int{}
	view := func() {
		root := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Ref(&host)

		root.Children(func() {
			ui.Button("north").Style(s.Position(s.Absolute), s.Left(func() float32 { return host.Size().Get().Width/2 - 20 }), s.Top(-10), s.Width(40), s.Height(40)).OnClick(func() { clicked["north"]++ })
			ui.Button("east").Style(s.Position(s.Absolute), s.Left(func() float32 { return host.Size().Get().Width - 30 }), s.Top(func() float32 { return host.Size().Get().Height/2 - 20 }), s.Width(40), s.Height(40)).OnClick(func() { clicked["east"]++ })
			ui.Button("south").Style(s.Position(s.Absolute), s.Left(func() float32 { return host.Size().Get().Width/2 - 20 }), s.Top(func() float32 { return host.Size().Get().Height - 30 }), s.Width(40), s.Height(40)).OnClick(func() { clicked["south"]++ })
			ui.Button("west").Style(s.Position(s.Absolute), s.Left(-10), s.Top(func() float32 { return host.Size().Get().Height/2 - 20 }), s.Width(40), s.Height(40)).OnClick(func() { clicked["west"]++ })
		})
	}
	tester := ui.NewTester(view, 500, 400)
	tester.SetInsets(14, 10, 20, 24)
	tester.Frame()
	bounds = fromUIRect(host.Bounds())
	width, height := float32(bounds.W), float32(bounds.H)

	inside := []struct {
		name string
		x, y float32
	}{
		{name: "north", x: width / 2, y: 5},
		{name: "east", x: width - 5, y: height / 2},
		{name: "south", x: width / 2, y: height - 5},
		{name: "west", x: 5, y: height / 2},
	}
	for _, point := range inside {
		tester.ClickAt(ui.Point{X: float32(bounds.X) + point.x, Y: float32(bounds.Y) + point.y})
		if clicked[point.name] != 1 {
			t.Fatalf("%s edge click count = %d, want 1", point.name, clicked[point.name])
		}
		if !tester.Focused(point.name) {
			t.Fatalf("focus did not reach %s edge control", point.name)
		}
	}
	outside := []Point{
		{X: bounds.X + float64(width/2), Y: bounds.Y - 5},
		{X: bounds.X + float64(width) + 5, Y: bounds.Y + float64(height/2)},
		{X: bounds.X + float64(width/2), Y: bounds.Y + float64(height) + 5},
		{X: bounds.X - 5, Y: bounds.Y + float64(height/2)},
	}
	for _, point := range outside {
		tester.ClickAt(ui.Point{X: float32(point.X), Y: float32(point.Y)})
	}
	for name, count := range clicked {
		if count != 1 {
			t.Fatalf("outside clipped clicks changed %s count to %d", name, count)
		}
	}
}

func TestTesterPanAndPinchDoNotSelect(t *testing.T) {
	var host ui.Element
	owner := gestureOwner{camera: Camera{Zoom: 1}}
	var rootEvents, forwardedEvents []ui.PointerEvent
	var zoomAt ui.Point
	view := func() {
		root := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Ref(&host).
			OnPointer(func(event ui.PointerEvent) { rootEvents = append(rootEvents, event) })
		root.Children(func() {
			child := ui.Box().Style(s.Position(s.Absolute), s.Left(40), s.Top(30), s.Width(100), s.Height(80))
			forward := func(x, y float32) ui.Point {
				at, ok := ForwardPointToHost(ui.Point{X: x, Y: y}, root.LayoutBounds(), child.LayoutBounds())
				if !ok {
					t.Errorf("could not forward child input (%g,%g)", x, y)
				}
				return at
			}
			child.OnPointer(func(event ui.PointerEvent) {
				at := forward(event.X, event.Y)
				event.X, event.Y = at.X, at.Y
				forwardedEvents = append(forwardedEvents, event)
				owner.handle(event)
			})
			child.OnPinch(func(pinch ui.Pinch) {
				zoomAt = forward(pinch.X, pinch.Y)
				owner.camera.Zoom *= float64(pinch.Scale)
			})
		})
	}

	tester := ui.NewTester(view, 500, 400)
	tester.SetInsets(14, 10, 20, 24)
	tester.Frame()
	tester.Frame() // Child and host LayoutBounds are from the committed frame.
	startX, startY := float32(24+50), float32(14+40)
	tester.Press(ui.Point{X: startX, Y: startY}, 0)
	tester.MoveTo(ui.Point{X: 24 + 200, Y: 14 + 150}) // Outside the child, inside the host.
	tester.Release(ui.Point{X: 24 + 200, Y: 14 + 150})
	if owner.camera.Pan != (Point{X: 150, Y: 110}) || owner.selected != 0 {
		t.Fatalf("child drag pan=%+v selected=%d; want forwarded host delta without selection", owner.camera.Pan, owner.selected)
	}
	tester.Pinch(ui.Point{X: startX, Y: startY}, 1.5)
	if owner.camera.Zoom != 1.5 || owner.selected != 0 {
		t.Fatalf("child pinch zoom=%g selected=%d; want zoom without selection", owner.camera.Zoom, owner.selected)
	}

	tester.Press(ui.Point{X: startX, Y: startY}, 0)
	bad := Rect{X: 24, Y: 14, W: 0, H: 0}
	if _, err := flatViewport(bad, bad, bad); err == nil {
		t.Fatal("zero viewport unexpectedly remained valid during a child gesture")
	}
	owner.invalidateViewport()
	tester.CancelPress()
	if owner.selected != 0 {
		t.Fatalf("canceled child press selected %d items", owner.selected)
	}
	if len(rootEvents) != 0 {
		t.Fatalf("child input bubbled to host: %+v", rootEvents)
	}
	var down, outsideMove, outsideUp, canceledUp bool
	zoom := zoomAt == (ui.Point{X: 50, Y: 40})
	for _, event := range forwardedEvents {
		switch event.Kind {
		case ui.PointerPress:
			down = down || event.X == 50 && event.Y == 40
		case ui.PointerMove:
			outsideMove = outsideMove || event.X == 200 && event.Y == 150
		case ui.PointerRelease:
			outsideUp = outsideUp || event.X == 200 && event.Y == 150
		case ui.PointerCancel:
			canceledUp = true
		}
	}
	if !down || !outsideMove || !outsideUp || !zoom || !canceledUp {
		t.Fatalf("forwarded child host events missing gesture stages: down=%t move=%t up=%t zoom=%t cancel=%t events=%+v", down, outsideMove, outsideUp, zoom, canceledUp, forwardedEvents)
	}
}

type gestureOwner struct {
	camera   Camera
	selected int
	pointer  Point
	dragging bool
	moved    bool
}

func (owner *gestureOwner) handle(event ui.PointerEvent) {
	switch event.Kind {
	case ui.PointerPress:
		owner.pointer = Point{X: float64(event.X), Y: float64(event.Y)}
		owner.dragging, owner.moved = true, false
	case ui.PointerMove:
		if owner.dragging {
			owner.camera.Pan.X += float64(event.X) - owner.pointer.X
			owner.camera.Pan.Y += float64(event.Y) - owner.pointer.Y
			owner.pointer = Point{X: float64(event.X), Y: float64(event.Y)}
			owner.moved = true
		}
	case ui.PointerRelease, ui.PointerCancel:
		if owner.dragging && event.Kind == ui.PointerRelease && !owner.moved {
			owner.selected++
		}
		owner.dragging = false
	}
}

func (owner *gestureOwner) invalidateViewport() {
	owner.dragging = false
	owner.moved = false
}
