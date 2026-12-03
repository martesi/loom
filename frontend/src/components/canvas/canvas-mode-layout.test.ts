import { describe, expect, it } from 'bun:test'
import type { Edge, Node } from '@xyflow/react'
import { spreadEditLayout } from './canvas-mode-layout'
import { createCanvasProjection } from './canvas-projection'

const node = (id: string, width = 100, height = 60): Node => ({
  id,
  position: { x: 17, y: 23 },
  width,
  height,
  data: { label: id },
})
const edge = (id: string, source: string, target: string): Edge => ({
  id,
  source,
  target,
})
const makeState = (nodes: Node[], edges: Edge[]) =>
  createCanvasProjection({
    nodes,
    edges,
    pairingOrders: new Map(edges.map((item, index) => [item.id, index + 1])),
    geometry: [],
    viewport: { x: 0, y: 0, zoom: 1 },
    viewportSize: { width: 800, height: 600 },
  })

function overlaps(a: Node, b: Node) {
  const aw = a.width ?? 150
  const ah = a.height ?? 110
  const bw = b.width ?? 150
  const bh = b.height ?? 110
  return (
    a.position.x < b.position.x + bw &&
    a.position.x + aw > b.position.x &&
    a.position.y < b.position.y + bh &&
    a.position.y + ah > b.position.y
  )
}

