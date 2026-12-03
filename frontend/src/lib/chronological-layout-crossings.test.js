import { describe, expect, test } from 'bun:test'
import { renderedBezierCrossings } from './chronological-layout.test-helpers'
import {
  refineChronologicalBoxes,
  scoreChronologicalShape,
} from './chronological-layout-refinement'

const box = (id, x, y, width = 40, height = 20) => ({ id, x, y, width, height })
const edge = (id, source, target, pairingOrder = 0) => ({
  id,
  source,
  target,
  pairingOrder,
})
const layers = (entries) => new Map(entries)
const byId = (boxes) => new Map(boxes.map((item) => [item.id, item]))
const eventMatches = (event, wanted) =>
  event.candidate.every((item) => wanted.get(item.id) === item.y)

function chordCrossings(boxes, edges) {
  const positions = byId(boxes)
  const line = edges.map(({ source, target }) => {
    const from = positions.get(source)
    const to = positions.get(target)
    return [
      { x: from.x + from.width, y: from.y + from.height / 2 },
      { x: to.x, y: to.y + to.height / 2 },
    ]
  })
  const orient = (a, b, c) =>
    (b.x - a.x) * (c.y - a.y) - (b.y - a.y) * (c.x - a.x)
  let count = 0
  for (let i = 0; i < line.length; i++)
    for (let j = i + 1; j < line.length; j++) {
      const [[a, b], [c, d]] = [line[i], line[j]]
      if (
        orient(a, b, c) * orient(a, b, d) < 0 &&
        orient(c, d, a) * orient(c, d, b) < 0
      )
        count++
    }
  return count
}

