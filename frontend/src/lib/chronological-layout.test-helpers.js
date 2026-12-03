import { getBezierPath } from '@xyflow/react'

const DEFAULT_TOLERANCE = 1e-4
const MAX_STEPS = 1_000_000

/** Independent curve oracle using recursive De Casteljau subdivision. */
export function renderedBezierCrossings(
  boxes,
  edges,
  tolerance = DEFAULT_TOLERANCE
) {
  const byId = new Map(boxes.map((box) => [box.id, box]))
  const curves = edges.flatMap((edge) => {
    const source = byId.get(edge.source)
    const target = byId.get(edge.target)
    if (!source || !target) return []
    const [path] = getBezierPath({
      sourceX: source.x + source.width,
      sourceY: source.y + source.height / 2,
      sourcePosition: 'right',
      targetX: target.x,
      targetY: target.y + target.height / 2,
      targetPosition: 'left',
    })
    return [
      {
        ...edge,
        curve: parseCubic(path),
        sourcePoint: {
          x: source.x + source.width,
          y: source.y + source.height / 2,
        },
        targetPoint: { x: target.x, y: target.y + target.height / 2 },
      },
    ]
  })

  let count = 0
  for (let i = 0; i < curves.length; i++) {
    for (let j = i + 1; j < curves.length; j++) {
      const a = curves[i]
      const b = curves[j]
      const shared = sharedEndpoints(a, b)
      if (cubicPairIntersects(a.curve, b.curve, shared, tolerance)) count++
    }
  }
  return count
}

function parseCubic(path) {
  const match = path.match(
    /^\s*M\s*([-+\d.eE]+)[, ]+([-+\d.eE]+)\s*C\s*([-+\d.eE]+)[, ]+([-+\d.eE]+)[, ]+([-+\d.eE]+)[, ]+([-+\d.eE]+)[, ]+([-+\d.eE]+)[, ]+([-+\d.eE]+)\s*$/i
  )
  if (!match) throw new Error(`Unexpected React Flow Bezier path: ${path}`)
  const values = match.slice(1).map(Number)
  if (values.some((value) => !Number.isFinite(value)))
    throw new Error(`Invalid Bezier coordinates: ${path}`)
  return [
    { x: values[0], y: values[1] },
    { x: values[2], y: values[3] },
    { x: values[4], y: values[5] },
    { x: values[6], y: values[7] },
  ]
}

function sharedEndpoints(a, b) {
  const shared = []
  const add = (sameNode, pointA, pointB) => {
    if (sameNode && close(pointA, pointB, 1e-7)) shared.push(pointA)
  }
  add(a.source === b.source, a.sourcePoint, b.sourcePoint)
  add(a.target === b.target, a.targetPoint, b.targetPoint)
  add(a.source === b.target, a.sourcePoint, b.targetPoint)
  add(a.target === b.source, a.targetPoint, b.sourcePoint)
  return shared
}

function cubicPairIntersects(first, second, shared, tolerance) {
  const stack = [[first, second]]
  let steps = 0
  while (stack.length) {
    if (++steps > MAX_STEPS)
      throw new Error('Bezier intersection oracle exceeded subdivision cap')
    const [a, b] = stack.pop()
    const boundsA = controlBounds(a)
    const boundsB = controlBounds(b)
    if (!overlap(boundsA, boundsB)) continue
    if (
      shared.some(
        (point) => inside(boundsA, point, 1e-3) && inside(boundsB, point, 1e-3)
      )
    )
      continue
    if (maxSize(boundsA) <= tolerance && maxSize(boundsB) <= tolerance)
      return true
    if (maxSize(boundsA) >= maxSize(boundsB)) {
      const [left, right] = splitCubic(a)
      stack.push([right, b], [left, b])
    } else {
      const [left, right] = splitCubic(b)
      stack.push([a, right], [a, left])
    }
  }
  return false
}

function splitCubic([p0, p1, p2, p3]) {
  const mid = (a, b) => ({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 })
  const p01 = mid(p0, p1)
  const p12 = mid(p1, p2)
  const p23 = mid(p2, p3)
  const p012 = mid(p01, p12)
  const p123 = mid(p12, p23)
  const p0123 = mid(p012, p123)
  return [
    [p0, p01, p012, p0123],
    [p0123, p123, p23, p3],
  ]
}

function controlBounds(curve) {
  return {
    minX: Math.min(...curve.map((point) => point.x)),
    maxX: Math.max(...curve.map((point) => point.x)),
    minY: Math.min(...curve.map((point) => point.y)),
    maxY: Math.max(...curve.map((point) => point.y)),
  }
}

const overlap = (a, b) =>
  a.minX <= b.maxX && b.minX <= a.maxX && a.minY <= b.maxY && b.minY <= a.maxY
const maxSize = (box) => Math.max(box.maxX - box.minX, box.maxY - box.minY)
const inside = (box, point, margin) =>
  box.minX >= point.x - margin &&
  box.maxX <= point.x + margin &&
  box.minY >= point.y - margin &&
  box.maxY <= point.y + margin
const close = (a, b, epsilon) => Math.hypot(a.x - b.x, a.y - b.y) <= epsilon

export const verticalSpan = (projection, edges) => {
  const byId = new Map(
    projection.components
      .flatMap((component) => component.boxes)
      .map((box) => [box.id, box])
  )
  return edges.reduce(
    (sum, edge) =>
      sum +
      Math.abs(
        byId.get(edge.target).y +
          byId.get(edge.target).height / 2 -
          byId.get(edge.source).y -
          byId.get(edge.source).height / 2
      ),
    0
  )
}