describe('Edit mode layout', () => {
  it('uses the configured gap between groups without changing their shapes or loose staging', () => {
    const nodes = 'abcdef'.split('').map((id) => node(id))
    const state = makeState(
      [...nodes, node('loose')],
      [edge('ab', 'a', 'b'), edge('cd', 'c', 'd'), edge('ef', 'e', 'f')]
    )
    for (const gap of [60, 120]) {
      const result = spreadEditLayout({ ...state, groupSpacing: gap })
      const byId = new Map(result.map((item) => [item.id, item]))
      expect(byId.get('loose')?.position).toEqual({ x: -50, y: -30 })
      const bounds = state.projection.components.map((component) => {
        const items = component.boxes.map((box) => {
          const item = byId.get(box.id)
          if (!item) throw new Error(`missing node ${box.id}`)
          return item
        })
        expect(items[1].position.x - items[0].position.x).toBeCloseTo(
          component.boxes[1].x - component.boxes[0].x
        )
        expect(items[1].position.y - items[0].position.y).toBeCloseTo(
          component.boxes[1].y - component.boxes[0].y
        )
        return {
          left: Math.min(...items.map((item) => item.position.x)),
          right: Math.max(
            ...items.map((item) => item.position.x + (item.width ?? 0))
          ),
          top: Math.min(...items.map((item) => item.position.y)),
          bottom: Math.max(
            ...items.map((item) => item.position.y + (item.height ?? 0))
          ),
        }
      })
      for (let i = 0; i < bounds.length; i++)
        for (let j = i + 1; j < bounds.length; j++) {
          const a = bounds[i],
            b = bounds[j]
          expect(
            Math.max(
              b.left - a.right,
              a.left - b.right,
              b.top - a.bottom,
              a.top - b.bottom
            )
          ).toBeGreaterThanOrEqual(gap - 1e-6)
        }
    }
  })
  it('stages loose images centrally and moves connected clusters as rigid units', () => {
    const nodes = [
      node('a', 100, 60),
      node('b', 130, 80),
      node('c', 90, 50),
      node('d', 140, 70),
      node('e', 80, 90),
      node('loose-1', 120, 100),
      node('loose-2', 90, 70),
    ]
    const state = makeState(nodes, [
      edge('ab', 'a', 'b'),
      edge('cd', 'c', 'd'),
      edge('de', 'd', 'e'),
    ])
    const before = state.projection.components.map((component) =>
      component.boxes.map(({ id, x, y }) => ({ id, x, y }))
    )
    const result = spreadEditLayout(state)
    const loose = result.filter(({ id }) => id.startsWith('loose'))
    const centerX =
      (Math.min(...loose.map((item) => item.position.x)) +
        Math.max(...loose.map((item) => item.position.x + (item.width ?? 0)))) /
      2
    const centerY =
      (Math.min(...loose.map((item) => item.position.y)) +
        Math.max(
          ...loose.map((item) => item.position.y + (item.height ?? 0))
        )) /
      2
    expect(centerX).toBeCloseTo(0, 0)
    expect(centerY).toBeCloseTo(0, 0)
    for (const original of before) {
      const moved = original.map(({ id }) => {
        const match = result.find((item) => item.id === id)
        if (!match) throw new Error(`missing node ${id}`)
        return match
      })
      for (let index = 1; index < moved.length; index++) {
        expect(moved[index].position.x - moved[0].position.x).toBe(
          original[index].x - original[0].x
        )
        expect(moved[index].position.y - moved[0].position.y).toBe(
          original[index].y - original[0].y
        )
      }
    }
    for (let i = 0; i < result.length; i++)
      for (let j = i + 1; j < result.length; j++)
        expect(overlaps(result[i], result[j])).toBe(false)
    expect(state.viewNodes.some(({ id }) => id.startsWith('loose'))).toBe(false)
    expect(state.viewNodes).toHaveLength(5)
  })

  it('leaves connected geometry unchanged when there are no loose images', () => {
    const state = makeState([node('a'), node('b')], [edge('ab', 'a', 'b')])
    const displayed = new Map(state.viewNodes.map((item) => [item.id, item]))
    const result = spreadEditLayout(state)
    expect(result.map((item) => item.position)).toEqual(
      state.viewNodes.map((item) => item.position)
    )
    expect(result).toEqual(
      state.nodes.map((item) => displayed.get(item.id) ?? item)
    )
    expect(result.map((item) => item.position)).not.toEqual(
      state.nodes.map((item) => item.position)
    )
  })

  it('handles only loose images and a single connected cluster', () => {
    const looseState = makeState([node('loose-a'), node('loose-b')], [])
    expect(spreadEditLayout(looseState)).toHaveLength(2)
    const mixed = makeState(
      [node('a'), node('b'), node('loose')],
      [edge('ab', 'a', 'b')]
    )
    const result = spreadEditLayout(mixed)
    for (const item of result)
      expect(Number.isFinite(item.position.x + item.position.y)).toBe(true)
  })

  it('places very large uneven finite clusters without overlap', () => {
    const state = makeState(
      [
        node('large-a', 12_000, 10_000),
        node('large-b', 10_500, 14_000),
        node('other-a', 20_000, 400),
        node('other-b', 500, 18_000),
        node('loose', 240, 180),
      ],
      [edge('large', 'large-a', 'large-b'), edge('other', 'other-a', 'other-b')]
    )
    const result = spreadEditLayout(state)
    expect(result).toHaveLength(5)
    for (let i = 0; i < result.length; i++)
      for (let j = i + 1; j < result.length; j++)
        expect(overlaps(result[i], result[j])).toBe(false)
  })

  it('throws cleanly for invalid connected cluster bounds', () => {
    const negative = makeState(
      [node('a'), node('b'), node('loose')],
      [edge('ab', 'a', 'b')]
    )
    const negativeBox = negative.projection.components[0]?.boxes[0]
    if (!negativeBox) throw new Error('connected box is missing')
    negativeBox.width = -1
    expect(() => spreadEditLayout(negative)).toThrow(
      'invalid connected cluster bounds'
    )

    const negativeHeight = makeState(
      [node('e'), node('f'), node('loose')],
      [edge('ef', 'e', 'f')]
    )
    const negativeHeightBox = negativeHeight.projection.components[0]?.boxes[0]
    if (!negativeHeightBox) throw new Error('connected box is missing')
    negativeHeightBox.height = -1
    expect(() => spreadEditLayout(negativeHeight)).toThrow(
      'invalid connected cluster bounds'
    )

    const nonFinite = makeState(
      [node('c'), node('d'), node('loose')],
      [edge('cd', 'c', 'd')]
    )
    const nonFiniteBox = nonFinite.projection.components[0]?.boxes[0]
    if (!nonFiniteBox) throw new Error('connected box is missing')
    nonFiniteBox.x = Number.NaN
    expect(() => spreadEditLayout(nonFinite)).toThrow(
      'invalid connected cluster bounds'
    )
  })
})
