package hostcontract

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTesterInputUsesTargetLocalCoordinatesCaptureAndTopmostHit(t *testing.T) {
	var host ui.Handle
	var bounds Rect
	var rootEvents, lowerEvents, upperEvents []ui.InputEvent
	var selected string
	upperMovedOutside := false
	view := func(c *ui.Context) {
		root := ui.Box(c).Fill().Clip().Bind(&host).HandleInput(func(event ui.InputEvent) bool {
			rootEvents = append(rootEvents, event)
			return true
		})
		bounds = fromUIRect(host.Bounds(c))
		root.Children(func() {
			ui.Box(c).Absolute().Left(40).Top(30).Size(100, 80).HandleInput(func(event ui.InputEvent) bool {
				lowerEvents = append(lowerEvents, event)
				return true
			})
			ui.Box(c).Absolute().Left(40).Top(30).Size(100, 80).Focusable().HandleInput(func(event ui.InputEvent) bool {
				upperEvents = append(upperEvents, event)
				switch event.Kind {
				case ui.InputPointerDown:
					upperMovedOutside = false
				case ui.InputPointerMove:
					upperMovedOutside = event.X < 0 || event.X > 100 || event.Y < 0 || event.Y > 80
				case ui.InputPointerUp:
					if !event.Canceled && !upperMovedOutside && event.X >= 0 && event.X <= 100 && event.Y >= 0 && event.Y <= 80 {
						selected = "top"
					}
				}
				return true
			})
		})
	}
	tester := ui.NewTester(view, 500, 400)
	tester.SetInsets(14, 10, 20, 24)
	tester.Frame()

	windowPoint := func(x, y float32) (float32, float32) {
		return float32(bounds.X) + x, float32(bounds.Y) + y
	}
	x, y := windowPoint(50, 40)
	tester.ClickAt(x, y)
	if selected != "top" {
		t.Fatalf("overlap selection = %q, want topmost element", selected)
	}
	if len(lowerEvents) != 0 || len(upperEvents) < 2 || len(rootEvents) != 0 {
		t.Fatalf("overlap dispatch lower=%d upper=%d parent=%d; want topmost only with no HandleInput bubbling", len(lowerEvents), len(upperEvents), len(rootEvents))
	}
	var pointerEvents int
	for _, event := range upperEvents {
		if event.Kind != ui.InputPointerDown && event.Kind != ui.InputPointerUp {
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
	tester.Press(x, y)
	outsideX, outsideY := windowPoint(float32(bounds.W+30), float32(bounds.H+30))
	tester.Move(outsideX, outsideY)
	tester.Release(outsideX, outsideY)
	if len(upperEvents) < 3 || upperEvents[len(upperEvents)-1].Kind != ui.InputPointerUp {
		t.Fatalf("captured drag events = %+v; want pointer release after leaving bounds", upperEvents)
	}
	last := upperEvents[len(upperEvents)-1]
	if last.X <= 100 || last.Y <= 80 || selected != "" {
		t.Fatalf("outside release = (%g,%g), selection=%q; want captured local coordinates outside and no selection", last.X, last.Y, selected)
	}

	upperEvents = nil
	x, y = windowPoint(50, 40)
	tester.Press(x, y)
	tester.CancelPress()
	if len(upperEvents) < 2 || !upperEvents[len(upperEvents)-1].Canceled || selected != "" {
		t.Fatalf("canceled press events=%+v selection=%q; want canceled release and no selection", upperEvents, selected)
	}
}

func TestTesterClipsFocusTargetsAtEveryViewportEdge(t *testing.T) {
	// This contract covers pointer targeting and focus after a visible edge
	// control is clicked. It does not claim to constrain MyGo's Tab traversal
	// across the host's descendants.
	var host ui.Handle
	var bounds Rect
	clicked := map[string]int{}
	view := func(c *ui.Context) {
		root := ui.Box(c).Fill().Clip().Bind(&host)
		bounds = fromUIRect(host.Bounds(c))
		root.Children(func() {
			width, height := float32(bounds.W), float32(bounds.H)
			ui.Button(c, "north").Absolute().Left(width/2-20).Top(-10).Size(40, 40).OnClick(func() { clicked["north"]++ })
			ui.Button(c, "east").Absolute().Left(width-30).Top(height/2-20).Size(40, 40).OnClick(func() { clicked["east"]++ })
			ui.Button(c, "south").Absolute().Left(width/2-20).Top(height-30).Size(40, 40).OnClick(func() { clicked["south"]++ })
			ui.Button(c, "west").Absolute().Left(-10).Top(height/2-20).Size(40, 40).OnClick(func() { clicked["west"]++ })
		})
	}
	tester := ui.NewTester(view, 500, 400)
	tester.SetInsets(14, 10, 20, 24)
	tester.Frame()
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
		tester.ClickAt(float32(bounds.X)+point.x, float32(bounds.Y)+point.y)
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
		tester.ClickAt(float32(point.X), float32(point.Y))
	}
	for name, count := range clicked {
		if count != 1 {
			t.Fatalf("outside clipped clicks changed %s count to %d", name, count)
		}
	}
}

func TestTesterPanAndPinchDoNotSelect(t *testing.T) {
	var host ui.Handle
	owner := gestureOwner{camera: Camera{Zoom: 1}}
	var rootEvents, forwardedEvents []ui.InputEvent
	view := func(c *ui.Context) {
		root := ui.Box(c).Fill().Clip().Bind(&host).HandleInput(func(event ui.InputEvent) bool {
			rootEvents = append(rootEvents, event)
			return true
		})
		hostLayout := root.LayoutBounds()
		root.Children(func() {
			child := ui.Box(c).Absolute().Left(40).Top(30).Size(100, 80)
			childLayout := child.LayoutBounds()
			child.HandleInput(func(event ui.InputEvent) bool {
				forwarded, ok := ForwardInputToHost(event, hostLayout, childLayout)
				if !ok {
					t.Errorf("could not forward child input %+v", event)
					return true
				}
				forwardedEvents = append(forwardedEvents, forwarded)
				owner.handle(forwarded)
				return true
			})
		})
	}
	tester := ui.NewTester(view, 500, 400)
	tester.SetInsets(14, 10, 20, 24)
	tester.Frame()
	tester.Frame() // Child and host LayoutBounds are from the committed frame.
	startX, startY := float32(24+50), float32(14+40)
	tester.Press(startX, startY)
	tester.Move(24+200, 14+150) // Outside the child, inside the host.
	tester.Release(24+200, 14+150)
	if owner.camera.Pan != (Point{X: 150, Y: 110}) || owner.selected != 0 {
		t.Fatalf("child drag pan=%+v selected=%d; want forwarded host delta without selection", owner.camera.Pan, owner.selected)
	}
	tester.Pinch(startX, startY, 1.5)
	if owner.camera.Zoom != 1.5 || owner.selected != 0 {
		t.Fatalf("child pinch zoom=%g selected=%d; want zoom without selection", owner.camera.Zoom, owner.selected)
	}

	tester.Press(startX, startY)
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
	var down, outsideMove, outsideUp, zoom, canceledUp bool
	for _, event := range forwardedEvents {
		switch event.Kind {
		case ui.InputPointerDown:
			down = down || event.X == 50 && event.Y == 40
		case ui.InputPointerMove:
			outsideMove = outsideMove || event.X == 200 && event.Y == 150
		case ui.InputPointerUp:
			outsideUp = outsideUp || !event.Canceled && event.X == 200 && event.Y == 150
			canceledUp = canceledUp || event.Canceled
		case ui.InputZoom:
			zoom = zoom || event.X == 50 && event.Y == 40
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

func (owner *gestureOwner) handle(event ui.InputEvent) {
	switch event.Kind {
	case ui.InputPointerDown:
		owner.pointer = Point{X: float64(event.X), Y: float64(event.Y)}
		owner.dragging, owner.moved = true, false
	case ui.InputPointerMove:
		if owner.dragging {
			owner.camera.Pan.X += float64(event.X) - owner.pointer.X
			owner.camera.Pan.Y += float64(event.Y) - owner.pointer.Y
			owner.pointer = Point{X: float64(event.X), Y: float64(event.Y)}
			owner.moved = true
		}
	case ui.InputPointerUp:
		if owner.dragging && !event.Canceled && !owner.moved {
			owner.selected++
		}
		owner.dragging = false
	case ui.InputZoom:
		owner.camera.Zoom *= float64(event.Scale)
	}
}

func (owner *gestureOwner) invalidateViewport() {
	owner.dragging = false
	owner.moved = false
}
