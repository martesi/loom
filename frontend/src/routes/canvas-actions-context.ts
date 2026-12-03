import type { Node } from '@xyflow/react'
import type { Dispatch, SetStateAction } from 'react'
import type {
  CanvasData,
  ImageInfo,
  RelationshipInfo,
} from '../../bindings/loom/internal/service'
import type { CanvasBoardOwner } from '../components/canvas/canvas-board-owner'
import type { AssetLayout } from '../lib/asset-views'
import type { Selection } from '../lib/selection'

export interface NavigatorModeRequest {
  mode: 'all' | 'folders'
  layout?: AssetLayout
  densityDelta?: -1 | 1
  request: number
}

export interface RevealRequest {
  id: number
  folder: string | null
  preserveSelection?: boolean
}

export interface AssetDialogTarget {
  repoPath: string
  ids: number[]
  preserveSelection?: boolean
  returnFocusTo?: HTMLElement | null
}

export interface LifecycleDialogTarget extends AssetDialogTarget {
  origin: Selection['surface']
  preserveSelection: boolean
}

export interface AssetActionTarget extends AssetDialogTarget {
  origin: Selection['surface']
  records?: readonly {
    id: number
    archived: boolean
    trashed: boolean
    missing?: boolean
    fileName?: string
    filePath?: string
  }[]
}

export interface CanvasActionsContext {
  assetTarget?: AssetActionTarget
  owner: CanvasBoardOwner
  repoPath: string
  importInput: { current: HTMLInputElement | null }
  assetsOpen: boolean
  assetsPinned: boolean
  openAssets: () => void
  toggleAssets: () => void
  closeAssets: () => void
  setAssetsPinned: Dispatch<SetStateAction<boolean>>
  inspectorOpen: boolean
  inspectorPinned: boolean
  openInspector: () => void
  toggleInspector: () => void
  closeInspector: () => void
  setInspectorPinned: Dispatch<SetStateAction<boolean>>
  toggleFocusMode: () => void
  openSettings: (section?: 'appearance' | 'keyboard') => void
  setPromptLibraryOpen: Dispatch<SetStateAction<boolean>>
  openPalette: (shortcuts?: boolean, initialQuery?: string) => void
  reload: () => Promise<void>
  reloadForTarget?: (
    repoPath: string,
    preserveSelection?: boolean
  ) => Promise<void>
  setRepoOpenRequest: Dispatch<SetStateAction<number>>
  setNavigatorModeRequest: Dispatch<SetStateAction<NavigatorModeRequest | null>>
  setSearchFocusRequest: Dispatch<SetStateAction<number>>
  displayNodes: Node[]
  cameraIntent?: {
    version(): number
    reserve(): number
    releaseReservation(intent: number): void
  }
  canFitSelection: boolean
  canArrangeSelection: boolean
  fitAll: () => Promise<void>
  fitSelection: () => Promise<void>
  resetZoom: () => Promise<void>
  zoomBy: (factor: number) => Promise<void>
  arrange: (nodeIds?: string[]) => Promise<void>
  selectedCanvasNodeIds: string[]
  visible: { current: number[] }
  selection: Selection
  selectAssets: (ids: number[]) => void
  setSelection: Dispatch<SetStateAction<Selection>>
  data: CanvasData
  alignHorizontal: () => Promise<void>
  alignVertical: () => Promise<void>
  selectedIds: () => number[]
  confirmTrash: (
    ids: number[],
    options?: {
      repoPath?: string
      preserveSelection?: boolean
      returnFocusTo?: HTMLElement | null
    }
  ) => void
  remove: (purge: boolean, target?: AssetActionTarget) => Promise<void>
  selectedImageRecords: ImageInfo[]
  handlePreview: (node: Node) => void
  handleLocate: (node: Node) => void
  setReveal: Dispatch<SetStateAction<RevealRequest | null>>
  go: (
    id: number,
    folder?: boolean,
    options?: { repoPath?: string; preserveSelection?: boolean }
  ) => Promise<void>
  requestInspectorCommand: (command: string) => void
  setCompressTarget: Dispatch<SetStateAction<AssetDialogTarget | null>>
  setExpanded: Dispatch<SetStateAction<number | null>>
  expanded: number | null
  canNavigateRelationship: boolean
  relationshipActions: RelationshipInfo[]
  canRemoveRelationship: boolean
  paste: () => Promise<void>
  undoActions: {
    undo: () => Promise<void>
    redo: () => Promise<void>
  }
}

export function resolveAssetActionTarget(context: CanvasActionsContext) {
  const target = context.assetTarget
  const ids = target ? [...target.ids] : context.selectedIds()
  const repoPath = target?.repoPath ?? context.repoPath
  const origin = target?.origin ?? context.selection.surface
  const records = target
    ? (target.records ??
      (context.data.images ?? []).filter((image) =>
        target.ids.includes(image.id)
      ))
    : context.selectedImageRecords
  const refresh = () =>
    context.reloadForTarget
      ? context.reloadForTarget(repoPath, Boolean(target))
      : context.reload()
  return {
    ids,
    repoPath,
    origin,
    records,
    isItemTarget: Boolean(target),
    returnFocusTo: target?.returnFocusTo ?? null,
    refresh,
  }
}
