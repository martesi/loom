import type { LayoutBox, LayoutEdge } from './layout'

interface Segment {
  first: Point
  second: Point
  minX: number
  maxX: number
  minY: number
  maxY: number
}

interface Point {
  x: number
  y: number
}

interface Bounds {
  minX: number
  maxX: number
  minY: number
  maxY: number
}

interface BezierCurve extends LayoutEdge {
  points: Point[]
  segments: Segment[]
  bounds: Bounds
  span: number
}

export interface ChronologicalShapeScore {
  crossings: number
  siblingSplits: number
  span: number
}

export interface CrossingWorkBudget {
  remaining: number
}

const SAMPLE_STEPS = 64
const INTERSECTION_EPSILON = 1e-4

/** Cache sampled edges across candidate layouts while preserving exact score parity. */
export function createChronologicalScoreEvaluator(
  edges: LayoutEdge[],
  layers: ReadonlyMap<string, number>
) {
  const curveCache = new Map<string, BezierCurve>()
  return (boxes: LayoutBox[], budget?: CrossingWorkBudget) => {
    const byId = new Map(boxes.map((box) => [box.id, box]))
    const curves = edges.flatMap((edge) => {
      const from = byId.get(edge.source)
      const to = byId.get(edge.target)
      if (!from || !to) return []
      const key = curveCacheKey(edge, from, to)
      let curve = curveCache.get(key)
      if (!curve) {
        curve = buildCurve(edge, from, to)
        curveCache.set(key, curve)
      }
      return [curve]
    })
    const crossings = countCurveCrossings(curves, budget)
    if (crossings === undefined) return undefined
    return {
      crossings,
      siblingSplits: countSiblingSplits(boxes, edges, layers),
      span: curves.reduce((sum, curve) => sum + curve.span, 0),
    }
  }
}

export function scoreChronologicalShape(
  boxes: LayoutBox[],
  edges: LayoutEdge[],
  layers: ReadonlyMap<string, number>
): ChronologicalShapeScore {
  const score = createChronologicalScoreEvaluator(edges, layers)(boxes)
  if (!score)
    throw new Error('Unbudgeted chronological scoring was interrupted')
  return score
}

export function countCurveCrossings(
  curves: readonly BezierCurve[],
  budget?: CrossingWorkBudget
) {
  let count = 0
  for (let first = 0; first < curves.length; first++) {
    for (let second = first + 1; second < curves.length; second++) {
      if (!consumeWork(budget)) return undefined
      const a = curves[first]
      const b = curves[second]
      if (!boundsOverlap(a.bounds, b.bounds)) continue
      const shared = sharedHandlePoints(a, b)
      let intersects = false
      let secondStart = 0
      for (const firstSegment of a.segments) {
        while (
          secondStart < b.segments.length &&
          b.segments[secondStart].maxX < firstSegment.minX
        ) {
          if (!consumeWork(budget)) return undefined
          secondStart++
        }
        for (
          let j = secondStart;
          j < b.segments.length && b.segments[j].minX <= firstSegment.maxX;
          j++
        ) {
          if (!consumeWork(budget)) return undefined
          const secondSegment = b.segments[j]
          if (!boundsOverlap(firstSegment, secondSegment)) continue
          const points = segmentIntersections(
            firstSegment.first,
            firstSegment.second,
            secondSegment.first,
            secondSegment.second
          )
          intersects = points.some(
            (point) =>
              !shared.some(
                (handle) => distance(point, handle) <= INTERSECTION_EPSILON
              )
          )
          if (intersects) break
        }
        if (intersects) break
      }
      if (intersects) count++
    }
  }
  return count
}

function buildCurve(
  edge: LayoutEdge,
  from: LayoutBox,
  to: LayoutBox
): BezierCurve {
  const x1 = from.x + from.width
  const y1 = from.y + from.height / 2
  const x4 = to.x
  const y4 = to.y + to.height / 2
  const control = Math.abs(x4 - x1) / 2
  const points = sampleBezier(
    x1,
    y1,
    x1 + control,
    y1,
    x4 - control,
    y4,
    x4,
    y4
  )
  return {
    ...edge,
    points,
    segments: points
      .slice(1)
      .map((point, index) => makeSegment(points[index], point))
      .sort((a, b) => a.minX - b.minX || a.minY - b.minY),
    bounds: boundsOf(points),
    span: Math.abs(y4 - y1),
  }
}

function curveCacheKey(edge: LayoutEdge, from: LayoutBox, to: LayoutBox) {
  return [
    edge.source,
    edge.target,
    from.x,
    from.y,
    from.width,
    from.height,
    to.x,
    to.y,
    to.width,
    to.height,
  ].join('|')
}

