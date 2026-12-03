import type { Node, Viewport } from '@xyflow/react'
import { layoutChronologicalGraph } from '../../lib/chronological-layout'
import { DEFAULT_GROUP_SPACING } from '../../lib/group-spacing'
import type { CanvasProjectionState } from './canvas-projection'

/** Stage loose images centrally, then place linked components outside them. */
export function spreadEditLayout(state: CanvasProjectionState): Node[] {
  const connected = new Set(state.viewNodes.map((node) => node.id))
  const loose = state.nodes.filter((node) => !connected.has(node.id))
  const sizes = loose.map((node) => ({
    id: node.id,
    width: node.width ?? node.measured?.width ?? 150,
    height: node.height ?? node.measured?.height ?? 110,
  }))
  const staged = layoutChronologicalGraph({
    nodes: sizes,
    edges: [],
    stagingCenter: { x: 0, y: 0 },
  }).staged
  if (!staged.length) {
    const displayed = new Map(state.viewNodes.map((node) => [node.id, node]))
    return state.nodes.map((node) => displayed.get(node.id) ?? node)
  }
  const positions = new Map(
    staged.map((box) => [box.id, { x: box.x, y: box.y }])
  )
  if (
    staged.some(
      (box) =>
        !Number.isFinite(box.x) ||
        !Number.isFinite(box.y) ||
        !Number.isFinite(box.width) ||
        !Number.isFinite(box.height) ||
        box.width < 0 ||
        box.height < 0
    )
  )
    throw new Error('invalid staged image bounds')
  const center = {
    x:
      (Math.min(...staged.map((box) => box.x)) +
        Math.max(...staged.map((box) => box.x + box.width))) /
      2,
    y:
      (Math.min(...staged.map((box) => box.y)) +
        Math.max(...staged.map((box) => box.y + box.height))) /
      2,
  }
  const centralBounds = {
    left: Math.min(...staged.map((box) => box.x)),
    right: Math.max(...staged.map((box) => box.x + box.width)),
    top: Math.min(...staged.map((box) => box.y)),
    bottom: Math.max(...staged.map((box) => box.y + box.height)),
  }
  const placed: { left: number; right: number; top: number; bottom: number }[] =
    []
  state.projection.components.forEach((component, index) => {
    const boxes = component.boxes
    if (!boxes.length) return
    if (
      boxes.some(
        (box) =>
          !Number.isFinite(box.x) ||
          !Number.isFinite(box.y) ||
          !Number.isFinite(box.width) ||
          !Number.isFinite(box.height) ||
          box.width < 0 ||
          box.height < 0
      )
    )
      throw new Error('invalid connected cluster bounds')
    const minX = Math.min(...boxes.map((box) => box.x))
    const maxX = Math.max(...boxes.map((box) => box.x + box.width))
    const minY = Math.min(...boxes.map((box) => box.y))
    const maxY = Math.max(...boxes.map((box) => box.y + box.height))
    const width = maxX - minX
    const height = maxY - minY
    const angle = (2 * Math.PI * index) / state.projection.components.length
    const gap = state.groupSpacing ?? DEFAULT_GROUP_SPACING
    const direction = { x: Math.cos(angle), y: Math.sin(angle) }
    let radius = Math.max(
      Math.abs(Math.cos(angle)) *
        ((centralBounds.right - centralBounds.left) / 2) +
        Math.abs(Math.sin(angle)) *
          ((centralBounds.bottom - centralBounds.top) / 2) +
        Math.hypot(width, height) / 2 +
        gap,
      gap
    )
    let left = 0
    let top = 0
    const obstacles = [centralBounds, ...placed]
    let placedCluster = false
    for (let pass = 0; pass <= obstacles.length; pass++) {
      const targetX = center.x + direction.x * radius
      const targetY = center.y + direction.y * radius
      left = targetX - width / 2
      top = targetY - height / 2
      const candidate = { left, right: left + width, top, bottom: top + height }
      const obstacleGap = (other: typeof candidate) =>
        other === centralBounds ? 120 : gap
      const clear = (other: typeof candidate) => {
        const clearance = obstacleGap(other)
        return (
          candidate.left >= other.right + clearance ||
          candidate.right + clearance <= other.left ||
          candidate.top >= other.bottom + clearance ||
          candidate.bottom + clearance <= other.top
        )
      }
      const collisions = obstacles.filter((obstacle) => !clear(obstacle))
      if (!collisions.length) {
        placed.push(candidate)
        placedCluster = true
        break
      }
      const nextRadius = Math.max(
        ...collisions.map((obstacle) => {
          const gap = obstacleGap(obstacle)
          const horizontal =
            direction.x > 1e-9
              ? (obstacle.right + gap + width / 2 - center.x) / direction.x
              : direction.x < -1e-9
                ? (center.x + width / 2 + gap - obstacle.left) / -direction.x
                : Infinity
          const vertical =
            direction.y > 1e-9
              ? (obstacle.bottom + gap + height / 2 - center.y) / direction.y
              : direction.y < -1e-9
                ? (center.y + height / 2 + gap - obstacle.top) / -direction.y
                : Infinity
          const clearances = [horizontal, vertical].filter(
            (clearance) => Number.isFinite(clearance) && clearance > radius
          )
          const clearance = Math.min(...clearances)
          if (!Number.isFinite(clearance))
            throw new Error('unable to clear Edit cluster obstacle')
          return clearance
        })
      )
      radius = nextRadius + Math.max(1, Math.abs(nextRadius)) * 1e-12
      if (!Number.isFinite(radius))
        throw new Error('unable to place Edit cluster')
    }
    if (!placedCluster) throw new Error('unable to place Edit cluster')
    for (const box of boxes)
      positions.set(box.id, { x: left + box.x - minX, y: top + box.y - minY })
  })
  return state.nodes.map((node) => {
    const position = positions.get(node.id)
    if (!position) throw new Error(`missing layout position for ${node.id}`)
    return { ...node, position }
  })
}

export function centeredViewport(
  nodes: readonly Node[],
  viewport: Viewport,
  size: { width: number; height: number }
): Viewport {
  if (!nodes.length) return viewport
  const minX = Math.min(...nodes.map((node) => node.position.x))
  const maxX = Math.max(
    ...nodes.map(
      (node) => node.position.x + (node.width ?? node.measured?.width ?? 150)
    )
  )
  const minY = Math.min(...nodes.map((node) => node.position.y))
  const maxY = Math.max(
    ...nodes.map(
      (node) => node.position.y + (node.height ?? node.measured?.height ?? 110)
    )
  )
  return {
    x: size.width / 2 - ((minX + maxX) / 2) * viewport.zoom,
    y: size.height / 2 - ((minY + maxY) / 2) * viewport.zoom,
    zoom: viewport.zoom,
  }
}
