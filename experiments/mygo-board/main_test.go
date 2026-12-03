package main

import (
	"crypto/sha256"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFixtureImagesAreUnique(t *testing.T) {
	seen := make(map[[32]byte]int)
	for i := 0; i < 650; i++ {
		hash := sha256.Sum256(fixtureImage(i).Pix)
		if previous, ok := seen[hash]; ok {
			t.Fatalf("images %d and %d have identical pixels", previous, i)
		}
		seen[hash] = i
	}
}

func TestFixtureAndCameraOperations(t *testing.T) {
	b := newBoard()
	if len(b.images) != 650 || len(b.edges) != 458 {
		t.Fatalf("fixture sizes = %d images, %d edges", len(b.images), len(b.edges))
	}
	b.width, b.height = 1100, 760
	b.fit()
	before := b.world(point{440, 300})
	b.zoomAt(point{440, 300}, 1.3)
	after := b.world(point{440, 300})
	if math.Abs(float64(before.x-after.x)) > .001 || math.Abs(float64(before.y-after.y)) > .001 {
		t.Fatalf("anchored zoom moved world point: before=%+v after=%+v", before, after)
	}
	x, y := b.x, b.y
	b.input(ui.InputEvent{Kind: ui.InputPointerDown, Button: 2, X: 300, Y: 200})
	b.input(ui.InputEvent{Kind: ui.InputPointerMove, Button: 2, X: 305, Y: 207})
	b.input(ui.InputEvent{Kind: ui.InputPointerUp, Button: 2, X: 305, Y: 207})
	if b.x == x || b.y == y {
		t.Fatal("pointer drag did not pan camera")
	}
}

func TestRoutedGestures(t *testing.T) {
	b := newBoard()
	tt := ui.NewTester(b.view, 1100, 760)
	tt.Press(5, 700)
	tt.Release(5, 700)
	x, y, zoom := b.x, b.y, b.zoom
	tt.Press(20, 25)
	tt.Move(270, 130)
	tt.Release(270, 130)
	if b.x != x || b.y != y || !b.selected[0] || !b.selected[1] {
		t.Fatalf("marquee: camera=(%v,%v), selection=%v", b.x, b.y, b.selected)
	}
	for _, button := range []int{1, 2} {
		x, y = b.x, b.y
		tt.PressButton(button, 300, 300)
		tt.Move(310, 315)
		tt.ReleaseButton(button, 310, 315)
		if b.x != x+10 || b.y != y+15 || b.zoom != zoom {
			t.Fatalf("button %d pan: (%v,%v,%v)", button, b.x, b.y, b.zoom)
		}
	}
	x, y = b.x, b.y
	tt.KeyDown(ui.KeySpace)
	tt.Press(300, 300)
	tt.Move(310, 315)
	tt.Release(310, 315)
	tt.KeyUp(ui.KeySpace)
	if b.x != x+10 || b.y != y+15 {
		t.Fatalf("space pan: (%v,%v)", b.x, b.y)
	}
	x, y = b.x, b.y
	tt.Scroll(300, 300, 12, 18)
	if b.x != x-12 || b.y != y-18 {
		t.Fatalf("scroll pan: (%v,%v)", b.x, b.y)
	}
	anchor := point{300, 300}
	before := b.world(anchor)
	tt.Pinch(anchor.x, anchor.y, 1.2)
	after := b.world(anchor)
	if b.zoom <= zoom || math.Abs(float64(before.x-after.x)) > .001 || math.Abs(float64(before.y-after.y)) > .001 {
		t.Fatalf("pinch: zoom=%v before=%v after=%v", b.zoom, before, after)
	}
	beforeFit := b.zoom
	tt.Key(ui.Shift, ui.Key1)
	if b.zoom == beforeFit || b.pendingFit {
		t.Fatalf("Shift+1 fit failed: zoom=%v pending=%v", b.zoom, b.pendingFit)
	}
}

func TestCanceledLinkDoesNotCommit(t *testing.T) {
	b := newBoard()
	a := b.screen(b.center(0))
	// Modifier drags are not exposed by Tester; begin through the handler and
	// test its cancellation separately from the routed desktop modifier drag.
	b.input(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: a.x, Y: a.y, Mods: ui.Ctrl})
	b.input(ui.InputEvent{Kind: ui.InputPointerUp, X: b.screen(b.center(1)).x, Y: a.y, Canceled: true})
	if b.linking || len(b.edges) != 458 {
		t.Fatal("canceled link was committed or left active")
	}
}

