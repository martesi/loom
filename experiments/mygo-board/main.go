package main

import (
	"image"
	"image/color"
	"log"
	"math"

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
	images       []*ui.Bitmap
	selected     map[int]bool
	selectedEdge int
	edges        []edge
	x, y         float32
	zoom         float32
	width        float32
	height       float32
	drag         point
	dragStart    point
	dragging     bool
	linkFrom     int
	linking      bool
	viewMode     bool
	pendingFit   bool
}

func newBoard() *board {
	b := &board{x: 36, y: 36, zoom: .72, selected: make(map[int]bool), selectedEdge: -1, linkFrom: -1}
	for i := 0; i < 650; i++ {
		b.images = append(b.images, ui.NewBitmap(fixtureImage(i)))
	}
	for i := 0; i < 458; i++ {
		b.edges = append(b.edges, edge{i, (i*17 + 11) % 650})
	}
	return b
}

func fixtureImage(i int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 48, 32))
	base := color.RGBA{R: uint8((i*37)%200 + 30), G: uint8((i*67)%200 + 30), B: uint8((i*97)%200 + 30), A: 255}
	for y := 0; y < 32; y++ {
		for x := 0; x < 48; x++ {
			shade := uint8((x*5 + y*3 + i) % 48)
			img.SetRGBA(x, y, color.RGBA{R: base.R - shade/2, G: base.G - shade/2, B: base.B - shade/2, A: 255})
		}
	}
	return img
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
	return id
}

func (b *board) fit() {
	if b.width <= 0 || b.height <= 0 {
		b.pendingFit = true
		return
	}
	worldW, worldH := float32(columns*(cardW+gapX)), float32(26*(cardH+gapY))
	b.zoom = min((b.width-48)/worldW, (b.height-48)/worldH)
	b.zoom = max(.12, min(1.4, b.zoom))
	b.x, b.y = (b.width-worldW*b.zoom)/2, (b.height-worldH*b.zoom)/2
	b.pendingFit = false
}

func (b *board) input(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		at := point{ev.X, ev.Y}
		id := b.index(at)
		if !b.viewMode && ev.Mods&(ui.Super|ui.Ctrl) != 0 {
			if id >= 0 {
				b.linkFrom, b.linking = id, true
				return true
			}
		}
		b.dragging, b.drag, b.dragStart = true, at, at
		return true
	case ui.InputPointerMove:
		at := point{ev.X, ev.Y}
		if b.dragging {
			b.x += at.x - b.drag.x
			b.y += at.y - b.drag.y
			b.drag = at
			return true
		}
		return b.linking
	case ui.InputPointerUp:
		at := point{ev.X, ev.Y}
		if b.dragging {
			b.dragging = false
			if math.Hypot(float64(at.x-b.dragStart.x), float64(at.y-b.dragStart.y)) < 3 {
				id := b.index(at)
				if ev.Mods&(ui.Super|ui.Ctrl|ui.Shift) == 0 {
					clear(b.selected)
					b.selectedEdge = -1
				}
				if id >= 0 {
					b.selected[id] = !b.selected[id]
				} else {
					b.selectedEdge = b.edgeAt(at)
				}
			}
			return true
		}
		if b.linking {
			to := b.index(at)
			if to >= 0 && to != b.linkFrom {
				b.edges = append(b.edges, edge{b.linkFrom, to})
			}
			b.linking, b.linkFrom = false, -1
			return true
		}
	case ui.InputScroll:
		if ev.Mods&ui.Ctrl != 0 {
			b.zoomAt(point{ev.X, ev.Y}, float32(math.Pow(1.12, float64(-ev.DY/48))))
			return true
		}
	case ui.InputZoom:
		b.zoomAt(point{ev.X, ev.Y}, ev.Scale)
		return true
	case ui.InputKeyDown:
		if ev.Repeat {
			return false
		}
		if ev.Key == ui.KeyV {
			b.viewMode = !b.viewMode
			b.linking, b.linkFrom = false, -1
			return true
		}
		if !b.viewMode && ev.Key == ui.KeyR && b.selectedEdge >= 0 && b.selectedEdge < len(b.edges) {
			e := b.edges[b.selectedEdge]
			b.edges[b.selectedEdge] = edge{e.to, e.from}
			return true
		}
		if !b.viewMode && (ev.Key == ui.KeyDelete || ev.Key == ui.KeyBackspace) {
			if len(b.selected) > 0 || b.selectedEdge >= 0 {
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
		if ev.Key == ui.KeyF {
			b.fit()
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
	b.zoom = max(.12, min(2.5, b.zoom*factor))
	b.x, b.y = at.x-world.x*b.zoom, at.y-world.y*b.zoom
}

func (b *board) view(c *ui.Context) {
	root := ui.Box(c).Fill().Focusable().HandleInput(b.input)
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		b.width, b.height = r.W, r.H
		p.Fill(r, ui.RGB(25, 27, 32), 0)
		if b.pendingFit {
			b.fit()
		}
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
		mode := "Edit"
		if b.viewMode {
			mode = "View"
		}
		p.Text(16, 24, "MyGo v0.10.0 · "+mode+" (V) · 650 synthetic thumbnails · 458 links · Ctrl-drag link · R reverse · F fit · Delete unlink", 13, ui.RGB(220, 225, 235))
	})
}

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
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "Loom native canvas experiment", Width: 1100, Height: 760, Content: ui.View(b.view)})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
