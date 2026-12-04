package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRoutedDerivativeAndSourceTools(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.edges = nil
	tt := ui.NewTester(b.view, 1100, 760)
	a, z, third := b.screen(b.center(0)), b.screen(b.center(1)), b.screen(b.center(2))
	tt.ClickAt(a.x, a.y)
	tt.Key(0, ui.KeyD)
	if b.connectTool != "derivative" || b.connectAnchor != 0 {
		t.Fatal("D did not activate derivative tool")
	}
	tt.ClickAt(z.x, z.y)
	if len(b.edges) != 1 || b.edges[0] != (edge{0, 1}) {
		t.Fatalf("D tool relationship=%v", b.edges)
	}
	tt.ClickAt(z.x, z.y)
	tt.Key(0, ui.KeyS)
	if b.connectTool != "source" || b.connectAnchor != 1 {
		t.Fatal("S did not activate source tool")
	}
	tt.ClickAt(third.x, third.y)
	if len(b.edges) != 2 || b.edges[1] != (edge{2, 1}) {
		t.Fatalf("S tool relationship=%v", b.edges)
	}
}

func TestRoutedConnectToolCancelsWhenSelectionChanges(t *testing.T) {
	for _, action := range []string{"empty-click", "shift-selection", "delete", "view"} {
		t.Run(action, func(t *testing.T) {
			b := newBoardInDir(t.TempDir())
			b.edges = nil
			tt := ui.NewTester(b.view, 1100, 760)
			a := b.screen(b.center(0))
			tt.ClickAt(a.x, a.y)
			tt.Key(0, ui.KeyD)
			if b.connectAnchor != 0 || b.connectTool != "derivative" {
				t.Fatal("D did not capture the selected image as its anchor")
			}
			switch action {
			case "empty-click":
				tt.ClickAt(5, 700)
			case "shift-selection":
				z := b.screen(b.center(1))
				tt.ClickAtWith(ui.Shift, z.x, z.y)
				if !b.selected[0] || !b.selected[1] || len(b.selected) != 2 {
					t.Fatalf("Shift click did not change selection: %v", b.selected)
				}
			case "delete":
				tt.Key(0, ui.KeyDelete)
			case "view":
				tt.Key(0, ui.KeyV)
			}
			if b.connectTool != "" || b.connectAnchor != -1 {
				t.Fatalf("tool survived selection/mode change: tool=%q anchor=%d", b.connectTool, b.connectAnchor)
			}
			if len(b.edges) != 0 {
				t.Fatalf("canceled tool created a relationship: %v", b.edges)
			}
		})
	}
}

func TestRoutedConnectToolTargetClickCompletes(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.edges = nil
	tt := ui.NewTester(b.view, 1100, 760)
	a, z := b.screen(b.center(0)), b.screen(b.center(1))
	tt.ClickAt(a.x, a.y)
	tt.Key(0, ui.KeyD)
	tt.ClickAt(z.x, z.y)
	if len(b.edges) != 1 || b.edges[0] != (edge{0, 1}) {
		t.Fatalf("target click did not complete derivative tool: %v", b.edges)
	}
	if b.connectTool != "" || b.connectAnchor != -1 {
		t.Fatalf("completed tool remained armed: tool=%q anchor=%d", b.connectTool, b.connectAnchor)
	}
}

func TestRoutedHeldControlCancelsConnectToolBeforeModifierLink(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.edges = nil
	tt := ui.NewTester(b.view, 1100, 760)
	a, from, to := b.screen(b.center(0)), b.screen(b.center(1)), b.screen(b.center(2))
	tt.ClickAt(a.x, a.y)
	tt.Key(0, ui.KeyD)
	tt.CodeDown(ui.Ctrl, ui.CodeControlLeft)
	tt.Press(from.x, from.y)
	if b.connectTool != "" || b.connectAnchor != -1 || !b.linking || b.linkFrom != 1 {
		t.Fatalf("held Control did not replace D tool with modifier link: tool=%q anchor=%d linking=%v from=%d", b.connectTool, b.connectAnchor, b.linking, b.linkFrom)
	}
	tt.Move(to.x, to.y)
	tt.Release(to.x, to.y)
	tt.CodeUp(0, ui.CodeControlLeft)
	if len(b.edges) != 1 || b.edges[0] != (edge{1, 2}) {
		t.Fatalf("held-Control link = %v, want 1→2", b.edges)
	}
}

