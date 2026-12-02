import type { LayoutBox, LayoutEdge } from './layout'
import { GAP } from './staging-obstacles'

interface BezierCurve extends LayoutEdge {
  points: { x: number; y: number }[]
}

export interface ChronologicalShapeScore {
  crossings: number
  siblingSplits: number
  span: number
}

export interface RefinementCandidateEvent {
  kind: 'layer-swap' | 'boundary-shift' | 'branch-shift'
  candidate: LayoutBox[]
  currentScore: ChronologicalShapeScore
  candidateScore: ChronologicalShapeScore
  clearance: boolean
  accepted: boolean
}

const SAMPLE_STEPS = 64
const INTERSECTION_EPSILON = 1e-4
const VERTICAL_GAP = 40
const MAX_CANDIDATE_EVALUATIONS = 300

/** Refine only fresh components, within the exact d3-dag layers. */
export function refineChronologicalBoxes(
  boxes: LayoutBox[],
  edges: LayoutEdge[],
  layers: ReadonlyMap<string, number>,
  onCandidate?: (event: RefinementCandidateEvent) => void
) {
  const layerBoxes = [...new Set(layers.values())]
    .sort((a, b) => a - b)
    .map((layer) => boxes.filter((box) => layers.get(box.id) === layer))
  if (!layerBoxes.length) return boxes

  const blocks = layerBoxes.map((layer) => siblingBlocks(layer, edges))
  const movableBlocks = blocks.flat()
  let current = boxes
  let best = scoreChronologicalShape(current, edges, layers)
  let evaluations = 0
  const evaluate = (
    kind: RefinementCandidateEvent['kind'],
    candidate: LayoutBox[]
  ) => {
    if (evaluations >= MAX_CANDIDATE_EVALUATIONS) return undefined
    evaluations++
    const clearance = hasClearance(candidate)
    if (!clearance) return null
    const score = scoreChronologicalShape(candidate, edges, layers)
    const accepted = isBetterChronologicalScore(score, best)
    onCandidate?.({
      kind,
      candidate,
      currentScore: best,
      candidateScore: score,
      clearance,
      accepted,
    })
    return { score, accepted }
  }

  layerSwapSearch: for (
    let layerIndex = 0;
    layerIndex < blocks.length;
    layerIndex++
  ) {
    const layerBlocks = blocks[layerIndex]
    for (let first = 0; first < layerBlocks.length; first++) {
      for (let second = first + 1; second < layerBlocks.length; second++) {
        const order = [...layerBlocks]
        ;[order[first], order[second]] = [order[second], order[first]]
        const candidate = placeLayerOrder(
          layerBoxes[layerIndex],
          order,
          current
        )
        const evaluation = evaluate('layer-swap', candidate)
        if (evaluation === undefined) break layerSwapSearch
        if (!evaluation?.accepted) continue
        current = candidate
        best = evaluation.score
        layerBlocks.splice(0, layerBlocks.length, ...order)
        second = first
      }
    }
  }

  branchSearch: for (const firstEdge of edges) {
    const source = current.find((box) => box.id === firstEdge.source)
    const intermediate = current.find((box) => box.id === firstEdge.target)
    if (!source || !intermediate) continue
    for (const upperEdge of edges.filter(
      (edge) => edge.source === intermediate.id
    )) {
      const upperTarget = current.find((box) => box.id === upperEdge.target)
      if (!upperTarget) continue
      const targetDy = upperTarget.y - intermediate.y
      if (targetDy < 0) {
        const branchIds = new Set([source.id, intermediate.id])
        const alignedCandidate = current.map((box) =>
          branchIds.has(box.id) ? { ...box, y: box.y + targetDy } : box
        )
        const alignment = evaluate('branch-shift', alignedCandidate)
        if (alignment === undefined) break branchSearch
        if (alignment?.accepted) {
          current = alignedCandidate
          best = alignment.score
        }
      }
      const intermediateLayerIndex = layerBoxes.findIndex((layer) =>
        layer.some((box) => box.id === intermediate.id)
      )
      const sourceLayerIndex = layerBoxes.findIndex((layer) =>
        layer.some((box) => box.id === source.id)
      )
      if (intermediateLayerIndex < 0 || sourceLayerIndex < 0) continue
      const intermediateBlockIndex = blocks[intermediateLayerIndex].findIndex(
        (block) => block.some((box) => box.id === intermediate.id)
      )
      const sourceBlock = blocks[sourceLayerIndex].find((block) =>
        block.some((box) => box.id === source.id)
      )
      if (intermediateBlockIndex < 0 || !sourceBlock) continue
      for (
        let destination = 0;
        destination < intermediateBlockIndex;
        destination++
      ) {
        const order = [...blocks[intermediateLayerIndex]]
        const [branchBlock] = order.splice(intermediateBlockIndex, 1)
        order.splice(destination, 0, branchBlock)
        const reordered = placeLayerOrder(
          layerBoxes[intermediateLayerIndex],
          order,
          current
        )
        const movedIntermediate = reordered.find(
          (box) => box.id === intermediate.id
        )
        if (!movedIntermediate) continue
        const dy = movedIntermediate.y - intermediate.y
        if (dy >= 0) continue
        const sourceIds = new Set(sourceBlock.map((box) => box.id))
        const candidate = reordered.map((box) =>
          sourceIds.has(box.id) ? { ...box, y: box.y + dy } : box
        )
        const evaluation = evaluate('branch-shift', candidate)
        if (evaluation === undefined) break branchSearch
        if (!evaluation?.accepted) continue
        current = candidate
        best = evaluation.score
        blocks[intermediateLayerIndex].splice(
          0,
          blocks[intermediateLayerIndex].length,
          ...order
        )
      }
    }
  }

  for (const block of movableBlocks) {
    for (const anchorId of boxes.map((box) => box.id)) {
      for (const direction of [-1, 1]) {
        const currentBlock = block.map(
          (box) => current.find((item) => item.id === box.id) ?? box
        )
        const minY = Math.min(...currentBlock.map((box) => box.y))
        const anchor = current.find((box) => box.id === anchorId)
        if (!anchor) continue
        const targetY =
          direction < 0
            ? anchor.y -
              VERTICAL_GAP -
              Math.max(...currentBlock.map((box) => box.height))
            : anchor.y + anchor.height + VERTICAL_GAP
        const dy = targetY - minY
        if (!dy) continue
        const ids = new Set(currentBlock.map((box) => box.id))
        const candidate = current.map((box) =>
          ids.has(box.id) ? { ...box, y: box.y + dy } : box
        )
        const evaluation = evaluate('boundary-shift', candidate)
        if (evaluation === undefined) return current
        if (!evaluation?.accepted) continue
        current = candidate
        best = evaluation.score
      }
    }
  }
  return current
}