function sampleBezier(
  x1: number,
  y1: number,
  x2: number,
  y2: number,
  x3: number,
  y3: number,
  x4: number,
  y4: number
) {
  return Array.from({ length: SAMPLE_STEPS + 1 }, (_, index) => {
    const t = index / SAMPLE_STEPS
    const u = 1 - t
    return {
      x: u ** 3 * x1 + 3 * u ** 2 * t * x2 + 3 * u * t ** 2 * x3 + t ** 3 * x4,
      y: u ** 3 * y1 + 3 * u ** 2 * t * y2 + 3 * u * t ** 2 * y3 + t ** 3 * y4,
    }
  })
}

function countSiblingSplits(
  boxes: LayoutBox[],
  edges: LayoutEdge[],
  layers: ReadonlyMap<string, number>
) {
  const byLayer = new Map<number, LayoutBox[]>()
  for (const box of boxes) {
    const layer = layers.get(box.id)
    if (layer === undefined) continue
    byLayer.set(layer, [...(byLayer.get(layer) ?? []), box])
  }
  let splits = 0
  for (const layer of byLayer.values()) {
    const order = [...layer].sort((a, b) => a.y - b.y)
    const indices = new Map(order.map((box, index) => [box.id, index]))
    const children = new Map<string, Set<string>>()
    for (const { source, target } of edges) {
      if (!indices.has(target)) continue
      const targets = children.get(source) ?? new Set<string>()
      targets.add(target)
      children.set(source, targets)
    }
    for (const values of children.values()) {
      const positions = [...values].flatMap((id) => {
        const index = indices.get(id)
        return index === undefined ? [] : [index]
      })
      if (positions.length > 1)
        splits +=
          Math.max(...positions) - Math.min(...positions) + 1 - positions.length
    }
  }
  return splits
}

function makeSegment(first: Point, second: Point): Segment {
  return {
    first,
    second,
    minX: Math.min(first.x, second.x),
    maxX: Math.max(first.x, second.x),
    minY: Math.min(first.y, second.y),
    maxY: Math.max(first.y, second.y),
  }
}

function boundsOf(points: Point[]): Bounds {
  return {
    minX: Math.min(...points.map((point) => point.x)),
    maxX: Math.max(...points.map((point) => point.x)),
    minY: Math.min(...points.map((point) => point.y)),
    maxY: Math.max(...points.map((point) => point.y)),
  }
}

function boundsOverlap(first: Bounds, second: Bounds) {
  return (
    first.minX <= second.maxX &&
    second.minX <= first.maxX &&
    first.minY <= second.maxY &&
    second.minY <= first.maxY
  )
}

function sharedHandlePoints(a: BezierCurve, b: BezierCurve) {
  const result: Point[] = []
  const add = (same: boolean, first: Point, second: Point) => {
    if (same && distance(first, second) <= INTERSECTION_EPSILON)
      result.push(first)
  }
  add(a.source === b.source, a.points[0], b.points[0])
  const aEnd = a.points[a.points.length - 1]
  const bEnd = b.points[b.points.length - 1]
  add(a.target === b.target, aEnd, bEnd)
  add(a.target === b.source, aEnd, b.points[0])
  add(a.source === b.target, a.points[0], bEnd)
  return result
}

function segmentIntersections(a: Point, b: Point, c: Point, d: Point) {
  const rx = b.x - a.x
  const ry = b.y - a.y
  const sx = d.x - c.x
  const sy = d.y - c.y
  const denominator = cross(rx, ry, sx, sy)
  const qpx = c.x - a.x
  const qpy = c.y - a.y
  if (Math.abs(denominator) > Number.EPSILON) {
    const t = cross(qpx, qpy, sx, sy) / denominator
    const u = cross(qpx, qpy, rx, ry) / denominator
    return t >= 0 && t <= 1 && u >= 0 && u <= 1
      ? [{ x: a.x + t * rx, y: a.y + t * ry }]
      : []
  }
  if (Math.abs(cross(qpx, qpy, rx, ry)) > Number.EPSILON) return []
  const lengthSquared = rx * rx + ry * ry
  if (!lengthSquared) return distance(a, c) <= INTERSECTION_EPSILON ? [a] : []
  const t0 = (qpx * rx + qpy * ry) / lengthSquared
  const t1 = t0 + (sx * rx + sy * ry) / lengthSquared
  const start = Math.max(0, Math.min(t0, t1))
  const end = Math.min(1, Math.max(t0, t1))
  if (start > end) return []
  return start === end
    ? [{ x: a.x + start * rx, y: a.y + start * ry }]
    : [
        { x: a.x + start * rx, y: a.y + start * ry },
        { x: a.x + end * rx, y: a.y + end * ry },
      ]
}

function consumeWork(budget?: CrossingWorkBudget) {
  if (!budget) return true
  if (budget.remaining <= 0) return false
  budget.remaining--
  return true
}

const cross = (ax: number, ay: number, bx: number, by: number) =>
  ax * by - ay * bx
const distance = (a: Point, b: Point) => Math.hypot(a.x - b.x, a.y - b.y)
