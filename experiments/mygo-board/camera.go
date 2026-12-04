package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

func newBoard() *board {
	dir, err := os.MkdirTemp("", "loom-mygo-fixture-")
	if err != nil {
		panic(err)
	}
	b := newBoardInDir(dir)
	b.cleanup = func() { _ = os.RemoveAll(dir) }
	return b
}

func newBoardInDir(dir string) *board {
	b := &board{x: 36, y: 36, zoom: .72, selected: make(map[int]bool), selectedEdge: -1, linkFrom: -1, connectAnchor: -1, linkTo: -1, fixtureDir: dir}
	b.images = makeFixtureBitmaps(dir)
	for i := 0; i < 458; i++ {
		b.edges = append(b.edges, edge{i, (i*17 + 11) % 650})
	}
	b.loadCamera()
	return b
}

type pointCamera struct{ X, Y, Zoom float32 }

func finiteCamera(v pointCamera) bool {
	return !math.IsNaN(float64(v.X)) && !math.IsNaN(float64(v.Y)) && !math.IsNaN(float64(v.Zoom)) && !math.IsInf(float64(v.X), 0) && !math.IsInf(float64(v.Y), 0) && !math.IsInf(float64(v.Zoom), 0) && v.Zoom >= .05 && v.Zoom <= 4
}

func (b *board) loadCamera() {
	data, err := os.ReadFile(filepath.Join(b.fixtureDir, "camera.json"))
	if err != nil {
		return
	}
	var saved pointCamera
	if json.Unmarshal(data, &saved) == nil && finiteCamera(saved) {
		b.x, b.y, b.zoom = saved.X, saved.Y, saved.Zoom
	}
}

func (b *board) saveCamera() {
	data, err := json.Marshal(pointCamera{b.x, b.y, b.zoom})
	if err == nil {
		var file *os.File
		file, err = os.CreateTemp(b.fixtureDir, "camera-*.tmp")
		if err == nil {
			name := file.Name()
			_, err = file.Write(data)
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
			if err == nil {
				err = os.Rename(name, filepath.Join(b.fixtureDir, "camera.json"))
			}
			if err != nil {
				_ = os.Remove(name)
			}
		}
	}
	if err != nil {
		b.message = fmt.Sprintf("Camera save failed: %v", err)
	}
}

func (b *board) world(at point) point { return point{(at.x - b.x) / b.zoom, (at.y - b.y) / b.zoom} }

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
	b.pendingReset = false
	if b.width <= 0 || b.height <= 0 {
		b.pendingFit = true
		return
	}
	worldW, worldH := float32(columns*(cardW+gapX)), float32(26*(cardH+gapY))
	b.zoom = min((b.width-48)/worldW, (b.height-48)/worldH)
	b.zoom = max(.05, min(4, b.zoom))
	b.x, b.y = (b.width-worldW*b.zoom)/2, (b.height-worldH*b.zoom)/2
	b.pendingFit = false
	b.saveCamera()
}

func (b *board) resetZoom() {
	if b.width <= 0 || b.height <= 0 {
		b.pendingFit = false
		b.pendingCenter = nil
		b.pendingReset = true
		return
	}
	cx, cy := b.width/2, b.height/2
	b.x = cx - (cx-b.x)/b.zoom
	b.y = cy - (cy-b.y)/b.zoom
	b.zoom = 1
	b.pendingReset = false
	b.saveCamera()
}

func (b *board) recenter(at point) {
	if b.width <= 0 || b.height <= 0 {
		b.pendingFit = false
		b.pendingCenter = &at
		b.pendingReset = false
		return
	}
	b.pendingCenter = nil
	b.x, b.y = b.width/2-at.x*b.zoom, b.height/2-at.y*b.zoom
	b.saveCamera()
}

func (b *board) resize(width, height float32) {
	b.width, b.height = width, height
	if b.pendingReset {
		b.resetZoom()
	} else if b.pendingFit {
		b.fit()
	} else if b.pendingCenter != nil {
		b.recenter(*b.pendingCenter)
	}
}

func (b *board) cancelPendingCamera() {
	b.pendingFit = false
	b.pendingCenter = nil
	b.pendingReset = false
}

func (b *board) zoomAt(at point, factor float32) {
	world := b.world(at)
	b.zoom = max(.05, min(4, b.zoom*factor))
	b.x, b.y = at.x-world.x*b.zoom, at.y-world.y*b.zoom
}

func (b *board) center(i int) point {
	return point{float32(i%columns*(cardW+gapX) + cardW/2), float32(i/columns*(cardH+gapY) + cardH/2)}
}