export function compareChronologicalScores(
  first: ChronologicalShapeScore,
  second: ChronologicalShapeScore
) {
  return (
    first.crossings - second.crossings ||
    first.siblingSplits - second.siblingSplits ||
    first.span - second.span
  )
}

export function isBetterChronologicalScore(
  candidate: ChronologicalShapeScore,
  baseline: ChronologicalShapeScore
) {
  return (
    candidate.crossings <= baseline.crossings &&
    compareChronologicalScores(candidate, baseline) < 0
  )
}

function siblingBlocks(layer: LayoutBox[], edges: LayoutEdge[]) {
  const parent = new Map(layer.map((box) => [box.id, box.id]))
  const root = (id: string): string => {
    const value = parent.get(id)
    if (!value || value === id) return id
    const result = root(value)
    parent.set(id, result)
    return result
  }
  const children = new Map<string, Set<string>>()
  for (const { source, target } of edges) {
    const values = children.get(source) ?? new Set<string>()
    values.add(target)
    children.set(source, values)
  }
  for (const values of children.values()) {
    const siblings = [...values].filter((id) => parent.has(id))
    for (const id of siblings.slice(1)) parent.set(root(id), root(siblings[0]))
  }
  const groups = new Map<string, LayoutBox[]>()
  for (const box of layer) {
    const key = root(box.id)
    groups.set(key, [...(groups.get(key) ?? []), box])
  }
  return [...groups.values()]
    .map((group) => group.sort((a, b) => a.y - b.y))
    .sort((a, b) => a[0].y - b[0].y)
}

function placeLayerOrder(
  layer: LayoutBox[],
  order: LayoutBox[][],
  current: LayoutBox[]
) {
  let y = Math.min(...layer.map((box) => box.y))
  const replacements = new Map<string, LayoutBox>()
  for (const item of order.flat()) {
    const box = current.find((candidate) => candidate.id === item.id) ?? item
    replacements.set(box.id, { ...box, y })
    y += box.height + VERTICAL_GAP
  }
  return current.map((box) => replacements.get(box.id) ?? box)
}