func TestCanceledLinkDoesNotCommit(t *testing.T) {
	b := newBoardInDir(t.TempDir())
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
	b := newBoardInDir(t.TempDir())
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
	// A reverse gesture is an explicit mode followed by the target drag.
	b.edges = []edge{{0, 1}}
	// Select the exposed gap between cards, where the relationship crosses it.
	mid := b.screen(point{cardW + gapX/2, cardH / 2})
	tt.Press(mid.x, mid.y)
	tt.Release(mid.x, mid.y)
	if b.selectedEdge != 0 {
		t.Fatalf("routed edge selection: %d", b.selectedEdge)
	}
	tt.Key(0, ui.KeyR)
	from, to := b.screen(b.center(1)), b.screen(b.center(0))
	tt.Press(from.x, from.y)
	tt.Move(to.x, to.y)
	tt.Release(to.x, to.y)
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
	mid = b.screen(point{cardW + gapX/2, cardH / 2})
	tt.ClickAt(mid.x, mid.y)
	tt.Key(0, ui.KeyDelete)
	if len(b.edges) != 0 {
		t.Fatalf("routed delete: %v", b.edges)
	}
}

func TestSelectionRelationshipReverseAndRemove(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.edges = []edge{{0, 1}}
	tt := ui.NewTester(b.view, 1100, 760)
	at := b.screen(b.center(0))
	tt.ClickAt(at.x, at.y)
	if !b.selected[0] {
		t.Fatal("click did not select image")
	}
	b.selectedEdge = 0
	original := b.edges[0]
	tt.Key(0, ui.KeyR)
	from, to := b.screen(b.center(original.to)), b.screen(b.center(original.from))
	tt.Press(from.x, from.y)
	tt.Move(to.x, to.y)
	tt.Release(to.x, to.y)
	if b.edges[0] != (edge{original.to, original.from}) {
		t.Fatal("routed reverse gesture did not reverse selected relationship")
	}
	tt.Key(0, ui.KeyDelete)
	if len(b.edges) >= 458 || b.selectedEdge != -1 {
		t.Fatalf("delete left %d relationships, selected=%d", len(b.edges), b.selectedEdge)
	}
	if len(b.selected) != 0 {
		t.Fatal("delete did not clear selection")
	}
}

func TestModifierDragCreatesLinkAndShiftAddsSelection(t *testing.T) {
	b := newBoardInDir(t.TempDir())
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

func TestShiftClickRemovesSelection(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	tt := ui.NewTester(b.view, 1100, 760)
	a := b.screen(b.center(0))
	tt.ClickAtWith(0, a.x, a.y)
	tt.ClickAtWith(ui.Shift, a.x, a.y)
	if len(b.selected) != 0 {
		t.Fatalf("deselected image retained in selection: %v", b.selected)
	}
}

func TestViewModeBlocksRelationshipEdits(t *testing.T) {
	b := newBoardInDir(t.TempDir())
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
	b := newBoardInDir(t.TempDir())
	b.edges = []edge{{0, 1}, {1, 2}, {2, 3}}
	b.selectedEdge = 1
	b.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDelete})
	if len(b.edges) != 2 || b.edges[0] != (edge{0, 1}) || b.edges[1] != (edge{2, 3}) {
		t.Fatalf("unexpected remaining edges: %v", b.edges)
	}
}

