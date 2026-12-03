import { describe, expect, test } from 'bun:test'
import { layoutChronologicalGraph } from './chronological-layout'
import {
  renderedBezierCrossings,
  verticalSpan,
} from './chronological-layout.test-helpers'
import {
  refineChronologicalBoxes,
  scoreChronologicalShape,
} from './chronological-layout-refinement'
import { computeSubgraphLayoutWithLayers } from './layout'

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
  test('uses d3-dag assignments instead of inferring columns from graph depth', () => {
    const nodes = 'rabcdx'.split('').map((id) => node(id, 150, 110))
    const edges = [
      edge('ra', 'r', 'a', 1),
      edge('ab', 'a', 'b', 2),
      edge('ac', 'a', 'c', 3),
      edge('ad', 'a', 'd', 4),
      edge('xc', 'x', 'c', 5),
    ]
    const solver = computeSubgraphLayoutWithLayers(nodes, edges)
    expect(solver.layers.get('x')).not.toBe(solver.layers.get('b'))
    const baselineBoxes = nodes.map((item) => ({
      ...item,
      ...solver.positions.get(item.id),
    }))
    const baselineScore = scoreChronologicalShape(
      baselineBoxes,
      edges,
      solver.layers
    )
    expect(baselineScore.siblingSplits).toBe(0)
    const projectedBoxes = layout(nodes, edges).components[0].boxes
    expect(
      Object.fromEntries(projectedBoxes.map(({ id, x, y }) => [id, { x, y }]))
    ).toEqual(
      Object.fromEntries(baselineBoxes.map(({ id, x, y }) => [id, { x, y }]))
    )
    const montanaNodes = [
      node('a', 150, 110),
      node('b', 210, 110),
      node('c', 110, 110),
      node('d', 175, 110),
      node('e', 190, 110),
      node('f', 130, 110),
      node('g', 160, 110),
    ]
    const montanaEdges = [
      edge('ab', 'a', 'b', 1),
      edge('ac', 'a', 'c', 2),
      edge('ad', 'a', 'd', 3),
      edge('ce', 'c', 'e', 4),
      edge('fe', 'f', 'e', 5),
      edge('ag', 'a', 'g', 6),
    ]
    const montana = computeSubgraphLayoutWithLayers(montanaNodes, montanaEdges)
    expect(montana.layers.get('f')).toBe(montana.layers.get('b'))
  })

  test('moves a crossing-free two-node branch upward through the public layout', () => {
    const nodes = 'abcdefgh'.split('').map((id) => node(id, 100, 60))
    const pairs = [
      ['a', 'b'],
      ['b', 'c'],
      ['c', 'd'],
      ['d', 'e'],
      ['e', 'f'],
      ['f', 'g'],
      ['g', 'h'],
      ['c', 'f'],
      ['e', 'g'],
      ['d', 'h'],
      ['a', 'c'],
      ['a', 'd'],
      ['e', 'h'],
      ['b', 'd'],
    ]
    const edges = pairs.map(([source, target], pairingOrder) =>
      edge(`${source}${target}`, source, target, pairingOrder)
    )
    const solver = computeSubgraphLayoutWithLayers(nodes, edges)
    const baseline = nodes.map((item) => ({
      ...item,
      ...solver.positions.get(item.id),
    }))
    const baselineScore = scoreChronologicalShape(
      baseline,
      edges,
      solver.layers
    )
    const branchEvents = []
    refineChronologicalBoxes(baseline, edges, solver.layers, (event) =>
      branchEvents.push(event)
    )
    expect(
      branchEvents.some((event) => {
        const candidate = new Map(
          event.candidate.map((item) => [item.id, item])
        )
        const original = new Map(baseline.map((item) => [item.id, item]))
        return (
          event.kind === 'branch-shift' &&
          event.accepted &&
          candidate.get('c').y < original.get('c').y &&
          candidate.get('f').y < original.get('f').y
        )
      })
    ).toBe(true)
    const guardedUpwardBranch = branchEvents.find((event) => {
      const candidate = new Map(event.candidate.map((item) => [item.id, item]))
      const original = new Map(baseline.map((item) => [item.id, item]))
      return (
        event.kind === 'branch-shift' &&
        !event.accepted &&
        event.currentScore.crossings === 0 &&
        event.candidateScore.crossings > 0 &&
        event.candidateScore.span < event.currentScore.span &&
        candidate.get('e').y < original.get('e').y &&
        candidate.get('f').y < original.get('f').y
      )
    })
    expect(guardedUpwardBranch).toBeDefined()
    expect(guardedUpwardBranch).toMatchObject({
      clearance: true,
      accepted: false,
    })
    expect(
      renderedBezierCrossings(guardedUpwardBranch.candidate, edges)
    ).toBeGreaterThan(0)
    const result = layout(nodes, edges)
    const resultBoxes = result.components[0].boxes
    const positions = Object.fromEntries(
      resultBoxes.map(({ id, x, y }) => [id, { x, y }])
    )

    expect(baselineScore.crossings).toBe(0)
    expect(
      scoreChronologicalShape(resultBoxes, edges, solver.layers).crossings
    ).toBe(0)
    expect(renderedBezierCrossings(baseline, edges)).toBe(0)
    expect(renderedBezierCrossings(resultBoxes, edges)).toBe(0)
    expect(box(result, 'c').y).toBeLessThan(solver.positions.get('c').y)
    expect(box(result, 'f').y).toBeLessThan(solver.positions.get('f').y)
    expect(verticalSpan(result, edges)).toBeLessThan(baselineScore.span)
    expectNoOverlaps(resultBoxes)
    for (const link of edges)
      expect(positions[link.source].x + 100).toBeLessThanOrEqual(
        positions[link.target].x
      )
    expect(layout([...nodes].reverse(), [...edges].reverse())).toEqual(result)
    expect(
      layout(nodes, edges, { previous: JSON.parse(JSON.stringify(result)) })
    ).toEqual(result)
  })

  test('groups split siblings in the same solver layer before minimizing span', () => {
    const nodes = ['a', 'b', 'c', 'd', 'x'].map((id) => node(id))
    const edges = [
      edge('ab', 'a', 'b', 1),
      edge('ac', 'a', 'c', 2),
      edge('ad', 'a', 'd', 3),
      edge('xc', 'x', 'c', 4),
    ]
    const boxes = [
      { ...nodes[0], x: 0, y: 0 },
      { ...nodes[1], x: 210, y: 0 },
      { ...nodes[2], x: 210, y: 300 },
      { ...nodes[3], x: 210, y: 450 },
      { ...nodes[4], x: 0, y: 150 },
    ]
    const layers = new Map([
      ['a', 0],
      ['b', 1],
      ['c', 1],
      ['d', 1],
      ['x', 1],
    ])
    const before = scoreChronologicalShape(boxes, edges, layers)
    const refined = refineChronologicalBoxes(boxes, edges, layers)
    const after = scoreChronologicalShape(refined, edges, layers)
    expect(before.siblingSplits).toBe(1)
    expect(after.crossings).toBeLessThanOrEqual(before.crossings)
    expect(after.siblingSplits).toBe(0)
    expectNoOverlaps(refined)
    expect(refined.map(({ id, x }) => [id, x])).toEqual(
      boxes.map(({ id, x }) => [id, x])
    )
  })

  test('preserves a matching cached projection that fresh refinement would change', () => {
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
    const fresh = layout(nodes, edges)
    const layers = computeSubgraphLayoutWithLayers(nodes, edges).layers
    const previous = JSON.parse(JSON.stringify(fresh))
    const cachedF = previous.components[0].boxes.find((item) => item.id === 'f')
    cachedF.x = 800
    cachedF.y = 225
    const cachedScore = scoreChronologicalShape(
      previous.components[0].boxes,
      edges,
      layers
    )
    const freshScore = scoreChronologicalShape(
      fresh.components[0].boxes,
      edges,
      layers
    )
    expect(freshScore.siblingSplits).toBeLessThan(cachedScore.siblingSplits)
    expect(layout(nodes, edges, { previous })).toEqual(previous)
  })

  test('retains the baseline when P1 variants are already contiguous', () => {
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
    expect(box(result, 'x').y).toBe(300)
    expect(verticalSpan(result, edges)).toBe(300)
    expectNoOverlaps(result.components[0].boxes)
    expect(
      renderedBezierCrossings(
        result.components.flatMap((part) => part.boxes),
        edges
      )
    ).toBe(0)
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
    const solver = computeSubgraphLayoutWithLayers(nodes, edges)
    expect(solver.layers.get('f')).toBe(solver.layers.get('b'))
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
    expect(
      renderedBezierCrossings(
        result.components.flatMap((part) => part.boxes),
        edges
      )
    ).toBe(0)
    expect(verticalSpan(result, edges)).toBe(750)
    expect(layout(nodes, edges)).toEqual(result)
    expect(
      layout(nodes, edges, { previous: JSON.parse(JSON.stringify(result)) })
    ).toEqual(result)
  })

  test('lays out equal-width Montana dimensions deterministically', () => {
    const nodes = 'abcdefg'.split('').map((id) => node(id, 150, 110))
    const edges = [
      edge('ab', 'a', 'b', 1),
      edge('ac', 'a', 'c', 2),
      edge('ad', 'a', 'd', 3),
      edge('ce', 'c', 'e', 4),
      edge('fe', 'f', 'e', 5),
      edge('ag', 'a', 'g', 6),
    ]
    const result = layout(nodes, edges)
    expect(
      renderedBezierCrossings(
        result.components.flatMap((part) => part.boxes),
        edges
      )
    ).toBe(0)
    expectNoOverlaps(result.components[0].boxes)
    expect(layout([...nodes].reverse(), [...edges].reverse())).toEqual(result)
  })

  test('preserves width- and height-varied solver geometry in the Montana branch', () => {
    const nodes = [
      node('a', 150, 110),
      node('b', 210, 80),
      node('c', 110, 130),
      node('d', 175, 95),
      node('e', 190, 140),
      node('f', 130, 100),
      node('g', 160, 120),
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
    expectNoOverlaps(result.components[0].boxes)
    expect(
      renderedBezierCrossings(
        result.components.flatMap((part) => part.boxes),
        edges
      )
    ).toBe(0)
    for (const link of edges)
      expect(
        box(result, link.source).x + box(result, link.source).width
      ).toBeLessThanOrEqual(box(result, link.target).x)
  })
})
