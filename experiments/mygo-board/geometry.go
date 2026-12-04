package main

import "math"

func (b *board) card(id int) cardGeometry {
	if id >= 0 && id < len(b.geometry) {
		return b.geometry[id]
	}
	return cardGeometry{
		x: float32(id % columns * (cardW + gapX)),
		y: float32(id / columns * (cardH + gapY)),
		w: cardW,
		h: cardH,
	}
}

func (b *board) center(id int) point {
	card := b.card(id)
	return point{card.x + card.w/2, card.y + card.h/2}
}

func (b *board) bounds() (minX, minY, maxX, maxY float32) {
	if len(b.images) == 0 {
		return 0, 0, 1, 1
	}
	if len(b.geometry) == 0 {
		return 0, 0, float32(columns * (cardW + gapX)), float32(26 * (cardH + gapY))
	}
	minX, minY = float32(math.MaxFloat32), float32(math.MaxFloat32)
	maxX, maxY = -float32(math.MaxFloat32), -float32(math.MaxFloat32)
	for id := range b.images {
		card := b.card(id)
		minX = min(minX, card.x)
		minY = min(minY, card.y)
		maxX = max(maxX, card.x+card.w)
		maxY = max(maxY, card.y+card.h)
	}
	if maxX <= minX {
		maxX = minX + 1
	}
	if maxY <= minY {
		maxY = minY + 1
	}
	return minX, minY, maxX, maxY
}
