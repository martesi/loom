import type { LayoutBox } from './layout'
import { GAP } from './staging-obstacles'

interface ChronologicalEdge {
  source: string
  target: string
}

/** Only fresh components are refined. Cached projections remain exact. */
export function refineChronologicalBoxes(
  boxes: LayoutBox[],
  edges: ChronologicalEdge[]
) {
  if (boxes.length > 14 || edges.length > 20) return boxes
  const depth = new Map(boxes.map((box) => [box.id, 0]))
  const outgoing = new Map<string, string[]>()
  const indegree = new Map(boxes.map((box) => [box.id, 0]))
  for (const { source, target } of edges) {
    const targets = outgoing.get(source) ?? []
    targets.push(target)
    outgoing.set(source, targets)
    indegree.set(target, (indegree.get(target) ?? 0) + 1)
  }
  const ready = [...indegree]
    .filter(([, degree]) => degree === 0)
    .map(([id]) => id)
  for (let i = 0; i < ready.length; i++)
    for (const target of outgoing.get(ready[i]) ?? []) {
      depth.set(
        target,
        Math.max(depth.get(target) ?? 0, (depth.get(ready[i]) ?? 0) + 1)
      )
      const remaining = (indegree.get(target) ?? 0) - 1
      indegree.set(target, remaining)
      if (!remaining) ready.push(target)
    }
  const layers = [...new Set(depth.values())]
    .sort((a, b) => a - b)
    .map((level) =>
      boxes
        .filter((box) => depth.get(box.id) === level)
        .sort((a, b) => a.y - b.y)
    )
  const children = new Map<string, Set<string>>()
  for (const { source, target } of edges) {
    const values = children.get(source) ?? new Set<string>()
    values.add(target)
    children.set(source, values)
  }
  let current = boxes
  let best = shapeScore(current, edges)
  const movableBlocks: LayoutBox[][] = []
  for (const layer of layers) {
    const parent = new Map(layer.map((box) => [box.id, box.id]))
    const root = (id: string): string => {
      const value = parent.get(id)
      if (!value || value === id) return id
      const result = root(value)
      parent.set(id, result)
      return result
    }
    for (const values of children.values()) {
      const siblings = [...values].filter((id) => parent.has(id))
      for (const id of siblings.slice(1))
        parent.set(root(id), root(siblings[0]))
    }
    const groups = new Map<string, LayoutBox[]>()
    for (const box of layer) {
      const key = root(box.id)
      groups.set(key, [...(groups.get(key) ?? []), box])
    }
    const blocks = [...groups.values()].sort((a, b) => a[0].y - b[0].y)
    movableBlocks.push(...blocks)
    for (let i = 0; i < blocks.length; i++)
      for (let j = i + 1; j < blocks.length; j++) {
        const order = [...blocks]
        ;[order[i], order[j]] = [order[j], order[i]]
        let y = Math.min(...layer.map((box) => box.y))
        const replacements = new Map<string, LayoutBox>()
        for (const box of order.flat()) {
          replacements.set(box.id, { ...box, y })
          y += box.height + GAP
        }
        const candidate = current.map((box) => replacements.get(box.id) ?? box)
        if (!hasClearance(candidate)) continue
        const score = shapeScore(candidate, edges)
        if (
          score.crossings > best.crossings ||
          (score.crossings === best.crossings && score.span >= best.span)
        )
          continue
        current = candidate
        best = score
        blocks.splice(0, blocks.length, ...order)
        j = i
      }
  }
  // A source with a longer branch can sit below a later generation without
  // changing its solver column. Try touching vertical clearance boundaries.
  for (const block of movableBlocks) {
    const currentBlock = block.map(
      (box) => current.find((item) => item.id === box.id) ?? box
    )
    const minY = Math.min(...currentBlock.map((box) => box.y))
    const candidates = current.flatMap((box) => [
      box.y - GAP - Math.max(...currentBlock.map((item) => item.height)),
      box.y + box.height + GAP,
    ])
    for (const y of candidates) {
      const dy = y - minY
      if (!dy) continue
      const ids = new Set(currentBlock.map((box) => box.id))
      const candidate = current.map((box) =>
        ids.has(box.id) ? { ...box, y: box.y + dy } : box
      )
      if (!hasClearance(candidate)) continue
      const score = shapeScore(candidate, edges)
      if (
        score.crossings > best.crossings ||
        (score.crossings === best.crossings && score.span >= best.span)
      )
        continue
      current = candidate
      best = score
    }
  }
  for (const { source, target } of edges) {
    const parent = edges.find(
      (edge) => edge.target === target && edge.source !== source
    )?.source
    if (!parent || parent === source) continue
    const siblings = edges
      .filter((edge) => edge.source === parent)
      .map((edge) => edge.target)
    if (siblings.length < 2 || siblings.includes(source)) continue
    const contributor = current.find((box) => box.id === source)
    const variantBoxes = siblings.flatMap((id) =>
      current.filter((box) => box.id === id)
    )
    if (!contributor || !variantBoxes.length) continue
    const bottom = Math.max(...variantBoxes.map((box) => box.y + box.height))
    if (contributor.y > bottom) continue
    const dy = bottom + GAP - contributor.y
    const candidate = current.map((box) =>
      box.id === source ? { ...box, y: box.y + dy } : box
    )
    if (!hasClearance(candidate)) continue
    const score = shapeScore(candidate, edges)
    if (score.crossings > best.crossings) continue
    current = candidate
    best = score
  }
  return current
}

