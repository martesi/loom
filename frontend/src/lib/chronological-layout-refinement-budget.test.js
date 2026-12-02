import { describe, expect, test } from 'bun:test'
import {
  refineChronologicalBoxes,
  scoreChronologicalShape,
} from './chronological-layout-refinement'

describe('chronological refinement candidate budget', () => {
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
})
