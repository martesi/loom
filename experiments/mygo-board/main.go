package main

import (
	"encoding/json"
	"log"
	"math"
	"os"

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
	images        []*ui.Bitmap
	selected      map[int]bool
	selectedEdge  int
	edges         []edge
	x, y          float32
	zoom          float32
	width         float32
	height        float32
	drag          point
	dragStart     point
	dragging      bool
	panning       bool
	space         bool
	controlHeld   bool
	linkFrom      int
	linking       bool
	reverseMode   bool
	undoEdges     [][]edge
	message       string
	viewMode      bool
	pendingFit    bool
	pendingCenter *point
	trace         bool
	backendLogged bool
}

func newBoard() *board {
	b := &board{x: 36, y: 36, zoom: .72, selected: make(map[int]bool), selectedEdge: -1, linkFrom: -1}
	b.images = makeFixtureBitmaps()
	for i := 0; i < 458; i++ {
		b.edges = append(b.edges, edge{i, (i*17 + 11) % 650})
	}
	return b
}

func (b *board) world(at point) point  { return point{(at.x - b.x) / b.zoom, (at.y - b.y) / b.zoom} }
func (b *board) screen(at point) point { return point{b.x + at.x*b.zoom, b.y + at.y*b.zoom} }
func (b *board) index(at point) int {
	p := b.world(at)
	if p.x < 0 || p.y < 0 {
		return -1
	}
	col, row := int(p.x)/(cardW+gapX), int(p.y)/(cardH+gapY)
	if col < 0 || col >= columns || row < 0 {
		return -1
	}
	x, y := int(p.x)-col*(cardW+gapX), int(p.y)-row*(cardH+gapY)
	if x >= cardW || y >= cardH {
		return -1
	}
	id := row*columns + col
	if id < 0 || id >= len(b.images) {
		return -1
	}
	if !b.visible(id) {
		return -1
	}
	return id
}

func (b *board) fit() {
	b.pendingCenter = nil
	if b.width <= 0 || b.height <= 0 {
		b.pendingFit = true
		return
	}
	worldW, worldH := float32(columns*(cardW+gapX)), float32(26*(cardH+gapY))
	b.zoom = min((b.width-48)/worldW, (b.height-48)/worldH)
	b.zoom = max(.05, min(4, b.zoom))
	b.x, b.y = (b.width-worldW*b.zoom)/2, (b.height-worldH*b.zoom)/2
	b.pendingFit = false
}

func (b *board) recenter(at point) {
	if b.width <= 0 || b.height <= 0 {
		b.pendingFit = false
		b.pendingCenter = &at
		return
	}
	b.pendingCenter = nil
	b.x, b.y = b.width/2-at.x*b.zoom, b.height/2-at.y*b.zoom
}

func (b *board) resize(width, height float32) {
	b.width, b.height = width, height
	if b.pendingFit {
		b.fit()
	} else if b.pendingCenter != nil {
		b.recenter(*b.pendingCenter)
	}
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
			b.dragging, b.panning, b.drag, b.dragStart = true, true, at, at
			return true
		}
		id := b.index(at)
		if !b.viewMode && b.reverseMode && b.selectedEdge >= 0 && b.selectedEdge < len(b.edges) {
			if id != b.edges[b.selectedEdge].to {
				b.message = "Start from the current target to reverse this relationship"
				return true
			}
			b.linkFrom, b.linking = b.edges[b.selectedEdge].to, true
			return true
		}
		if !b.viewMode && mods&(ui.Super|ui.Ctrl) != 0 {
			if id >= 0 {
				b.linkFrom, b.linking = id, true
				return true
			}
		}
		b.dragging, b.panning, b.drag, b.dragStart = true, false, at, at
		return true
	case ui.InputPointerMove:
		at := point{ev.X, ev.Y}
		if b.dragging {
			if b.panning {
				b.x += at.x - b.drag.x
				b.y += at.y - b.drag.y
			}
			b.drag = at
			return true
		}
		return b.linking
	case ui.InputPointerUp:
		at := point{ev.X, ev.Y}
		if b.dragging {
			b.dragging = false
			if ev.Canceled || b.panning {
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
					x, y := float32(i%columns*(cardW+gapX)), float32(i/columns*(cardH+gapY))
					if x < hi.x && x+cardW > lo.x && y < hi.y && y+cardH > lo.y {
						b.selected[i] = true
					}
				}
			}
			return true
		}
		if b.linking {
			to := b.index(at)
			if !ev.Canceled && to >= 0 {
				if b.reverseMode && b.selectedEdge >= 0 && b.selectedEdge < len(b.edges) {
					old := b.edges[b.selectedEdge]
					if to == old.from {
						b.reverseSelectedEdge()
					} else {
						b.message = "Choose the current source to reverse this relationship"
					}
				} else {
					b.addEdge(b.linkFrom, to)
				}
			} else if !ev.Canceled {
				b.message = "An image is unavailable"
			}
			b.linking, b.linkFrom = false, -1
			return true
		}
	case ui.InputScroll:
		if ev.Mods&ui.Ctrl != 0 || b.space {
			b.zoomAt(point{ev.X, ev.Y}, float32(math.Pow(1.12, float64(-ev.DY/48))))
			return true
		}
		b.x -= ev.DX
		b.y -= ev.DY
		return true
	case ui.InputZoom:
		b.zoomAt(point{ev.X, ev.Y}, ev.Scale)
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
			b.linking, b.linkFrom = false, -1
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
			b.linking, b.linkFrom, b.reverseMode = false, -1, false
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
		if d < distance {
			best, distance = i, d
		}
	}
	return best
}

func (b *board) zoomAt(at point, factor float32) {
	world := b.world(at)
	b.zoom = max(.05, min(4, b.zoom*factor))
	b.x, b.y = at.x-world.x*b.zoom, at.y-world.y*b.zoom
}

func (b *board) view(c *ui.Context) {
	root := ui.Box(c).Fill().Focusable().HandleInput(b.handleInput)
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		if b.trace && !b.backendLogged {
			log.Printf("renderer accelerated=%t", p.Accelerated())
			b.backendLogged = true
		}
		b.resize(r.W, r.H)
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
			world := point{float32(i % columns * (cardW + gapX)), float32(i / columns * (cardH + gapY))}
			at := b.screen(world)
			rect := ui.Rect{X: at.x, Y: at.y, W: cardW * b.zoom, H: cardH * b.zoom}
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
		p.Text(16, 24, "MyGo v0.10.0 · "+mode+" (V) · "+itoa(len(b.selected))+" selected · "+itoa(len(b.edges))+" links · Ctrl-drag link · R reverse mode · Shift+1 fit · Ctrl+Z undo", 13, ui.RGB(220, 225, 235))
		if b.message != "" {
			p.Text(16, 44, b.message, 12, ui.RGB(255, 193, 107))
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
func (b *board) center(i int) point {
	return point{float32(i%columns*(cardW+gapX) + cardW/2), float32(i/columns*(cardH+gapY) + cardH/2)}
}

func main() {
	b := newBoard()
	b.trace = os.Getenv("MYGO_TRACE") == "1"
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "Loom native canvas experiment", Width: 1100, Height: 760, Content: ui.View(b.view)})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