function hasClearance(boxes: LayoutBox[]) {
  for (let i = 0; i < boxes.length; i++)
    for (let j = i + 1; j < boxes.length; j++) {
      const a = boxes[i]
      const b = boxes[j]
      if (
        !(
          a.x + a.width + GAP <= b.x ||
          b.x + b.width + GAP <= a.x ||
          a.y + a.height + 40 <= b.y ||
          b.y + b.height + 40 <= a.y
        )
      )
        return false
    }
  return true
}

function shapeScore(boxes: LayoutBox[], edges: ChronologicalEdge[]) {
  const byId = new Map(boxes.map((box) => [box.id, box]))
  const curves = edges.flatMap(({ source, target }) => {
    const from = byId.get(source)
    const to = byId.get(target)
    if (!from || !to) return []
    const x1 = from.x + from.width
    const y1 = from.y + from.height / 2
    const x4 = to.x
    const y4 = to.y + to.height / 2
    const controlOffset = (distance: number) =>
      distance >= 0 ? distance / 2 : 6.25 * Math.sqrt(-distance)
    const x2 = x1 + controlOffset(x4 - x1)
    const x3 = x4 - controlOffset(x4 - x1)
    const points = Array.from({ length: 65 }, (_, i) => {
      const t = i / 64
      const u = 1 - t
      return {
        x:
          u ** 3 * x1 + 3 * u ** 2 * t * x2 + 3 * u * t ** 2 * x3 + t ** 3 * x4,
        y:
          u ** 3 * y1 + 3 * u ** 2 * t * y1 + 3 * u * t ** 2 * y4 + t ** 3 * y4,
      }
    })
    return [{ points, span: Math.abs(y4 - y1) }]
  })
  const orient = (
    a: { x: number; y: number },
    b: { x: number; y: number },
    c: { x: number; y: number }
  ) => (b.x - a.x) * (c.y - a.y) - (b.y - a.y) * (c.x - a.x)
  let crossings = 0
  for (let i = 0; i < curves.length; i++)
    for (let j = i + 1; j < curves.length; j++) {
      const a = curves[i].points
      const b = curves[j].points
      for (let ai = 0; ai < a.length - 1; ai++)
        for (let bi = 0; bi < b.length - 1; bi++) {
          const p = a[ai]
          const q = a[ai + 1]
          const r = b[bi]
          const s = b[bi + 1]
          if (
            orient(p, q, r) * orient(p, q, s) < 0 &&
            orient(r, s, p) * orient(r, s, q) < 0
          )
            crossings++
        }
    }
  return { crossings, span: curves.reduce((sum, curve) => sum + curve.span, 0) }
}
