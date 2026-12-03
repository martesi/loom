package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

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
	b.input(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: 300, Y: 200})
	b.input(ui.InputEvent{Kind: ui.InputPointerMove, Button: 0, X: 305, Y: 207})
	b.input(ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: 305, Y: 207})
	if b.x == x || b.y == y {
		t.Fatal("pointer drag did not pan camera")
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

func TestFitWaitsForSizeAndOverridesPendingFit(t *testing.T) {
	b := newBoard()
	b.fit()
	if !b.pendingFit {
		t.Fatal("fit without dimensions should wait")
	}
	b.width, b.height = 900, 600
	b.x, b.y = 21, 33
	b.fit()
	if b.pendingFit || (b.x == 21 && b.y == 33) {
		t.Fatalf("fit did not override pending fit: %+v", b)
	}
}
