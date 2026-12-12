package hostcontract

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTesterHostBoundsAreCommittedLayoutAndInsetFromWindow(t *testing.T) {
	var host ui.Element
	var handleBounds, elementLayout, elementVisual Rect
	var windowWidth, windowHeight float32
	readBounds := func() {
		handleBounds, elementLayout, elementVisual = fromUIRect(host.Bounds()), fromUIRect(host.LayoutBounds()), fromUIRect(host.Bounds())
	}
	view := func() {
		c := ui.Current()
		size := c.Size().Get()
		windowWidth, windowHeight = size.Width, size.Height
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Ref(&host)
	}
	tester := ui.NewTester(view, 500, 400)
	tester.SetInsets(11, 17, 19, 23)
	tester.Frame()
	readBounds()

	if windowWidth != 500 || windowHeight != 400 {
		t.Fatalf("Context.Size = %gx%g, want window content 500x400", windowWidth, windowHeight)
	}
	viewport, err := flatViewport(handleBounds, elementLayout, elementVisual)
	if err != nil {
		t.Fatalf("untransformed inset host rejected: handle=%+v layout=%+v visual=%+v: %v", handleBounds, elementLayout, elementVisual, err)
	}
	got := viewport.Bounds()
	if got != (Rect{X: 23, Y: 11, W: 460, H: 370}) {
		t.Fatalf("committed host viewport = %+v, want inset content bounds", got)
	}
	for _, size := range [][2]int{{640, 480}, {360, 270}, {500, 400}} {
		tester.Resize(float32(size[0]), float32(size[1]))
		readBounds()
		want := Rect{X: 23, Y: 11, W: float64(size[0] - 40), H: float64(size[1] - 30)}
		viewport, err = flatViewport(handleBounds, elementLayout, elementVisual)
		if err != nil || viewport.Bounds() != want {
			t.Fatalf("size %dx%d committed host = %+v, want %+v (err=%v)", size[0], size[1], viewport.Bounds(), want, err)
		}
	}
}

func TestTesterRejectsTranslatedAndScaledHostAncestors(t *testing.T) {
	for _, tc := range []struct {
		name      string
		transform func(ui.Element) ui.Element
	}{
		{name: "translated", transform: func(e ui.Element) ui.Element {
			return e.Style(s.Translate(13, 9))
		}},
		{name: "scaled", transform: func(e ui.Element) ui.Element {
			return e.Style(s.Origin(0, 0), s.Scale(1.25))
		}},
		{name: "bounds-preserving centered 180 degree rotation", transform: func(e ui.Element) ui.Element { return e.Style(s.Origin(0.5, 0.5), s.Rotate(180)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var host ui.Element
			view := func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					parent := tc.transform(ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)))
					parent.Children(func() {
						ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Ref(&host)
					})
				})
			}
			tester := ui.NewTester(view, 300, 200)
			tester.Frame()
			handleBounds, elementLayout, elementVisual := fromUIRect(host.Bounds()), fromUIRect(host.LayoutBounds()), fromUIRect(host.Bounds())
			if tc.name == "bounds-preserving centered 180 degree rotation" &&
				(!sameRect(handleBounds, elementLayout) || !sameRect(elementLayout, elementVisual)) {
				t.Fatalf("rotation fixture did not preserve the committed host rectangle: handle=%+v layout=%+v visual=%+v", handleBounds, elementLayout, elementVisual)
			}
			if _, err := NewViewport(handleBounds, elementLayout, elementVisual, HostChainPreconditions{Unscrolled: true}); err == nil {
				t.Fatalf("%s transformed ancestor accepted: handle=%+v layout=%+v visual=%+v", tc.name, handleBounds, elementLayout, elementVisual)
			}
		})
	}
}

func TestTesterInvalidViewportDoesNotSpinAndRecovers(t *testing.T) {
	var builds int
	var host ui.Element
	var handleBounds, elementLayout, elementVisual Rect
	readBounds := func() {
		handleBounds, elementLayout, elementVisual = fromUIRect(host.Bounds()), fromUIRect(host.LayoutBounds()), fromUIRect(host.Bounds())
	}
	view := func() {
		builds++
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Ref(&host)
	}
	tester := ui.NewTester(view, 320, 240)
	tester.Frame()
	readBounds()
	if _, err := flatViewport(handleBounds, elementLayout, elementVisual); err != nil {
		t.Fatalf("initial viewport invalid: %v", err)
	}

	before := builds
	tester.Resize(0, 0)
	if got := builds - before; got != 0 {
		t.Fatalf("zero-size resize built %d frames, want retained view without invalidation spin", got)
	}
	// Layout and Handle bounds are committed by a frame, then observable by the
	// next build. Do not assume that a resize converges within one build.
	tester.Frame()
	readBounds()
	if _, err := flatViewport(handleBounds, elementLayout, elementVisual); err == nil {
		t.Fatalf("zero-size viewport accepted: %+v", handleBounds)
	}

	before = builds
	tester.Frame()
	readBounds()
	if got := builds - before; got != 0 {
		t.Fatalf("invalid frame request built %d frames, want retained view without a self-request", got)
	}

	tester.Resize(480, 360)
	tester.Frame()
	readBounds()
	if _, err := flatViewport(handleBounds, elementLayout, elementVisual); err != nil {
		t.Fatalf("valid viewport did not recover after resize: handle=%+v layout=%+v visual=%+v: %v", handleBounds, elementLayout, elementVisual, err)
	}
}

func TestTesterDrawLifecycleSkipsInvalidViewportWithoutPendingFrames(t *testing.T) {
	var builds, draws, invalidDraws int
	view := func() {
		builds++
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Draw(func(_ *ui.Painter, drawRect ui.Rect) {
			draws++
			r := fromUIRect(drawRect)
			if _, err := flatViewport(r, r, r); err != nil {
				invalidDraws++
				return
			}
		})
	}
	tester := ui.NewTester(view, 320, 240)
	if tester.FrameRequested() {
		t.Fatal("new tester retained a pending frame after its initial settle")
	}
	beforeBuilds, beforeDraws := builds, draws
	tester.Resize(0, 0)
	if builds-beforeBuilds != 0 {
		t.Fatalf("invalid resize built %d frames, want no retained view rebuild", builds-beforeBuilds)
	}
	if tester.FrameRequested() {
		t.Fatal("invalid viewport draw left a self-requested frame pending")
	}
	if draws == beforeDraws {
		t.Fatal("invalid resize did not exercise the host Draw callback")
	}
	if invalidDraws == 0 {
		t.Fatal("Draw did not reject invalid viewport geometry")
	}

	beforeDraws = draws
	tester.Resize(480, 360)
	if tester.FrameRequested() {
		t.Fatal("recovery resize left an unexpected frame pending")
	}
	if draws <= beforeDraws || invalidDraws == draws {
		t.Fatalf("Draw did not recover to valid geometry: draws=%d invalid=%d beforeDraws=%d", draws, invalidDraws, beforeDraws)
	}
}
