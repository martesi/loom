import {
  type ChronologicalShapeScore,
  type CrossingWorkBudget,
  createChronologicalScoreEvaluator,
} from './chronological-layout-scoring'
import type { LayoutBox, LayoutEdge } from './layout'
import { GAP } from './staging-obstacles'

export type { ChronologicalShapeScore } from './chronological-layout-scoring'
export {
  countCurveCrossings,
  scoreChronologicalShape,
} from './chronological-layout-scoring'

export interface RefinementCandidateEvent {
  kind: 'layer-swap' | 'boundary-shift' | 'branch-shift'
  candidate: LayoutBox[]
  currentScore: ChronologicalShapeScore
  candidateScore: ChronologicalShapeScore
  clearance: boolean
  accepted: boolean
}

const VERTICAL_GAP = 40
const MAX_CANDIDATE_EVALUATIONS = 300
const MAX_CROSSING_WORK_UNITS = 300_000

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
  const workBudget: CrossingWorkBudget = {
    remaining: MAX_CROSSING_WORK_UNITS,
  }
  const score = createChronologicalScoreEvaluator(edges, layers)
  const initialScore = score(current, workBudget)
  if (!initialScore) return boxes
  let best: ChronologicalShapeScore = initialScore
  let evaluations = 0
  const evaluate = (
    kind: RefinementCandidateEvent['kind'],
    candidate: LayoutBox[]
  ) => {
    if (evaluations >= MAX_CANDIDATE_EVALUATIONS) return undefined
    evaluations++
    const clearance = hasClearance(candidate)
    if (!clearance) return null
    const candidateScore = score(candidate, workBudget)
    if (!candidateScore) return undefined
    const accepted = isBetterChronologicalScore(candidateScore, best)
    onCandidate?.({
      kind,
      candidate,
      currentScore: best,
      candidateScore,
      clearance,
      accepted,
    })
    return { score: candidateScore, accepted }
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
