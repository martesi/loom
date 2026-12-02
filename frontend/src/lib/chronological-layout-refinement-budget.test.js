import { describe, expect, test } from 'bun:test'
import { layoutChronologicalGraph } from './chronological-layout'
import {
  refineChronologicalBoxes,
  scoreChronologicalShape,
} from './chronological-layout-refinement'
import { createChronologicalScoreEvaluator } from './chronological-layout-scoring'

const edge = (id, source, target, pairingOrder) => ({
  id,
  source,
  target,
  pairingOrder,
})

function connectedLayeredGraph(layerSize, layerCount, extraPerLayer = 0) {
  const nodes = Array.from({ length: layerSize * layerCount }, (_, index) => ({
    id: `n${index}`,
    width: 80,
    height: 50,
  }))
  const edges = []
  for (let layer = 0; layer < layerCount - 1; layer++) {
    const left = layer * layerSize
    const right = (layer + 1) * layerSize
    for (let index = 0; index < layerSize; index++) {
      edges.push(
        edge(
          `e${edges.length}`,
          `n${left + index}`,
          `n${right + index}`,
          edges.length
        )
      )
      edges.push(
        edge(
          `e${edges.length}`,
          `n${left + index}`,
          `n${right + ((index + 1) % layerSize)}`,
          edges.length
        )
      )
    }
    for (let index = 0; index < extraPerLayer; index++) {
      edges.push(
        edge(
          `e${edges.length}`,
          `n${left + index}`,
          `n${right + ((index + 2) % layerSize)}`,
          edges.length
        )
      )
    }
  }
  return { nodes, edges }
}

const hasOverlaps = (boxes) =>
  boxes.some((a, index) =>
    boxes
      .slice(index + 1)
      .some(
        (b) =>
          a.x < b.x + b.width &&
          b.x < a.x + a.width &&
          a.y < b.y + b.height &&
          b.y < a.y + a.height
      )
  )

describe('chronological refinement candidate budget', () => {
  test('cached curve scores match full recomputation after an endpoint moves', () => {
    const boxes = [
      { id: 'a', x: 0, y: 0, width: 40, height: 20 },
      { id: 'b', x: 240, y: 100, width: 40, height: 20 },
      { id: 'c', x: 0, y: 100, width: 40, height: 20 },
      { id: 'd', x: 240, y: 0, width: 40, height: 20 },
    ]
    const edges = [edge('ab', 'a', 'b', 0), edge('cd', 'c', 'd', 1)]
    const layers = new Map([
      ['a', 0],
      ['c', 0],
      ['b', 1],
      ['d', 1],
    ])
    const cachedScore = createChronologicalScoreEvaluator(edges, layers)
    expect(cachedScore(boxes)).toEqual(
      scoreChronologicalShape(boxes, edges, layers)
    )
    expect(cachedScore(boxes, { remaining: 0 })).toBeUndefined()
    const moved = boxes.map((item) =>
      item.id === 'b' ? { ...item, y: 150 } : item
    )
    expect(cachedScore(moved)).toEqual(
      scoreChronologicalShape(moved, edges, layers)
    )
  })

  test('continues improving layouts above 14 boxes and 20 edges deterministically', () => {
    const boxes = [
      ...Array.from({ length: 9 }, (_, index) => ({
        id: `s${index}`,
        x: 0,
        y: index * 100,
        width: 40,
        height: 20,
      })),
      ...Array.from({ length: 9 }, (_, index) => ({
        id: `t${index}`,
        x: 240,
        y: index * 100,
        width: 40,
        height: 20,
      })),
      ...Array.from({ length: 10 }, (_, index) => ({
        id: `u${index}`,
        x: 480 + index * 200,
        y: index * 100,
        width: 40,
        height: 20,
      })),
    ]
    const edges = [
      { id: 's0t0', source: 's0', target: 't0', pairingOrder: 0 },
      { id: 's0t4', source: 's0', target: 't4', pairingOrder: 1 },
      { id: 's0t8', source: 's0', target: 't8', pairingOrder: 2 },
      ...Array.from({ length: 8 }, (_, index) => ({
        id: `s${index + 1}t${index + 1}`,
        source: `s${index + 1}`,
        target: `t${index + 1}`,
        pairingOrder: index + 3,
      })),
      { id: 't8u0', source: 't8', target: 'u0', pairingOrder: 11 },
      ...Array.from({ length: 9 }, (_, index) => ({
        id: `u${index}u${index + 1}`,
        source: `u${index}`,
        target: `u${index + 1}`,
        pairingOrder: index + 12,
      })),
    ]
    const layerMap = new Map([
      ...Array.from({ length: 9 }, (_, index) => [`s${index}`, 0]),
      ...Array.from({ length: 9 }, (_, index) => [`t${index}`, 1]),
      ...Array.from({ length: 10 }, (_, index) => [`u${index}`, index + 2]),
    ])
    expect(boxes.length).toBeGreaterThan(14)
    expect(edges.length).toBeGreaterThan(20)
    const baseline = scoreChronologicalShape(boxes, edges, layerMap)
    const firstEvents = []
    const first = refineChronologicalBoxes(boxes, edges, layerMap, (event) =>
      firstEvents.push(event)
    )
    const second = refineChronologicalBoxes(boxes, edges, layerMap)
    const refinedScore = scoreChronologicalShape(first, edges, layerMap)

    expect(refinedScore.crossings).toBeLessThanOrEqual(baseline.crossings)
    expect(refinedScore.siblingSplits).toBeLessThan(baseline.siblingSplits)
    expect(first).toEqual(second)
    expect(firstEvents.length).toBeLessThanOrEqual(300)
    for (let i = 0; i < first.length; i++)
      for (let j = i + 1; j < first.length; j++) {
        const a = first[i]
        const b = first[j]
        expect(
          a.x + a.width + 40 <= b.x ||
            b.x + b.width + 40 <= a.x ||
            a.y + a.height + 40 <= b.y ||
            b.y + b.height + 40 <= a.y
        ).toBe(true)
      }
  })

  test.each([
    ['40 nodes / 60 edges', 10, 4, 0],
    ['60 nodes / 90 edges', 20, 3, 5],
  ])(
    'lays out %s quickly, deterministically, and without overlap',
    (_, layerSize, layerCount, extraPerLayer) => {
      const graph = connectedLayeredGraph(layerSize, layerCount, extraPerLayer)
      expect(graph.nodes.length).toBe(layerSize * layerCount)
      expect(graph.edges.length).toBe(
        (layerSize * 2 + extraPerLayer) * (layerCount - 1)
      )
      const start = performance.now()
      const result = layoutChronologicalGraph(graph)
      const elapsed = performance.now() - start
      const boxes = result.components.flatMap((component) => component.boxes)
      expect(elapsed).toBeLessThan(500)
      expect(boxes).toHaveLength(graph.nodes.length)
      expect(hasOverlaps(boxes)).toBe(false)
      expect(layoutChronologicalGraph(graph)).toEqual(result)
    }
  )
})