func TestRoutedSelectionLinksAndModes(t *testing.T) {
	b := newBoard()
	b.edges = nil
	tt := ui.NewTester(b.view, 1100, 760)
	a, z := b.screen(b.center(0)), b.screen(b.center(1))
	tt.Press(a.x, a.y)
	tt.Release(a.x, a.y)
	if !b.selected[0] {
		t.Fatal("routed click did not select image 0")
	}
	zoom := b.zoom
	tt.Key(0, ui.KeyC)
	if b.x != 550-b.center(0).x*zoom || b.y != 380-b.center(0).y*zoom || b.zoom != zoom {
		t.Fatal("routed recenter did not center selection while retaining zoom")
	}
	a, z = b.screen(b.center(0)), b.screen(b.center(1))
	tt.ClickAtWith(ui.Shift, z.x, z.y)
	if len(b.selected) != 2 || !b.selected[1] {
		t.Fatalf("routed shift selection: %v", b.selected)
	}
	// Tester's drag API does not attach modifiers to pointer events.
	b.edges = []edge{{0, 1}}
	// Select the exposed gap between cards, where the relationship crosses it.
	mid := b.screen(point{cardW + gapX/2, cardH / 2})
	tt.Press(mid.x, mid.y)
	tt.Release(mid.x, mid.y)
	if b.selectedEdge != 0 {
		t.Fatalf("routed edge selection: %d", b.selectedEdge)
	}
	tt.Key(0, ui.KeyR)
	if b.edges[0] != (edge{1, 0}) {
		t.Fatalf("routed reverse: %v", b.edges)
	}
	tt.Key(0, ui.KeyV)
	x, y, zoom := b.x, b.y, b.zoom
	tt.Key(0, ui.KeyDelete)
	if len(b.edges) != 1 || !b.viewMode || b.x != x || b.y != y || b.zoom != zoom {
		t.Fatal("view transition changed relationship or camera")
	}
	tt.Key(0, ui.KeyV)
	tt.Key(0, ui.KeyDelete)
	if len(b.edges) != 0 {
		t.Fatalf("routed delete: %v", b.edges)
	}
}

func TestSelectionRelationshipReverseAndRemove(t *testing.T) {
	b := newBoard()
	b.input(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: 60, Y: 60})
	b.input(ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: 60, Y: 60})
	if !b.selected[0] {
		t.Fatal("click did not select image")
	}
	b.selectedEdge = 0
	original := b.edges[0]
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyR})
	if b.edges[0] != (edge{original.to, original.from}) {
		t.Fatal("R did not reverse selected relationship")
	}
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDelete})
	if len(b.edges) >= 458 || b.selectedEdge != -1 {
		t.Fatalf("delete left %d relationships, selected=%d", len(b.edges), b.selectedEdge)
	}
	if len(b.selected) != 0 {
		t.Fatal("delete did not clear selection")
	}
}

func TestModifierDragCreatesLinkAndShiftAddsSelection(t *testing.T) {
	b := newBoard()
	a, z := b.screen(b.center(0)), b.screen(b.center(1))
	b.input(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: a.x, Y: a.y, Mods: ui.Ctrl})
	b.input(ui.InputEvent{Kind: ui.InputPointerMove, Button: 0, X: z.x, Y: z.y, Mods: ui.Ctrl})
	b.input(ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: z.x, Y: z.y, Mods: ui.Ctrl})
	if len(b.edges) != 459 || b.edges[458] != (edge{0, 1}) {
		t.Fatalf("modifier drag did not create 0→1: %#v", b.edges[len(b.edges)-1])
	}
	for _, id := range []int{0, 1} {
		at := b.screen(b.center(id))
		mods := ui.Modifiers(0)
		if id == 1 {
			mods = ui.Shift
		}
		b.input(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: at.x, Y: at.y, Mods: mods})
		b.input(ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: at.x, Y: at.y, Mods: mods})
	}
	if len(b.selected) != 2 || !b.selected[0] || !b.selected[1] {
		t.Fatalf("expected multi-selection of images 0 and 1; got %#v", b.selected)
	}
}

