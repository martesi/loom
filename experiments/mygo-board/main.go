package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	columns = 25
	cardW   = 148
	cardH   = 104
	gapX    = 24
	gapY    = 24
)

type point struct{ x, y float32 }
type edge struct{ from, to int }
type board struct {
	images              []*ui.Bitmap
	nodes               []snapshotRect
	selected            map[int]bool
	selectedEdge        int
	edges               []edge
	x, y                float32
	zoom                float32
	width               float32
	height              float32
	drag                point
	dragStart           point
	dragging            bool
	panning             bool
	space               bool
	controlHeld         bool
	linkFrom            int
	linking             bool
	connectTool         string
	connectAnchor       int
	linkTo              int
	reverseMode         bool
	undoEdges           [][]edge
	message             string
	viewMode            bool
	pendingFit          bool
	pendingCenter       *point
	pendingReset        bool
	deferLayout         bool
	fixtureDir          string
	snapshot            *stagedSnapshot
	cleanup             func()
	trace               bool
	measurePan          bool
	backendLogged       bool
	rendererAccelerated bool
	viewportLogged      bool
	comparisonReady     bool
	gesture             gestureMetrics
}

func (b *board) input(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputKeyDown && (ev.Code == ui.CodeControlLeft || ev.Code == ui.CodeControlRight) {
		b.controlHeld = true
	}
	if ev.Kind == ui.InputKeyUp && (ev.Code == ui.CodeControlLeft || ev.Code == ui.CodeControlRight) {
		b.controlHeld = false
	}
	mods := ev.Mods
	if b.controlHeld {
		mods |= ui.Ctrl
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button < 0 || ev.Button > 2 {
			return false
		}
		at := point{ev.X, ev.Y}
		if ev.Button != 0 || b.space {
			b.cancelPendingCamera()
			b.gesture.begin(b.x, b.y, b.zoom, time.Now())
			b.dragging, b.panning, b.drag, b.dragStart = true, true, at, at
			return true
		}
		id := b.index(at)
		if !b.viewMode && b.connectTool != "" {
			if !b.connectAnchorSelected() || mods&(ui.Shift|ui.Ctrl|ui.Super) != 0 {
				b.clearConnectTool()
			} else if id >= 0 {
				b.linkFrom, b.linkTo = b.connectAnchor, -1
				if b.connectTool == "source" {
					b.linkFrom, b.linkTo = id, b.connectAnchor
				}
				b.linking = true
				return true
			}
		}
		if !b.viewMode && b.reverseMode && b.selectedEdge >= 0 && b.selectedEdge < len(b.edges) {
			if id != b.edges[b.selectedEdge].to {
				b.message = "Start from the current target to reverse this relationship"
				return true
			}
			b.linkFrom, b.linking = b.edges[b.selectedEdge].to, true
			b.linkTo = -1
			return true
		}
		if !b.viewMode && mods&(ui.Super|ui.Ctrl) != 0 {
			if id >= 0 {
				b.linkFrom, b.linking = id, true
				b.linkTo = -1
				return true
			}
		}
		b.dragging, b.panning, b.drag, b.dragStart = true, false, at, at
		return true
	case ui.InputPointerMove:
		at := point{ev.X, ev.Y}
		if b.dragging {
			if b.panning {
				dx, dy := at.x-b.drag.x, at.y-b.drag.y
				b.gesture.requested(dx, dy)
				b.x += dx
				b.y += dy
			}
			b.drag = at
			return true
		}
		return b.linking
	case ui.InputPointerUp:
		at := point{ev.X, ev.Y}
		if b.dragging {
			b.dragging = false
			wasPanning := b.panning
			if wasPanning && b.measurePan {
				reportPanMeasurement(b.gesture.finish(b.x, b.y, b.zoom, os.Getenv("MYGO_GPU"), b.rendererAccelerated, time.Now()))
			} else if wasPanning {
				b.gesture = gestureMetrics{}
			}
			b.panning = false
			if ev.Canceled || wasPanning {
				if wasPanning {
					b.saveCamera()
				}
				return true
			}
			if math.Hypot(float64(at.x-b.dragStart.x), float64(at.y-b.dragStart.y)) < 3 {
				id := b.index(at)
				if ev.Mods&(ui.Super|ui.Ctrl|ui.Shift) == 0 {
					clear(b.selected)
					b.selectedEdge = -1
				}
				if id >= 0 {
					if b.selected[id] {
						delete(b.selected, id)
					} else {
						b.selected[id] = true
					}
				} else {
					b.selectedEdge = b.edgeAt(at)
				}
			} else {
				if ev.Mods&(ui.Super|ui.Ctrl|ui.Shift) == 0 {
					clear(b.selected)
				}
				b.selectedEdge = -1
				lo, hi := b.world(point{min(at.x, b.dragStart.x), min(at.y, b.dragStart.y)}), b.world(point{max(at.x, b.dragStart.x), max(at.y, b.dragStart.y)})
				for i := range b.images {
					if !b.visible(i) {
						continue
					}
					node := b.nodeRect(i)
					if node.X < float64(hi.x) && node.X+node.W > float64(lo.x) && node.Y < float64(hi.y) && node.Y+node.H > float64(lo.y) {
						b.selected[i] = true
					}
				}
			}
			b.reconcileConnectTool()
			return true
		}
		if b.linking {
			to := b.index(at)
			if b.linkTo >= 0 {
				to = b.linkTo
			}
			if !ev.Canceled && to >= 0 {
				if b.reverseMode && b.selectedEdge >= 0 && b.selectedEdge < len(b.edges) {
					old := b.edges[b.selectedEdge]
					if to == old.from {
						b.reverseSelectedEdge()
					} else {
						b.message = "Choose the current source to reverse this relationship"
					}
				} else {
					if b.addEdge(b.linkFrom, to) {
						b.clearConnectTool()
					}
				}
			} else if !ev.Canceled {
				b.message = "An image is unavailable"
			}
			b.linking, b.linkFrom, b.linkTo = false, -1, -1
			return true
		}
	case ui.InputScroll:
		b.cancelPendingCamera()
		if ev.Mods&ui.Ctrl != 0 || b.space {
			b.zoomAt(point{ev.X, ev.Y}, float32(math.Pow(1.12, float64(-ev.DY/48))))
			b.saveCamera()
			return true
		}
		b.x -= ev.DX
		b.y -= ev.DY
		b.saveCamera()
		return true
	case ui.InputZoom:
		b.cancelPendingCamera()
		b.zoomAt(point{ev.X, ev.Y}, ev.Scale)
		b.saveCamera()
		return true
	case ui.InputKeyDown:
		if ev.Key == ui.KeySpace {
			b.space = true
			return true
		}
		if ev.Repeat {
			return false
		}
		if ev.Key == ui.KeyV {
			enteringView := !b.viewMode
			b.viewMode = enteringView
			b.linking, b.linkFrom, b.linkTo = false, -1, -1
			b.clearConnectTool()
			b.reverseMode = false
			if enteringView {
				for id := range b.selected {
					if !b.visible(id) {
						delete(b.selected, id)
					}
				}
				if b.selectedEdge < 0 || b.selectedEdge >= len(b.edges) {
					b.selectedEdge = -1
				}
			}
			return true
		}
		if ev.Key == ui.KeyEscape {
			b.linking, b.linkFrom, b.linkTo, b.reverseMode = false, -1, -1, false
			b.clearConnectTool()
			b.message = "Canceled"
			return true
		}
		if !b.viewMode && ev.Key == ui.KeyR && b.selectedEdge >= 0 && b.selectedEdge < len(b.edges) {
			b.reverseMode = true
			b.message = "Reverse: drag from the current target to the current source"
			return true
		}
		if !b.viewMode && ev.Key == ui.KeyZ && mods&(ui.Ctrl|ui.Super) != 0 && len(b.undoEdges) > 0 {
			b.edges = b.undoEdges[len(b.undoEdges)-1]
			b.undoEdges = b.undoEdges[:len(b.undoEdges)-1]
			b.selectedEdge = -1
			b.reverseMode = false
			b.linking, b.linkFrom = false, -1
			b.linkTo = -1
			b.clearConnectTool()
			b.message = "Undid relationship change"
			return true
		}
		if !b.viewMode && (ev.Key == ui.KeyDelete || ev.Key == ui.KeyBackspace) {
			if len(b.selected) > 0 || b.selectedEdge >= 0 {
				b.undoEdges = append(b.undoEdges, append([]edge(nil), b.edges...))
				kept := b.edges[:0]
				for i, e := range b.edges {
					if !b.selected[e.from] && !b.selected[e.to] && i != b.selectedEdge {
						kept = append(kept, e)
					}
				}
				b.edges = kept
				clear(b.selected)
				b.selectedEdge = -1
				b.clearConnectTool()
				return true
			}
		}
		if ev.Key == ui.KeyC {
			for i := 0; i < len(b.images); i++ {
				if b.selected[i] {
					b.recenter(b.center(i))
					return true
				}
			}
		}
		if (ev.Key == ui.Key1 || ev.PhysicalKey == ui.Key1) && ev.Mods&ui.Shift != 0 {
			b.fit()
			return true
		}
		if (ev.Key == ui.Key0 || ev.PhysicalKey == ui.Key0) && mods&(ui.Ctrl|ui.Super) != 0 {
			b.resetZoom()
			return true
		}
		if !b.viewMode && mods&(ui.Ctrl|ui.Super|ui.Alt) == 0 && (ev.Key == ui.KeyD || ev.Key == ui.KeyS) && len(b.selected) == 1 {
			for id := range b.selected {
				b.connectTool, b.connectAnchor, b.linkFrom, b.linkTo = "derivative", id, id, -1
				if ev.Key == ui.KeyS {
					b.connectTool, b.linkFrom, b.linkTo = "source", id, -1
				}
				b.message = "Choose the related image"
				return true
			}
		}
	case ui.InputKeyUp:
		if ev.Key == ui.KeySpace {
			b.space = false
			return true
		}
	}
	return false
}