function hasClearance(boxes: LayoutBox[]) {
  for (let first = 0; first < boxes.length; first++) {
    for (let second = first + 1; second < boxes.length; second++) {
      const a = boxes[first]
      const b = boxes[second]
      if (
        !(
          a.x + a.width + GAP <= b.x ||
          b.x + b.width + GAP <= a.x ||
          a.y + a.height + VERTICAL_GAP <= b.y ||
          b.y + b.height + VERTICAL_GAP <= a.y
        )
      )
        return false
    }
  }
  return true
}

export function scoreChronologicalShape(
  boxes: LayoutBox[],
  edges: LayoutEdge[],
  layers: ReadonlyMap<string, number>
): ChronologicalShapeScore {
  const byId = new Map(boxes.map((box) => [box.id, box]))
  const curves = edges.flatMap((edge) => {
    const from = byId.get(edge.source)
    const to = byId.get(edge.target)
    if (!from || !to) return []
    const x1 = from.x + from.width
    const y1 = from.y + from.height / 2
    const x4 = to.x
    const y4 = to.y + to.height / 2
    const control = Math.abs(x4 - x1) / 2
    return [
      {
        ...edge,
        points: sampleBezier(
          x1,
          y1,
          x1 + control,
          y1,
          x4 - control,
          y4,
          x4,
          y4
        ),
        span: Math.abs(y4 - y1),
      },
    ]
  })
  return {
    crossings: countCurveCrossings(curves),
    siblingSplits: countSiblingSplits(boxes, edges, layers),
    span: curves.reduce((sum, curve) => sum + curve.span, 0),
  }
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

export function countCurveCrossings(curves: readonly BezierCurve[]) {
  let count = 0
  for (let first = 0; first < curves.length; first++) {
    for (let second = first + 1; second < curves.length; second++) {
      const a = curves[first]
      const b = curves[second]
      const shared = sharedHandlePoints(a, b)
      let intersects = false
      for (let ai = 0; ai < a.points.length - 1 && !intersects; ai++) {
        for (let bi = 0; bi < b.points.length - 1 && !intersects; bi++) {
          if (
            !boundsOverlap(
              a.points[ai],
              a.points[ai + 1],
              b.points[bi],
              b.points[bi + 1]
            )
          )
            continue
          const points = segmentIntersections(
            a.points[ai],
            a.points[ai + 1],
            b.points[bi],
            b.points[bi + 1]
          )
          intersects = points.some(
            (point) =>
              !shared.some(
                (handle) => distance(point, handle) <= INTERSECTION_EPSILON
              )
          )
        }
      }
      if (intersects) count++
    }
  }
  return count
}

function boundsOverlap(
  a: { x: number; y: number },
  b: { x: number; y: number },
  c: { x: number; y: number },
  d: { x: number; y: number }
) {
  return (
    Math.max(a.x, b.x) + INTERSECTION_EPSILON >= Math.min(c.x, d.x) &&
    Math.max(c.x, d.x) + INTERSECTION_EPSILON >= Math.min(a.x, b.x) &&
    Math.max(a.y, b.y) + INTERSECTION_EPSILON >= Math.min(c.y, d.y) &&
    Math.max(c.y, d.y) + INTERSECTION_EPSILON >= Math.min(a.y, b.y)
  )
}

function sharedHandlePoints(a: BezierCurve, b: BezierCurve) {
  const result: { x: number; y: number }[] = []
  const add = (
    same: boolean,
    aPoint: { x: number; y: number },
    bPoint: { x: number; y: number }
  ) => {
    if (same && distance(aPoint, bPoint) <= INTERSECTION_EPSILON)
      result.push(aPoint)
  }
  add(a.source === b.source, a.points[0], b.points[0])
  const aEnd = a.points[a.points.length - 1]
  const bEnd = b.points[b.points.length - 1]
  add(a.target === b.target, aEnd, bEnd)
  add(a.target === b.source, aEnd, b.points[0])
  add(a.source === b.target, a.points[0], bEnd)
  return result
}

function segmentIntersections(
  a: { x: number; y: number },
  b: { x: number; y: number },
  c: { x: number; y: number },
  d: { x: number; y: number }
) {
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

const cross = (ax: number, ay: number, bx: number, by: number) =>
  ax * by - ay * bx
const distance = (a: { x: number; y: number }, b: { x: number; y: number }) =>
  Math.hypot(a.x - b.x, a.y - b.y)