func TestViewEditTransitionKeepsCamera(t *testing.T) {
	b := newBoard()
	b.x, b.y, b.zoom = 91, -42, .83
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV})
	if !b.viewMode || b.x != 91 || b.y != -42 || b.zoom != .83 {
		t.Fatalf("View transition changed camera: mode=%v camera=(%v,%v,%v)", b.viewMode, b.x, b.y, b.zoom)
	}
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV})
	if b.viewMode || b.x != 91 || b.y != -42 || b.zoom != .83 {
		t.Fatalf("Edit transition changed camera: mode=%v camera=(%v,%v,%v)", b.viewMode, b.x, b.y, b.zoom)
	}
}

func TestFitWaitsForSizeAndOverridesPendingRecenter(t *testing.T) {
	b := newBoard()
	b.recenter(point{100, 200})
	if b.pendingCenter == nil {
		t.Fatal("recenter without dimensions should wait")
	}
	b.fit()
	if !b.pendingFit || b.pendingCenter != nil {
		t.Fatal("fit must replace pending recenter")
	}
	b.x, b.y = 21, 33
	b.resize(900, 600)
	wantZoom := max(float32(.05), min(float32(4), min(float32(900-48)/float32(columns*(cardW+gapX)), float32(600-48)/float32(26*(cardH+gapY)))))
	wantX, wantY := (float32(900)-float32(columns*(cardW+gapX))*wantZoom)/2, (float32(600)-float32(26*(cardH+gapY))*wantZoom)/2
	if b.pendingFit || b.x != wantX || b.y != wantY || b.zoom != wantZoom {
		t.Fatalf("fit did not override pending recenter: %+v", b)
	}
	fitX, fitY, fitZoom := b.x, b.y, b.zoom
	b.resize(900, 600)
	if b.x != fitX || b.y != fitY || b.zoom != fitZoom {
		t.Fatal("stale recenter replaced fit")
	}
}

func TestPendingRecenterAppliesWhenReady(t *testing.T) {
	b := newBoard()
	b.recenter(point{100, 200})
	b.resize(900, 600)
	if b.pendingCenter != nil || b.x != 450-100*b.zoom || b.y != 300-200*b.zoom {
		t.Fatalf("pending recenter not applied: x=%v y=%v", b.x, b.y)
	}
}

func TestNegativeWorldCoordinatesMiss(t *testing.T) {
	b := newBoard()
	for _, p := range []point{{-.1, 0}, {0, -.1}, {-172, 0}, {0, -128}} {
		if id := b.index(b.screen(p)); id != -1 {
			t.Errorf("world point %+v hit image %d", p, id)
		}
	}
}

func TestShiftClickRemovesSelection(t *testing.T) {
	b := newBoard()
	tt := ui.NewTester(b.view, 1100, 760)
	a := b.screen(b.center(0))
	tt.ClickAtWith(0, a.x, a.y)
	tt.ClickAtWith(ui.Shift, a.x, a.y)
	if len(b.selected) != 0 {
		t.Fatalf("deselected image retained in selection: %v", b.selected)
	}
}

func TestViewModeBlocksRelationshipEdits(t *testing.T) {
	b := newBoard()
	b.selectedEdge = 0
	original := append([]edge(nil), b.edges...)
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyV})
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyR})
	if b.edges[0] != original[0] {
		t.Fatal("view mode reversed relationship")
	}
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDelete})
	if len(b.edges) != len(original) {
		t.Fatal("view mode deleted relationship")
	}
	a, z := b.screen(b.center(0)), b.screen(b.center(1))
	b.input(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: a.x, Y: a.y, Mods: ui.Ctrl})
	b.input(ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: z.x, Y: z.y, Mods: ui.Ctrl})
	if len(b.edges) != len(original) || b.edges[0] != original[0] {
		t.Fatal("view mode changed relationships")
	}
}

func TestDeleteSelectedEdgeOnly(t *testing.T) {
	b := newBoard()
	b.edges = []edge{{0, 1}, {1, 2}, {2, 3}}
	b.selectedEdge = 1
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDelete})
	if len(b.edges) != 2 || b.edges[0] != (edge{0, 1}) || b.edges[1] != (edge{2, 3}) {
		t.Fatalf("unexpected remaining edges: %v", b.edges)
	}
}