describe('production refinement crossing evidence', () => {
  test('Fixture A reaches and rejects a clear, shorter-span crossing candidate', () => {
    const initial = [
      box('a', 0, 500),
      box('b', 0, 400),
      box('c', 0, 0),
      box('d', 240, 600),
      box('e', 240, 400),
      box('f', 240, 300),
    ]
    const edges = [
      edge('ad', 'a', 'd'),
      edge('be', 'b', 'e'),
      edge('cf', 'c', 'f'),
    ]
    const layerMap = layers([
      ['a', 0],
      ['b', 0],
      ['c', 0],
      ['d', 1],
      ['e', 1],
      ['f', 1],
    ])
    const baseline = scoreChronologicalShape(initial, edges, layerMap)
    expect(baseline).toMatchObject({ crossings: 0, siblingSplits: 0 })
    const wanted = new Map([
      ['a', 500],
      ['b', 400],
      ['c', 560],
      ['d', 600],
      ['e', 400],
      ['f', 300],
    ])
    const events = []
    const result = refineChronologicalBoxes(initial, edges, layerMap, (event) =>
      events.push(event)
    )
    const found = events.find(
      (event) => event.kind === 'boundary-shift' && eventMatches(event, wanted)
    )
    expect(found).toBeDefined()
    expect(found).toMatchObject({ clearance: true, accepted: false })
    expect(found.currentScore.crossings).toBe(0)
    expect(found.candidateScore.span).toBeLessThan(found.currentScore.span)
    expect(found.candidateScore.crossings).toBeGreaterThanOrEqual(1)
    expect(found.candidateScore.span).toBeLessThan(baseline.span)
    expect(found.candidateScore.siblingSplits).toBeLessThanOrEqual(
      baseline.siblingSplits
    )
    expect(renderedBezierCrossings(found.candidate, edges)).toBe(
      found.candidateScore.crossings
    )
    expect(scoreChronologicalShape(result, edges, layerMap).crossings).toBe(0)
  })

  test('Fixture B rejects a reachable rendered crossing absent from endpoint chords', () => {
    const initial = [
      box('n0', 45, 810),
      box('n1', 45, 360),
      box('n2', 15, 180),
      box('n3', 30, 810),
      box('n4', 210, 540),
      box('n5', 225, 270),
      box('n6', 195, 0),
      box('n7', 195, 180),
    ]
    const edges = [
      edge('e0', 'n2', 'n5'),
      edge('e1', 'n0', 'n7'),
      edge('e2', 'n1', 'n5'),
      edge('e3', 'n0', 'n5'),
      edge('e4', 'n2', 'n7'),
      edge('e5', 'n1', 'n7'),
      edge('e6', 'n3', 'n7'),
      edge('e7', 'n2', 'n6'),
    ]
    const layerMap = layers(initial.map((item, i) => [item.id, i < 4 ? 0 : 1]))
    const events = []
    refineChronologicalBoxes(initial, edges, layerMap, (event) =>
      events.push(event)
    )
    const found = events.find(
      (event) =>
        event.clearance &&
        !event.accepted &&
        event.candidateScore.crossings > 0 &&
        chordCrossings(event.candidate, edges) === 0 &&
        renderedBezierCrossings(event.candidate, edges) > 0
    )
    expect(found).toBeDefined()
    expect(found.candidateScore.crossings).toBeGreaterThan(0)
    expect(renderedBezierCrossings(found.candidate, edges)).toBeGreaterThan(0)
  })

  test('Fixture C detects and refines the t=0.5 symmetric crossing', () => {
    const initial = [
      box('a', 0, 0),
      box('b', 240, 100),
      box('c', 0, 100),
      box('d', 240, 0),
    ]
    const edges = [edge('ab', 'a', 'b'), edge('cd', 'c', 'd')]
    const layerMap = layers([
      ['a', 0],
      ['c', 0],
      ['b', 1],
      ['d', 1],
    ])
    const before = scoreChronologicalShape(initial, edges, layerMap)
    expect(before.crossings).toBeGreaterThan(0)
    expect(renderedBezierCrossings(initial, edges)).toBe(before.crossings)
    expect(renderedBezierCrossings(initial, edges, 2.5e-5)).toBe(
      before.crossings
    )
    const result = refineChronologicalBoxes(initial, edges, layerMap)
    const after = scoreChronologicalShape(result, edges, layerMap)
    expect(after.crossings).toBeLessThan(before.crossings)
    expect(renderedBezierCrossings(result, edges)).toBe(after.crossings)
  })

  test('Fixture D1 ignores only the box-based shared handle contact', () => {
    const initial = [box('s', 0, 0), box('a', 240, 100), box('b', 240, -100)]
    const edges = [edge('sa', 's', 'a'), edge('sb', 's', 'b')]
    const layerMap = layers([
      ['s', 0],
      ['a', 1],
      ['b', 1],
    ])
    expect(scoreChronologicalShape(initial, edges, layerMap).crossings).toBe(0)
    expect(renderedBezierCrossings(initial, edges)).toBe(0)
    const result = refineChronologicalBoxes(initial, edges, layerMap)
    expect(renderedBezierCrossings(result, edges)).toBe(
      scoreChronologicalShape(result, edges, layerMap).crossings
    )
    const targetFixture = [
      box('t', 240, 0),
      box('a', 0, 100),
      box('b', 0, -100),
    ]
    const targetEdges = [edge('at', 'a', 't'), edge('bt', 'b', 't')]
    const targetLayers = layers([
      ['a', 0],
      ['b', 0],
      ['t', 1],
    ])
    expect(
      scoreChronologicalShape(targetFixture, targetEdges, targetLayers)
        .crossings
    ).toBe(0)
    expect(renderedBezierCrossings(targetFixture, targetEdges)).toBe(0)
    const targetResult = refineChronologicalBoxes(
      targetFixture,
      targetEdges,
      targetLayers
    )
    expect(renderedBezierCrossings(targetResult, targetEdges)).toBe(
      scoreChronologicalShape(targetResult, targetEdges, targetLayers).crossings
    )
  })

  test('Fixture D2 counts a genuine box-based interior crossing from a shared source', () => {
    const initial = [
      box('s', 0, -10),
      box('a', 345.4227, 171.9203),
      box('b', 159.918, 13.6628),
    ]
    const edges = [edge('sa', 's', 'a'), edge('sb', 's', 'b')]
    const layerMap = layers([
      ['s', 0],
      ['a', 1],
      ['b', 1],
    ])
    const before = scoreChronologicalShape(initial, edges, layerMap)
    expect(before.crossings).toBeGreaterThanOrEqual(1)
    expect(renderedBezierCrossings(initial, edges)).toBe(before.crossings)
    const events = []
    const result = refineChronologicalBoxes(initial, edges, layerMap, (event) =>
      events.push(event)
    )
    expect(renderedBezierCrossings(result, edges)).toBe(
      scoreChronologicalShape(result, edges, layerMap).crossings
    )
    expect(events.every((event) => event.clearance)).toBe(true)
  })

  test('subdivision oracle is stable across tolerances and excludes endpoint-only and near-miss contacts', () => {
    const boxes = [
      box('a', 0, 0),
      box('b', 240, 0),
      box('c', 0, 20),
      box('d', 240, 20),
    ]
    const edges = [edge('ab', 'a', 'b'), edge('cd', 'c', 'd')]
    expect(renderedBezierCrossings(boxes, edges, 1e-4)).toBe(0)
    expect(renderedBezierCrossings(boxes, edges, 2.5e-5)).toBe(0)
    const nearMiss = [
      box('a', 0, 0),
      box('b', 240, 0),
      box('c', 0, 20.001),
      box('d', 240, 20.001),
    ]
    expect(renderedBezierCrossings(nearMiss, edges, 1e-4)).toBe(0)
    expect(renderedBezierCrossings(nearMiss, edges, 2.5e-5)).toBe(0)
  })
})
