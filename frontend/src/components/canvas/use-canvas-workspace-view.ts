import type { Edge, Node, ReactFlowInstance } from '@xyflow/react'
import type { Dispatch, MutableRefObject, SetStateAction } from 'react'
import type { CanvasData } from '../../../bindings/loom/internal/service'
import type { RevealRequest } from '../../routes/canvas-actions-context'
import {
  alignCanvas,
  arrangeCanvas,
  validateRelationshipTarget,
} from './canvas-board-operations'
import type { CanvasMenuState } from './canvas-context-menu-items'
import type { useCanvasBoardModel } from './use-canvas-board-model'
import type { useCanvasCamera } from './use-canvas-camera'
import type { PreviewOrigin } from './use-canvas-preview'

interface Props {
  repoPath: string
  flow: ReactFlowInstance
  host: MutableRefObject<HTMLDivElement | null>
  camera: ReturnType<typeof useCanvasCamera>
  boardModel: ReturnType<typeof useCanvasBoardModel>
  data: CanvasData
  nodes: Node[]
  edges: Edge[]
  displayNodes: Node[]
  isCanvasNodeSelected: (node: Node) => boolean
  groupMembers: (id: number) => number[]
  reload: () => Promise<void>
  report: (error: unknown) => void
  selectAssets: (ids: number[]) => void
  openAssets: () => void
  setMenu: Dispatch<SetStateAction<CanvasMenuState | null>>
  setReveal: Dispatch<SetStateAction<RevealRequest | null>>
  setPreviewImageId: Dispatch<SetStateAction<number | null>>
  setPreviewOrigin: Dispatch<SetStateAction<PreviewOrigin | null>>
  setPreviewFolderOrder: Dispatch<SetStateAction<number[] | null>>
  setFocusCanvas: Dispatch<SetStateAction<boolean>>
}

/** Coordinates canvas alignment, zoom, locate, and folder preview actions. */
export function useCanvasWorkspaceView({
  repoPath,
  flow,
  host,
  camera,
  boardModel,
  data,
  nodes,
  edges,
  displayNodes,
  isCanvasNodeSelected,
  groupMembers,
  reload,
  report,
  selectAssets,
  openAssets,
  setMenu,
  setReveal,
  setPreviewImageId,
  setPreviewOrigin,
  setPreviewFolderOrder,
  setFocusCanvas,
}: Props) {
  const validTarget = (source: number, id: string) =>
    validateRelationshipTarget(source, id, data, groupMembers)
  const arrange = (nodeIds?: string[]) =>
    boardModel.owner.getMode() !== 'legacy'
      ? boardModel.arrangeEdit(nodeIds)
      : arrangeCanvas(repoPath, nodes, edges, data, reload, nodeIds)
  const alignHorizontal = () =>
    alignCanvas('horizontal', repoPath, displayNodes, data, reload)
  const alignVertical = () =>
    alignCanvas('vertical', repoPath, displayNodes, data, reload)

  function handleLocate(node: Node) {
    setMenu(null)
    openAssets()
    const imageId = Number(node.id)
    selectAssets([imageId])
    setReveal({ id: imageId, folder: null })
    const live = boardModel.mode === 'legacy' ? node : flow.getNode(node.id)
    if (!live) return
    void camera
      .center(
        live.position.x + (live.measured?.width ?? live.width ?? 150) / 2,
        live.position.y + (live.measured?.height ?? live.height ?? 110) / 2
      )
      .catch(report)
  }

  function handlePreview(node: Node) {
    setPreviewOrigin({ surface: 'canvas' })
    setPreviewFolderOrder(null)
    setPreviewImageId(Number(node.id))
  }

  function handleFolderPreview(
    imageId: number,
    folder: string,
    orderedIds: number[]
  ) {
    setPreviewOrigin({ surface: 'folder', folder })
    setPreviewFolderOrder(orderedIds)
    setPreviewImageId(imageId)
  }

  const fitAll = async () => {
    await camera.fit(displayNodes, true)
  }
  const fitSelection = async () => {
    await camera.fit(displayNodes.filter(isCanvasNodeSelected))
  }
  const resetZoom = async () => {
    await camera.camera.move(async () => {
      const viewport = flow.getViewport()
      const x = (host.current?.clientWidth ?? 0) / 2
      const y = (host.current?.clientHeight ?? 0) / 2
      return {
        x: x - (x - viewport.x) / viewport.zoom,
        y: y - (y - viewport.y) / viewport.zoom,
        zoom: 1,
      }
    })
  }
  const zoomBy = async (factor: number) => {
    await camera.camera.move(async () => ({
      ...flow.getViewport(),
      zoom: Math.max(0.05, Math.min(4, flow.getZoom() * factor)),
    }))
  }

  function toggleFocusMode() {
    setFocusCanvas((focused) => !focused)
    requestAnimationFrame(() => host.current?.focus())
  }

  return {
    validTarget,
    arrange,
    alignHorizontal,
    alignVertical,
    handleLocate,
    handlePreview,
    handleFolderPreview,
    fitAll,
    fitSelection,
    resetZoom,
    zoomBy,
    toggleFocusMode,
  }
}
