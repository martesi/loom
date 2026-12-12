package nativeui

import (
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasSelectedCardKeepsOverlapClickUntilDeselected(t *testing.T) {
	d, dispatcher, window, fixture := openCanvasPointerFixture(t)
	firstName, secondName := "a.png", "b.png"
	if fixture.ids[firstName] > fixture.ids[secondName] {
		firstName, secondName = secondName, firstName
	}
	a := canvasPointerCard(t, window, fixture, firstName, false)
	b := canvasPointerCard(t, window, fixture, secondName, false)

	// Move the first-painted card partway under the second one.
	x, y := a.X+a.W/2, a.Y+a.H/2
	targetLeft := b.X - a.W/2
	if a.X > b.X {
		targetLeft = b.X + b.W - a.W/2
	}
	dx := targetLeft - a.X
	window.Press(ui.Point{X: x, Y: y}, 0)
	window.MoveTo(ui.Point{X: x + 3, Y: y})
	window.MoveTo(ui.Point{X: x + 3 + dx, Y: y})
	window.Release(ui.Point{X: x + 3 + dx, Y: y})
	awaitCanvasEdit(t, d, dispatcher, window, "Move images complete.")
	first := canvasPointerCard(t, window, fixture, firstName, true)
	overlap := (max(first.X, b.X) + min(first.X+first.W, b.X+b.W)) / 2
	firstOnly, secondOnly := first.X+5, b.X+b.W-5
	if first.X > b.X {
		firstOnly, secondOnly = first.X+first.W-5, b.X+5
	}
	history := countNativeArrangeHistory(t, fixture.path)
	api := &service.ImageService{}
	ids := []int64{fixture.ids[firstName], fixture.ids[secondName]}
	geometry, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}

	click := func(mods ui.Modifiers, x float32) {
		t.Helper()
		window.Advance(time.Second)
		testerClickAtWith(window, mods, ui.Point{X: x, Y: y})
	}
	click(0, overlap)
	canvasPointerCard(t, window, fixture, firstName, true)
	canvasPointerCard(t, window, fixture, secondName, false)

	// Both selected cards rise together. Inside that layer B stays on top
	// even though A was the last card added to the selection.
	click(0, secondOnly)
	click(ui.Shift, firstOnly)
	canvasPointerCard(t, window, fixture, firstName, true)
	canvasPointerCard(t, window, fixture, secondName, true)
	click(ui.Shift, overlap)
	canvasPointerCard(t, window, fixture, firstName, true)
	canvasPointerCard(t, window, fixture, secondName, false)

	window.Key(0, ui.KeyEscape)
	click(0, overlap)
	canvasPointerCard(t, window, fixture, firstName, false)
	canvasPointerCard(t, window, fixture, secondName, true)
	after, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(geometry, after) || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("selection changed the saved geometry or undo history")
	}
}