func (b *board) edgeAt(at point) int {
	best, distance := -1, float64(9)
	for i, e := range b.edges {
		a, z := b.screen(b.center(e.from)), b.screen(b.center(e.to))
		dx, dy := float64(z.x-a.x), float64(z.y-a.y)
		if dx == 0 && dy == 0 {
			continue
		}
		t := ((float64(at.x-a.x) * dx) + (float64(at.y-a.y) * dy)) / (dx*dx + dy*dy)
		t = math.Max(0, math.Min(1, t))
		d := math.Hypot(float64(at.x-a.x)-t*dx, float64(at.y-a.y)-t*dy)
		// Later-drawn relationships are visually on top when lines overlap.
		if d <= distance+0.001 {
			best, distance = i, d
		}
	}
	return best
}

func (b *board) view(c *ui.Context) {
	root := ui.Box(c).Fill().Focusable().HandleInput(b.handleInput)
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		if (b.trace || b.measurePan) && !b.backendLogged {
			b.rendererAccelerated = p.Accelerated()
			log.Printf("renderer accelerated=%t", b.rendererAccelerated)
			b.backendLogged = true
		}
		drawAt := time.Now()
		b.gesture.drawCallback(drawAt)
		if !b.deferLayout {
			b.resize(r.W, r.H)
		}
		if b.snapshot != nil && !b.viewportLogged {
			log.Printf("MYGO_SNAPSHOT nodes=%d relationships=%d viewport=%dx%d camera=(%.9g,%.9g,%.9g) camera_bits=(%08x,%08x,%08x)", len(b.nodes), len(b.edges), int(r.W), int(r.H), b.x, b.y, b.zoom, math.Float32bits(b.x), math.Float32bits(b.y), math.Float32bits(b.zoom))
			b.viewportLogged = true
		}
		p.Fill(r, ui.RGB(25, 27, 32), 0)
		for _, e := range b.edges {
			a, z := b.screen(b.center(e.from)), b.screen(b.center(e.to))
			p.Line(a.x, a.y, z.x, z.y, 1.25, ui.RGB(104, 113, 130))
		}
		if b.selectedEdge >= 0 && b.selectedEdge < len(b.edges) {
			e := b.edges[b.selectedEdge]
			a, z := b.screen(b.center(e.from)), b.screen(b.center(e.to))
			p.Line(a.x, a.y, z.x, z.y, 3, ui.RGB(82, 159, 255))
		}
		for i, img := range b.images {
			if !b.visible(i) {
				continue
			}
			node := b.nodeRect(i)
			world := point{float32(node.X), float32(node.Y)}
			at := b.screen(world)
			rect := ui.Rect{X: at.x, Y: at.y, W: float32(node.W) * b.zoom, H: float32(node.H) * b.zoom}
			if rect.X+rect.W < r.X || rect.Y+rect.H < r.Y || rect.X > r.X+r.W || rect.Y > r.Y+r.H {
				continue
			}
			p.Fill(rect, ui.RGB(43, 47, 55), 5*b.zoom)
			p.Image(img, ui.Rect{X: rect.X + 5*b.zoom, Y: rect.Y + 5*b.zoom, W: rect.W - 10*b.zoom, H: rect.H - 27*b.zoom}, ui.Cover)
			p.Text(rect.X+7*b.zoom, rect.Y+rect.H-8*b.zoom, label(i), max(8, 11*b.zoom), ui.RGB(222, 225, 231))
			if b.selected[i] {
				p.Fill(ui.Rect{X: rect.X - 2, Y: rect.Y - 2, W: rect.W + 4, H: rect.H + 4}, ui.RGBA(82, 159, 255, .3), 6*b.zoom)
			}
		}
		if b.dragging && !b.panning {
			r := ui.Rect{X: min(b.dragStart.x, b.drag.x), Y: min(b.dragStart.y, b.drag.y), W: float32(math.Abs(float64(b.drag.x - b.dragStart.x))), H: float32(math.Abs(float64(b.drag.y - b.dragStart.y)))}
			p.Fill(r, ui.RGBA(82, 159, 255, .25), 0)
		}
		mode := "Edit"
		if b.viewMode {
			mode = "View"
		}
		p.Text(16, 24, "MyGo v0.10.0 · "+mode+" (V) · "+itoa(len(b.selected))+" selected · "+itoa(len(b.edges))+" links · Ctrl-drag · D/S link · R reverse · Shift+1 fit · Ctrl+0 reset · Ctrl+Z undo", 13, ui.RGB(220, 225, 235))
		if b.message != "" {
			p.Text(16, 44, b.message, 12, ui.RGB(255, 193, 107))
		}
		if b.measurePan && b.snapshot != nil && !b.comparisonReady {
			log.Printf("MYGO_COMPARISON_READY initial_draw_callback camera=(%.9g,%.9g,%.9g) camera_bits=(%08x,%08x,%08x)", b.x, b.y, b.zoom, math.Float32bits(b.x), math.Float32bits(b.y), math.Float32bits(b.zoom))
			b.comparisonReady = true
		}
	})
}