func TestRoutedLinkValidationReverseAndUndo(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.edges = []edge{{0, 1}, {1, 2}}
	tt := ui.NewTester(b.view, 1100, 760)
	tt.ClickAt(5, 700)
	start, end := b.screen(b.center(2)), b.screen(b.center(0))
	tt.CodeDown(ui.Ctrl, ui.CodeControlLeft)
	if !b.controlHeld {
		t.Fatal("MyGo Tester CodeDown did not route held Control into canvas state")
	}
	tt.Press(start.x, start.y)
	if !b.linking {
		t.Fatalf("MyGo Tester pointer down did not start Ctrl link: point=%+v modifiers=%v", start, ui.Ctrl)
	}
	tt.Move(end.x, end.y)
	tt.Release(end.x, end.y)
	tt.CodeUp(0, ui.CodeControlLeft)
	if len(b.edges) != 2 || b.message != "This relationship would create a cycle" {
		t.Fatalf("cycle was not rejected visibly: edges=%v message=%q", b.edges, b.message)
	}

	start, end = b.screen(b.center(0)), b.screen(b.center(2))
	tt.CodeDown(ui.Ctrl, ui.CodeControlLeft)
	tt.Press(start.x, start.y)
	tt.Move(end.x, end.y)
	tt.Release(end.x, end.y)
	tt.CodeUp(0, ui.CodeControlLeft)
	if len(b.edges) != 3 || b.message != "Relationship created" {
		t.Fatalf("routed relationship did not publish state: edges=%v message=%q", b.edges, b.message)
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	if len(b.edges) != 2 {
		t.Fatalf("routed undo did not restore visible state: edges=%v text=%v", b.edges, tt.Texts())
	}

	b.selectedEdge = 0
	tt.Key(0, ui.KeyR)
	if !b.reverseMode || b.message != "Reverse: drag from the current target to the current source" {
		t.Fatal("R did not enter the user-visible reverse mode")
	}
	wrong := b.screen(b.center(0))
	tt.Press(wrong.x, wrong.y)
	tt.Release(wrong.x, wrong.y)
	if !b.reverseMode || b.edges[0] != (edge{0, 1}) {
		t.Fatal("reverse mode accepted a drag that did not start at the current target")
	}
	start, end = b.screen(b.center(1)), b.screen(b.center(0))
	tt.Press(start.x, start.y)
	tt.Move(end.x, end.y)
	tt.Release(end.x, end.y)
	if b.edges[0] != (edge{1, 0}) || b.reverseMode || len(b.edges) != 2 {
		t.Fatalf("reverse gesture did not replace direction: edges=%v reverseMode=%v", b.edges, b.reverseMode)
	}
}

func TestRoutedUndoClearsEdgeSelectionBeforeDelete(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	original := []edge{{0, 1}}
	b.edges = append([]edge(nil), original...)
	tt := ui.NewTester(b.view, 1100, 760)
	tt.ClickAt(5, 700)
	routeLink(t, tt, b.screen(b.center(2)), b.screen(b.center(3)))

	mid := b.screen(point{cardW + gapX/2, cardH / 2})
	tt.ClickAt(mid.x, mid.y)
	if b.selectedEdge != 0 {
		t.Fatalf("edge selection = %d, want 0", b.selectedEdge)
	}
	tt.Key(0, ui.KeyR)
	if !b.reverseMode {
		t.Fatal("R did not arm reverse mode before undo")
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	if !slices.Equal(b.edges, original) || b.selectedEdge != -1 || b.reverseMode {
		t.Fatalf("undo did not restore graph and clear stale edge state: edges=%v selected=%d reverse=%v", b.edges, b.selectedEdge, b.reverseMode)
	}
	tt.Key(0, ui.KeyDelete)
	if !slices.Equal(b.edges, original) {
		t.Fatalf("Delete acted on a stale selected-edge index: got %v want %v", b.edges, original)
	}
}

func TestRoutedCycleRejectsReverseWithoutChangingEdges(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	original := []edge{{0, 1}, {0, 25}, {25, 1}}
	b.edges = append([]edge(nil), original...)
	tt := ui.NewTester(b.view, 1100, 760)
	mid := b.screen(point{cardW + gapX/2, cardH / 2})
	tt.ClickAt(mid.x, mid.y)
	if b.selectedEdge != 0 {
		t.Fatalf("edge selection = %d, want 0", b.selectedEdge)
	}
	tt.Key(0, ui.KeyR)
	selected := b.edges[b.selectedEdge]
	from, to := b.screen(b.center(selected.to)), b.screen(b.center(selected.from))
	tt.Press(from.x, from.y)
	tt.Move(to.x, to.y)
	tt.Release(to.x, to.y)
	if !slices.Equal(b.edges, original) || !b.reverseMode || b.selectedEdge != 0 || b.message != "This relationship would create a cycle" {
		t.Fatalf("cyclic reverse changed graph or lost state: edges=%v mode=%v selected=%d message=%q", b.edges, b.reverseMode, b.selectedEdge, b.message)
	}
}

func TestRoutedReverseThenUndoRestoresExactEdges(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	original := []edge{{0, 1}, {1, 2}}
	b.edges = append([]edge(nil), original...)
	tt := ui.NewTester(b.view, 1100, 760)
	mid := b.screen(point{cardW + gapX/2, cardH / 2})
	tt.ClickAt(mid.x, mid.y)
	if b.selectedEdge != 0 {
		t.Fatalf("edge selection = %d, want 0", b.selectedEdge)
	}
	tt.Key(0, ui.KeyR)
	from, to := b.screen(b.center(1)), b.screen(b.center(0))
	tt.Press(from.x, from.y)
	tt.Move(to.x, to.y)
	tt.Release(to.x, to.y)
	wantReversed := []edge{{1, 0}, {1, 2}}
	if !slices.Equal(b.edges, wantReversed) || b.reverseMode {
		t.Fatalf("reverse gesture result=%v mode=%v, want %v", b.edges, b.reverseMode, wantReversed)
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	if !slices.Equal(b.edges, original) || b.selectedEdge != -1 || b.reverseMode {
		t.Fatalf("undo did not restore original edges: got=%v selected=%d mode=%v want=%v", b.edges, b.selectedEdge, b.reverseMode, original)
	}
}

func TestLinkValidationRejectsSelfAndDuplicate(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.edges = []edge{{0, 1}}
	tt := ui.NewTester(b.view, 1100, 760)
	tt.ClickAt(5, 700)
	routeLink(t, tt, b.screen(b.center(0)), b.screen(b.center(0)))
	if len(b.edges) != 1 || b.message != "An image cannot be related to itself" {
		t.Fatalf("self-link accepted or feedback absent: edges=%v message=%q", b.edges, b.message)
	}
	routeLink(t, tt, b.screen(b.center(0)), b.screen(b.center(1)))
	if len(b.edges) != 1 || b.message != "This relationship already exists" {
		t.Fatalf("duplicate accepted or feedback absent: edges=%v message=%q", b.edges, b.message)
	}
	missing := b.screen(point{cardW + gapX/2, cardH / 2})
	routeLink(t, tt, b.screen(b.center(0)), missing)
	if len(b.edges) != 1 || b.message != "An image is unavailable" {
		t.Fatalf("missing image accepted or feedback absent: edges=%v message=%q", b.edges, b.message)
	}
}

func routeLink(t *testing.T, tt *ui.Tester, from, to point) {
	t.Helper()
	tt.CodeDown(ui.Ctrl, ui.CodeControlLeft)
	tt.Press(from.x, from.y)
	tt.Move(to.x, to.y)
	tt.Release(to.x, to.y)
	tt.CodeUp(0, ui.CodeControlLeft)
}

func TestRoutedEscapeCancelsLink(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.edges = nil
	tt := ui.NewTester(b.view, 1100, 760)
	tt.ClickAt(5, 700)
	start, end := b.screen(b.center(0)), b.screen(b.center(1))
	tt.CodeDown(ui.Ctrl, ui.CodeControlLeft)
	tt.Press(start.x, start.y)
	if !b.linking {
		t.Fatal("routed Ctrl press did not start link mode")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Move(end.x, end.y)
	tt.Release(end.x, end.y)
	tt.CodeUp(0, ui.CodeControlLeft)
	if b.linking || len(b.edges) != 0 || b.message != "Canceled" {
		t.Fatalf("Escape did not visibly cancel link: linking=%v edges=%v message=%q", b.linking, b.edges, b.message)
	}
}

func TestViewShowsConnectedOnlyAndEditRestoresLooseCards(t *testing.T) {
	b := newBoardInDir(t.TempDir())
	b.edges = []edge{{0, 1}}
	tt := ui.NewTester(b.view, 1100, 760)
	loose := b.screen(point{float32(2 * (cardW + gapX)), float32(cardH / 2)})
	tt.ClickAt(loose.x, loose.y)
	before := tt.Image().RGBAAt(int(loose.x+15), int(loose.y+15))
	tt.Key(0, ui.KeyV)
	viewPixel := tt.Image().RGBAAt(int(loose.x+15), int(loose.y+15))
	if before == viewPixel || !b.viewMode {
		t.Fatal("View did not visibly hide the loose image")
	}
	tt.Key(0, ui.KeyV)
	editPixel := tt.Image().RGBAAt(int(loose.x+15), int(loose.y+15))
	if editPixel == viewPixel || b.viewMode {
		t.Fatal("Edit did not visibly restore the loose image")
	}
}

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
