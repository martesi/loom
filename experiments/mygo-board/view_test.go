package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRoutedEnteringViewClearsHiddenSelection(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.edges = []edge{{0, 1}}
	tt := ui.NewTester(b.view, 1100, 760)
	looseCenter := b.screen(b.center(2))
	tt.ClickAt(looseCenter.x, looseCenter.y)
	if !b.selected[2] {
		t.Fatal("Edit click did not select the loose fixture card")
	}
	tt.Key(0, ui.KeyV)
	if !b.viewMode || b.selected[2] {
		t.Fatalf("entering View did not clear hidden selection: view=%v selected=%v", b.viewMode, b.selected)
	}
}

func TestRoutedViewClickIgnoresHiddenLooseCard(t *testing.T) {
	b, tt := routedViewBoard(t)
	looseCenter := b.screen(b.center(2))
	tt.ClickAt(looseCenter.x, looseCenter.y)
	if b.selected[2] {
		t.Fatal("View hit testing selected a hidden loose card")
	}
}

func TestRoutedViewMarqueeIgnoresHiddenLooseCard(t *testing.T) {
	b, tt := routedViewBoard(t)
	start := b.screen(point{float32(2*(cardW+gapX) + 10), 10})
	end := b.screen(point{float32(2*(cardW+gapX) + cardW - 1), float32(cardH - 1)})
	tt.Press(start.x, start.y)
	tt.Move(end.x, end.y)
	tt.Release(end.x, end.y)
	if b.selected[2] {
		t.Fatal("View marquee selected a hidden loose card")
	}
}

func routedViewBoard(t *testing.T) (*board, *ui.Tester) {
	t.Helper()
	b := newBoardInDir(t.TempDir())
	b.edges = []edge{{0, 1}}
	tt := ui.NewTester(b.view, 1100, 760)
	tt.ClickAt(5, 700)
	tt.Key(0, ui.KeyV)
	if !b.viewMode {
		t.Fatal("V did not enter View mode")
	}
	return b, tt
}