func (b *board) handleInput(ev ui.InputEvent) bool {
	taken := b.input(ev)
	if b.trace && taken {
		selected := make([]int, 0, len(b.selected))
		for i := 0; i < len(b.images); i++ {
			if b.selected[i] {
				selected = append(selected, i)
			}
		}
		state := struct {
			Kind         ui.InputKind `json:"kind"`
			Key          ui.Key       `json:"key"`
			X, Y, Zoom   float32
			Selected     []int
			SelectedEdge int
			Edges        []edgeTrace
			View         bool
			Reverse      bool
			Message      string
		}{ev.Kind, ev.Key, b.x, b.y, b.zoom, selected, b.selectedEdge, nil, b.viewMode, b.reverseMode, b.message}
		for _, e := range b.edges {
			state.Edges = append(state.Edges, edgeTrace{e.from, e.to})
		}
		data, err := json.Marshal(state)
		if err != nil {
			log.Printf("input trace: %v", err)
		} else {
			log.Printf("input %s", data)
		}
	}
	return taken
}

type edgeTrace struct{ From, To int }

func label(i int) string { return "image-" + itoa(i+1) }
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [12]byte
	n := len(buf)
	for i > 0 {
		n--
		buf[n] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[n:])
}
func main() {
	if len(os.Args) > 1 && os.Args[1] == "stage" {
		if err := stageSnapshot(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "synthetic" {
		if err := stageSyntheticSnapshot(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("mygo-board", flag.ContinueOnError)
	snapshotDir := flags.String("snapshot-dir", os.Getenv("MYGO_SNAPSHOT_DIR"), "bounded staged synthetic/reference snapshot")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	var b *board
	if *snapshotDir != "" {
		loaded, err := loadSnapshot(*snapshotDir)
		if err != nil {
			return err
		}
		b, err = newBoardFromSnapshot(loaded)
		if err != nil {
			return err
		}
	} else {
		b = newBoard()
	}
	defer b.cleanup()
	b.trace = os.Getenv("MYGO_TRACE") == "1"
	b.measurePan = b.trace || os.Getenv("MYGO_COMPARISON_SMOKE") == "1"
	mygo.App.WhenReady(func() {
		width, height := 1100, 760
		if b.snapshot != nil {
			width, height = b.snapshot.manifest.Viewport.Width, b.snapshot.manifest.Viewport.Height
		}
		mygo.NewWindow(mygo.WindowOptions{Title: "Loom native canvas experiment", Width: width, Height: height, Content: ui.View(b.view)})
	})
	return mygo.App.Run()
}
