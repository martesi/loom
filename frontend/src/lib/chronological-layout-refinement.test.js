import { describe, expect, test } from 'bun:test'
import { layoutChronologicalGraph } from './chronological-layout'
import {
  bezierCrossings,
  verticalSpan,
} from './chronological-layout.test-helpers'

const node = (id, width = 100, height = 60) => ({ id, width, height })
const edge = (id, source, target, pairingOrder) => ({
  id,
  source,
  target,
  pairingOrder,
})
const layout = (nodes, edges, options = {}) =>
  layoutChronologicalGraph({ nodes, edges, ...options })
const box = (projection, id) =>
  projection.components
    .flatMap((component) => component.boxes)
    .find((item) => item.id === id)
const overlaps = (a, b) =>
  a.x < b.x + b.width &&
  b.x < a.x + a.width &&
  a.y < b.y + b.height &&
  b.y < a.y + a.height
const expectNoOverlaps = (boxes) => {
  for (let i = 0; i < boxes.length; i++)
    for (let j = i + 1; j < boxes.length; j++)
      expect(overlaps(boxes[i], boxes[j])).toBe(false)
}

describe('chronological component refinement', () => {
  test('keeps P1 variants contiguous and places the contributor below their block', () => {
    const nodes = 'abcdx'.split('').map((id) => node(id, 150, 110))
    const edges = [
      edge('ab', 'a', 'b', 1),
      edge('ac', 'a', 'c', 2),
      edge('ad', 'a', 'd', 3),
      edge('xc', 'x', 'c', 4),
    ]
    const result = layout(nodes, edges)
    const variants = ['b', 'c', 'd']
      .map((id) => box(result, id))
      .sort((a, b) => a.y - b.y)
    expect(variants.map(({ y }) => y)).toEqual([0, 150, 300])
    expect(box(result, 'x').y).toBeGreaterThan(variants[2].y)
    expectNoOverlaps(result.components[0].boxes)
    expect(bezierCrossings(result, edges)).toBe(0)
    expect(layout([...nodes].reverse(), [...edges].reverse())).toEqual(result)
    expect(
      layout(nodes, edges, { previous: JSON.parse(JSON.stringify(result)) })
    ).toEqual(result)
    for (const link of edges)
      expect(
        box(result, link.source).x + box(result, link.source).width
      ).toBeLessThanOrEqual(box(result, link.target).x)
  })

  test('retains the exact Montana baseline when its rendered Beziers do not cross', () => {
    const nodes = [
      node('a', 150, 110),
      node('b', 210, 110),
      node('c', 110, 110),
      node('d', 175, 110),
      node('e', 190, 110),
      node('f', 130, 110),
      node('g', 160, 110),
    ]
    const edges = [
      edge('ab', 'a', 'b', 1),
      edge('ac', 'a', 'c', 2),
      edge('ad', 'a', 'd', 3),
      edge('ce', 'c', 'e', 4),
      edge('fe', 'f', 'e', 5),
      edge('ag', 'a', 'g', 6),
    ]
    const result = layout(nodes, edges)
    const positions = Object.fromEntries(
      result.components[0].boxes.map(({ id, x, y }) => [id, { x, y }])
    )
    expect(positions).toEqual({
      a: { x: 0, y: 225 },
      b: { x: 210, y: 0 },
      c: { x: 260, y: 450 },
      d: { x: 227.5, y: 300 },
      e: { x: 480, y: 525 },
      f: { x: 250, y: 600 },
      g: { x: 235, y: 150 },
    })
    expect(bezierCrossings(result, edges)).toBe(0)
    expect(verticalSpan(result, edges)).toBe(750)
    expect(layout(nodes, edges)).toEqual(result)
    expect(
      layout(nodes, edges, { previous: JSON.parse(JSON.stringify(result)) })
    ).toEqual(result)
  })
})
