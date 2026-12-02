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
    return Array.from({ length: 129 }, (_, index) => {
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
    })
  })
  const orient = (a, b, c) =>
    (b.x - a.x) * (c.y - a.y) - (b.y - a.y) * (c.x - a.x)
  let count = 0
  for (let i = 0; i < curves.length; i++) {
    for (let j = i + 1; j < curves.length; j++) {
      for (let a = 0; a < curves[i].length - 1; a++) {
        for (let b = 0; b < curves[j].length - 1; b++) {
          const p1 = curves[i][a]
          const p2 = curves[i][a + 1]
          const p3 = curves[j][b]
          const p4 = curves[j][b + 1]
          if (
            orient(p1, p2, p3) * orient(p1, p2, p4) < 0 &&
            orient(p3, p4, p1) * orient(p3, p4, p2) < 0
          )
            count++
        }
      }
    }
  }
  return count
}
export const verticalSpan = (projection, edges) =>
  edges.reduce((sum, { source, target }) => {
    const a = box(projection, source)
    const b = box(projection, target)
    return sum + Math.abs(a.y + a.height / 2 - b.y - b.height / 2)
  }, 0)
