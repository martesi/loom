import { getBezierPath } from '@xyflow/react'

const SAMPLES = 1024

/** Independent geometry oracle: sample the SVG cubic returned by React Flow. */
export function renderedBezierCrossings(boxes, edges) {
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
    const match = path.match(
      /M\s*(-?[\d.]+)[ ,]+(-?[\d.]+)\s*C\s*(-?[\d.]+)[ ,]+(-?[\d.]+)[ ,]+(-?[\d.]+)[ ,]+(-?[\d.]+)[ ,]+(-?[\d.]+)[ ,]+(-?[\d.]+)/
    )
    if (!match) throw new Error(`Unexpected React Flow Bezier path: ${path}`)
    const [, ...values] = match.map(Number)
    const [x1, y1, x2, y2, x3, y3, x4, y4] = values
    return [
      {
        ...edge,
        points: Array.from({ length: SAMPLES + 1 }, (_, index) => {
          const t = index / SAMPLES
          const u = 1 - t
          return {
            x:
              u ** 3 * x1 +
              3 * u ** 2 * t * x2 +
              3 * u * t ** 2 * x3 +
              t ** 3 * x4,
            y:
              u ** 3 * y1 +
              3 * u ** 2 * t * y2 +
              3 * u * t ** 2 * y3 +
              t ** 3 * y4,
          }
        }),
      },
    ]
  })

  let count = 0
  for (let i = 0; i < curves.length; i++) {
    for (let j = i + 1; j < curves.length; j++) {
      const a = curves[i]
      const b = curves[j]
      const shared = []
      if (a.source === b.source) shared.push(a.points[0])
      if (a.target === b.target) shared.push(a.points.at(-1))
      if (a.source === b.target) shared.push(a.points[0])
      if (a.target === b.source) shared.push(a.points.at(-1))
      let intersects = false
      for (let ai = 0; ai < a.points.length - 1 && !intersects; ai++) {
        for (let bi = 0; bi < b.points.length - 1 && !intersects; bi++) {
          const contact = lineIntersection(
            a.points[ai],
            a.points[ai + 1],
            b.points[bi],
            b.points[bi + 1]
          )
          intersects =
            contact &&
            !shared.some(
              (point) =>
                Math.hypot(point.x - contact.x, point.y - contact.y) < 1e-3
            )
        }
      }
      if (intersects) count++
    }
  }
  return count
}

function lineIntersection(a, b, c, d) {
  const rx = b.x - a.x
  const ry = b.y - a.y
  const sx = d.x - c.x
  const sy = d.y - c.y
  const determinant = rx * sy - ry * sx
  if (Math.abs(determinant) < 1e-10) return false
  const qx = c.x - a.x
  const qy = c.y - a.y
  const t = (qx * sy - qy * sx) / determinant
  const u = (qx * ry - qy * rx) / determinant
  return t >= 0 && t <= 1 && u >= 0 && u <= 1
    ? { x: a.x + t * rx, y: a.y + t * ry }
    : false
}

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
