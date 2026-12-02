import { getBezierPath, Position } from '@xyflow/react'

const box = (projection, id) =>
  projection.components
    .flatMap((component) => component.boxes)
    .find((item) => item.id === id)

export const bezierCrossings = (projection, edges) => {
  const boxes = new Map(
    projection.components[0].boxes.map((item) => [item.id, item])
  )
  const curves = edges.map(({ source, target }) => {
    const a = boxes.get(source)
    const b = boxes.get(target)
    const [path] = getBezierPath({
      sourceX: a.x + a.width,
      sourceY: a.y + a.height / 2,
      sourcePosition: Position.Right,
      targetX: b.x,
      targetY: b.y + b.height / 2,
      targetPosition: Position.Left,
    })
    const [, x1, y1, x2, y2, x3, y3, x4, y4] = path
      .match(/-?[\d.]+/g)
      .map(Number)
    return {
      source,
      target,
      points: Array.from({ length: 129 }, (_, index) => {
        const t = index / 128
        const inverse = 1 - t
        return {
          x:
            inverse ** 3 * x1 +
            3 * inverse ** 2 * t * x2 +
            3 * inverse * t ** 2 * x3 +
            t ** 3 * x4,
          y:
            inverse ** 3 * y1 +
            3 * inverse ** 2 * t * y2 +
            3 * inverse * t ** 2 * y3 +
            t ** 3 * y4,
        }
      }),
    }
  })
  return countPolylineCrossings(curves)
}

const INTERSECTION_EPSILON = 1e-4

export const countPolylineCrossings = (curves) => {
  let count = 0
  for (let i = 0; i < curves.length; i++)
    for (let j = i + 1; j < curves.length; j++) {
      const a = curves[i]
      const b = curves[j]
      const shared = sharedHandles(a, b)
      let crossing = false
      for (let ai = 0; ai < a.points.length - 1 && !crossing; ai++)
        for (let bi = 0; bi < b.points.length - 1 && !crossing; bi++) {
          if (
            !boundsOverlap(
              a.points[ai],
              a.points[ai + 1],
              b.points[bi],
              b.points[bi + 1]
            )
          )
            continue
          crossing = segmentIntersections(
            a.points[ai],
            a.points[ai + 1],
            b.points[bi],
            b.points[bi + 1]
          ).some(
            (point) =>
              !shared.some(
                (handle) => distance(point, handle) <= INTERSECTION_EPSILON
              )
          )
        }
      if (crossing) count++
    }
  return count
}

function sharedHandles(a, b) {
  const aEnd = a.points[a.points.length - 1]
  const bEnd = b.points[b.points.length - 1]
  const points = []
  if (a.source === b.source) addShared(points, a.points[0], b.points[0])
  if (a.target === b.target) addShared(points, aEnd, bEnd)
  if (a.target === b.source) addShared(points, aEnd, b.points[0])
  if (a.source === b.target) addShared(points, a.points[0], bEnd)
  return points
}

function boundsOverlap(a, b, c, d) {
  return (
    Math.max(a.x, b.x) + INTERSECTION_EPSILON >= Math.min(c.x, d.x) &&
    Math.max(c.x, d.x) + INTERSECTION_EPSILON >= Math.min(a.x, b.x) &&
    Math.max(a.y, b.y) + INTERSECTION_EPSILON >= Math.min(c.y, d.y) &&
    Math.max(c.y, d.y) + INTERSECTION_EPSILON >= Math.min(a.y, b.y)
  )
}

function addShared(points, a, b) {
  if (distance(a, b) <= INTERSECTION_EPSILON) points.push(a)
}

function segmentIntersections(a, b, c, d) {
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

const cross = (ax, ay, bx, by) => ax * by - ay * bx
const distance = (a, b) => Math.hypot(a.x - b.x, a.y - b.y)
export const verticalSpan = (projection, edges) =>
  edges.reduce((sum, { source, target }) => {
    const a = box(projection, source)
    const b = box(projection, target)
    return sum + Math.abs(a.y + a.height / 2 - b.y - b.height / 2)
  }, 0)
