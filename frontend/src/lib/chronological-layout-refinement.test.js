import { describe, expect, test } from 'bun:test'
import { layoutChronologicalGraph } from './chronological-layout'
import {
  renderedBezierCrossings,
  verticalSpan,
} from './chronological-layout.test-helpers'
import {
  countCurveCrossings,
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
  test('scores sampled Bezier crossings using production and React Flow geometry', () => {
    const nodes = [
      { ...node('a', 40, 20), x: 0, y: 0 },
      { ...node('b', 40, 20), x: 240, y: 100 },
      { ...node('c', 40, 20), x: 0, y: 100 },
      { ...node('d', 40, 20), x: 240, y: 0 },
    ]
    const edges = [edge('ab', 'a', 'b', 1), edge('cd', 'c', 'd', 2)]
    const layers = new Map(nodes.map((item) => [item.id, item.x]))
    const score = scoreChronologicalShape(nodes, edges, layers)
    expect(score.crossings).toBeGreaterThan(0)
    expect(renderedBezierCrossings(nodes, edges)).toBeGreaterThan(0)
    expect(
      countCurveCrossings([
        {
          ...edges[0],
          points: [
            { x: 0, y: 0 },
            { x: 1, y: 1 },
            { x: 2, y: 0 },
          ],
        },
        {
          ...edges[1],
          points: [
            { x: 0, y: 1 },
            { x: 1, y: 1 },
            { x: 2, y: 2 },
          ],
        },
      ])
    ).toBeGreaterThan(0)
  })

  test('detects a rendered curve crossing when its endpoint chords do not cross', () => {
    const boxes = [
      { ...node('a', 40, 20), x: 0, y: 0 },
      { ...node('b', 40, 20), x: 120, y: 100 },
      { ...node('c', 40, 20), x: 0, y: 40 },
      { ...node('d', 40, 20), x: 400, y: 350 },
    ]
    const edges = [edge('ab', 'a', 'b', 1), edge('cd', 'c', 'd', 2)]
    const score = scoreChronologicalShape(boxes, edges, new Map())
    expect(score.crossings).toBeGreaterThan(0)
    expect(renderedBezierCrossings(boxes, edges)).toBeGreaterThan(0)
  })

  test('production counts shared-handle contact as zero, but counts interior shared-endpoint crossings', () => {
    const sharedSource = [
      {
        source: 's',
        target: 'a',
        points: [
          { x: 0, y: 0 },
          { x: 1, y: 2 },
          { x: 2, y: 0 },
        ],
      },
      {
        source: 's',
        target: 'b',
        points: [
          { x: 0, y: 0 },
          { x: 1, y: -1 },
          { x: 2, y: 1 },
        ],
      },
    ]
    expect(countCurveCrossings(sharedSource)).toBeGreaterThanOrEqual(1)
    expect(
      countCurveCrossings([
        {
          source: 's',
          target: 'a',
          points: [
            { x: 0, y: 0 },
            { x: 1, y: 1 },
          ],
        },
        {
          source: 's',
          target: 'b',
          points: [
            { x: 0, y: 0 },
            { x: 1, y: -1 },
          ],
        },
      ])
    ).toBe(0)
    const sharedTarget = [
      {
        source: 'a',
        target: 't',
        points: [
          { x: 0, y: 0 },
          { x: 1, y: 2 },
          { x: 2, y: 0 },
        ],
      },
      {
        source: 'b',
        target: 't',
        points: [
          { x: 0, y: 1 },
          { x: 1, y: -1 },
          { x: 2, y: 0 },
        ],
      },
    ]
    expect(countCurveCrossings(sharedTarget)).toBeGreaterThanOrEqual(1)
    expect(
      countCurveCrossings([
        {
          source: 'a',
          target: 't',
          points: [
            { x: 0, y: 1 },
            { x: 1, y: 0 },
          ],
        },
        {
          source: 'b',
          target: 't',
          points: [
            { x: 0, y: -1 },
            { x: 1, y: 0 },
          ],
        },
      ])
    ).toBe(0)
  })

  test('refinement rejects a shorter-span branch move when it adds a rendered crossing', () => {
    const boxes = [
      { ...node('a', 40, 20), x: 0, y: 0 },
      { ...node('b', 40, 20), x: 240, y: 100 },
      { ...node('c', 40, 20), x: 0, y: 200 },
      { ...node('d', 40, 20), x: 240, y: 300 },
    ]
    const edges = [edge('ab', 'a', 'b', 1), edge('cd', 'c', 'd', 2)]
    const layers = new Map([
      ['a', 0],
      ['c', 0],
      ['b', 1],
      ['d', 1],
    ])
    const baseline = scoreChronologicalShape(boxes, edges, layers)
    const shorterCrossing = boxes.map((box) =>
      box.id === 'b'
        ? { ...box, y: 50 }
        : box.id === 'c'
          ? { ...box, y: 100 }
          : box.id === 'd'
            ? { ...box, y: 0 }
            : box
    )
    const candidateScore = scoreChronologicalShape(
      shorterCrossing,
      edges,
      layers
    )
    expect(candidateScore.span).toBeLessThan(baseline.span)
    expect(candidateScore.crossings).toBeGreaterThan(0)
    expect(renderedBezierCrossings(shorterCrossing, edges)).toBeGreaterThan(0)
    const refined = refineChronologicalBoxes(boxes, edges, layers)
    const result = scoreChronologicalShape(refined, edges, layers)
    expect(result.crossings).toBe(0)
    expect(refined).not.toEqual(shorterCrossing)
    expect(renderedBezierCrossings(refined, edges)).toBe(result.crossings)
  })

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
