import type { ReactFlowInstance } from '@xyflow/react'
import type { Dispatch, MutableRefObject, SetStateAction } from 'react'
import { useEffect, useRef } from 'react'
import {
  ImageService,
  SystemService,
} from '../../../bindings/loom/internal/service'
import { readMedia } from '../../lib/clipboard'
import { type Selection, sameSelection } from '../../lib/selection'
import type {
  AssetActionTarget,
  LifecycleDialogTarget,
  RevealRequest,
} from '../../routes/canvas-actions-context'
import type { CanvasBoardOwner } from './canvas-board-owner'
import type { useCanvasCamera } from './use-canvas-camera'

interface Props {
  repoPath: string
  owner: CanvasBoardOwner
  flow: ReactFlowInstance
  camera?: ReturnType<typeof useCanvasCamera>
  selection: Selection
  setSelection: Dispatch<SetStateAction<Selection>>
  selectedIds: () => number[]
  reload: () => Promise<void>
  setExpanded: Dispatch<SetStateAction<number | null>>
  openAssets: () => void
  selectAssets: (ids: number[]) => void
  setReveal: Dispatch<SetStateAction<RevealRequest | null>>
  center: () => { x: number; y: number }
  purgeTarget: LifecycleDialogTarget | null
  trashTarget: LifecycleDialogTarget | null
  setPurgeTarget: Dispatch<SetStateAction<LifecycleDialogTarget | null>>
  setTrashTarget: Dispatch<SetStateAction<LifecycleDialogTarget | null>>
  lifecyclePendingRef: MutableRefObject<boolean>
  setLifecyclePending: Dispatch<SetStateAction<boolean>>
  pendingRecentAction: MutableRefObject<string | null>
  preserveSelectionOnRefreshRef?: MutableRefObject<boolean>
  setRecentActionIds: Dispatch<SetStateAction<string[]>>
  setError: Dispatch<SetStateAction<string>>
  report?: (error: unknown) => void
}

export function useCanvasAssetOperations({
  repoPath,
  owner,
  flow,
  camera,
  selection,
  setSelection,
  selectedIds,
  reload,
  setExpanded,
  openAssets,
  selectAssets,
  setReveal,
  center,
  purgeTarget,
  trashTarget,
  setPurgeTarget,
  setTrashTarget,
  lifecyclePendingRef,
  setLifecyclePending,
  pendingRecentAction,
  preserveSelectionOnRefreshRef,
  setRecentActionIds,
  setError,
  report,
}: Props) {
  const currentRepoPathRef = useRef(repoPath)
  const scopeRef = useRef(0)
  const lifecycleRunRef = useRef(0)
  if (currentRepoPathRef.current !== repoPath) {
    currentRepoPathRef.current = repoPath
    scopeRef.current++
    lifecycleRunRef.current++
  }
  const navigationActive = useRef(true)
  const navigation = useRef({ generation: 0, owner, repoPath, selection })
  const previous = navigation.current
  if (
    previous.owner !== owner ||
    previous.repoPath !== repoPath ||
    !sameSelection(previous.selection, selection)
  ) {
    navigation.current = {
      generation: previous.generation + 1,
      owner,
      repoPath,
      selection,
    }
  }
  useEffect(() => {
    navigationActive.current = true
    return () => {
      navigationActive.current = false
      navigation.current.generation++
      scopeRef.current++
      lifecycleRunRef.current++
    }
  }, [])
  // A retained callback must keep the revision from the render that created it.
  const modeRevision = owner.getModeRevision()
  const reportError =
    report ??
    ((cause: unknown) => {
      setError(cause instanceof Error ? cause.message : String(cause))
    })

  async function go(
    id: number,
    folder = false,
    options?: { repoPath?: string; preserveSelection?: boolean }
  ) {
    const targetRepoPath = options?.repoPath ?? currentRepoPathRef.current
    if (targetRepoPath !== currentRepoPathRef.current) return
    const operationScope = scopeRef.current
    const cameraVersion = camera?.camera.version()
    const isOwnerCurrent = () =>
      navigationActive.current &&
      scopeRef.current === operationScope &&
      currentRepoPathRef.current === targetRepoPath &&
      navigation.current.owner === owner &&
      navigation.current.repoPath === targetRepoPath &&
      owner.isActive?.() !== false &&
      owner.getModeRevision() === modeRevision
    if (!isOwnerCurrent()) return
    const request = ++navigation.current.generation
    const isCurrent = () =>
      navigation.current.generation === request && isOwnerCurrent()
    const image = await ImageService.GetImage(targetRepoPath, id)
    if (!isCurrent() || !image) return
    const mode = owner.getMode()
    const node = mode === 'legacy' ? undefined : flow.getNode(String(id))
    if (!isCurrent()) return
    if (folder || (mode === 'legacy' ? !image.placed : !node)) {
      openAssets()
      if (!isCurrent()) return
      if (!options?.preserveSelection) selectAssets([id])
      if (!isCurrent()) return
      setReveal({
        id,
        folder: folder
          ? image.filePath
              .slice(targetRepoPath.length + 1)
              .split('/')
              .slice(0, -1)
              .join('/')
          : null,
        preserveSelection: options?.preserveSelection,
      })
      return
    }
    setExpanded(null)
    if (!isCurrent()) return
    setSelection({ surface: 'canvas', ids: [id], edges: [], group: null })
    if (!isCurrent() || (camera && camera.camera.version() !== cameraVersion))
      return
    const zoom = flow.getZoom()
    if (!isCurrent()) return
    const x = node
      ? node.position.x + (node.measured?.width ?? node.width ?? 150) / 2
      : image.canvasX + 75
    const y = node
      ? node.position.y + (node.measured?.height ?? node.height ?? 110) / 2
      : image.canvasY + 55
    if (camera) await camera.center(x, y)
    else await flow.setCenter(x, y, { zoom })
  }

  async function paste(
    media?: Awaited<ReturnType<typeof readMedia>>,
    surface = selection.surface
  ) {
    const point = center()
    const desktopClipboard = !media && !(await SystemService.IsServerMode())
    const { ids, canvas } = await owner.execute(async () => {
      const canvas = surface === 'canvas' && owner.allows('canvas-drop')
      const ids = desktopClipboard
        ? await ImageService.PasteNativeFiles(
            repoPath,
            canvas,
            point.x,
            point.y
          )
        : await ImageService.ImportMedia(
            repoPath,
            media ?? (await readMedia()),
            canvas,
            point.x,
            point.y
          )
      await reload()
      return { ids, canvas }
    })
    setSelection({
      surface: canvas ? 'canvas' : 'assets',
      ids: ids ?? [],
      edges: [],
      group: null,
    })
    if (!canvas && ids?.length) setReveal({ id: ids[0], folder: null })
  }

  async function importMedia(media: Awaited<ReturnType<typeof readMedia>>) {
    await showImportedAssets(
      await ImageService.ImportMedia(repoPath, media, false, 0, 0)
    )
  }

  async function pickImportFiles(browserPicker: () => void) {
    if (await SystemService.IsServerMode()) {
      browserPicker()
      return
    }
    await showImportedAssets(await ImageService.ImportNativePicker(repoPath))
  }

  async function showImportedAssets(ids: number[] | null) {
    if (!ids?.length) return
    await reload()
    setSelection({ surface: 'assets', ids, edges: [], group: null })
    setReveal({ id: ids[0], folder: null })
  }

  async function reloadForTarget(
    targetRepoPath: string,
    preserveSelection = false
  ) {
    if (targetRepoPath !== currentRepoPathRef.current) return
    const operationScope = scopeRef.current
    if (preserveSelection && preserveSelectionOnRefreshRef) {
      preserveSelectionOnRefreshRef.current = true
    }
    await reload().then(
      () => undefined,
      (cause: unknown) => {
        if (
          preserveSelectionOnRefreshRef &&
          scopeRef.current === operationScope &&
          currentRepoPathRef.current === targetRepoPath
        ) {
          preserveSelectionOnRefreshRef.current = false
        }
        throw cause
      }
    )
  }

  async function remove(purge: boolean, target?: AssetActionTarget) {
    const ids = [...(target?.ids ?? selectedIds())]
    const targetRepoPath = target?.repoPath ?? currentRepoPathRef.current
    const origin = target?.origin ?? selection.surface
    const preserveSelection = Boolean(target)
    if (targetRepoPath !== currentRepoPathRef.current) return
    if (purge) {
      if (owner.getMode() !== 'legacy' && origin !== 'assets') return
      if (ids.length) {
        setPurgeTarget({
          repoPath: targetRepoPath,
          ids,
          origin,
          preserveSelection,
          ...(target?.returnFocusTo
            ? { returnFocusTo: target.returnFocusTo }
            : {}),
        })
      }
      return
    }
    if (origin === 'assets') {
      confirmTrash(ids, {
        repoPath: targetRepoPath,
        preserveSelection,
        ...(target?.returnFocusTo
          ? { returnFocusTo: target.returnFocusTo }
          : {}),
      })
      return
    }
    if (!target && selection.edges.length) {
      if (!owner.allows('relationship')) return
      await ImageService.UnlinkSources(targetRepoPath, selection.edges)
    } else return
    setSelection({ ...selection, ids: [], edges: [], group: null })
    await reload()
  }

  function confirmTrash(
    ids: number[],
    options?: {
      repoPath?: string
      preserveSelection?: boolean
      returnFocusTo?: HTMLElement | null
    }
  ) {
    const targetRepoPath = options?.repoPath ?? currentRepoPathRef.current
    if (!ids.length || targetRepoPath !== currentRepoPathRef.current) return
    setTrashTarget({
      repoPath: targetRepoPath,
      ids: [...ids],
      origin: 'assets',
      preserveSelection: options?.preserveSelection ?? false,
      ...(options?.returnFocusTo
        ? { returnFocusTo: options.returnFocusTo }
        : {}),
    })
  }

  async function runLifecycleTarget({
    target,
    clearTarget,
    executeService,
    reloadFailureMessage,
    operationName,
  }: {
    target: LifecycleDialogTarget | null
    clearTarget: Dispatch<SetStateAction<LifecycleDialogTarget | null>>
    executeService: (
      targetPath: string,
      ids: number[],
      isCurrent: () => boolean
    ) => Promise<boolean>
    reloadFailureMessage: string
    operationName: string
  }) {
    if (!target?.ids.length || lifecyclePendingRef.current) return
    if (target.repoPath !== currentRepoPathRef.current) return
    const operationScope = scopeRef.current
    const isCurrent = () =>
      scopeRef.current === operationScope &&
      currentRepoPathRef.current === target.repoPath
    const run = ++lifecycleRunRef.current
    const ids = [...target.ids]
    lifecyclePendingRef.current = true
    setLifecyclePending(true)
    await executeService(target.repoPath, ids, isCurrent)
      .then(
        async (executed) => {
          if (!executed || !isCurrent()) return
          clearTarget((current) => (current === target ? null : current))
          setSelection((current) => {
            const remaining = current.ids.filter((id) => !ids.includes(id))
            return remaining.length === current.ids.length
              ? current
              : { ...current, ids: remaining }
          })
          if (target.preserveSelection && preserveSelectionOnRefreshRef) {
            preserveSelectionOnRefreshRef.current = true
          }
          await reload().then(
            () => {
              if (isCurrent()) completeLifecycleAction()
            },
            (cause: unknown) => {
              if (preserveSelectionOnRefreshRef && isCurrent()) {
                preserveSelectionOnRefreshRef.current = false
              }
              console.error(`asset ${operationName} refresh failed`, {
                repoPath: target.repoPath,
                cause,
              })
              if (isCurrent()) setError(reloadFailureMessage)
            }
          )
        },
        (cause: unknown) => {
          if (!isCurrent()) {
            console.error(
              `asset ${operationName} failed after repository switch`,
              { repoPath: target.repoPath, cause }
            )
            return
          }
          pendingRecentAction.current = null
          console.error(`asset ${operationName} failed`, { cause })
          reportError(cause)
        }
      )
      .finally(() => {
        if (isCurrent() && lifecycleRunRef.current === run) {
          lifecyclePendingRef.current = false
          setLifecyclePending(false)
        }
      })
  }

  async function finishTrash() {
    const target = trashTarget
    await runLifecycleTarget({
      target,
      clearTarget: setTrashTarget,
      executeService: async (targetPath, ids) => {
        await ImageService.TrashImages(targetPath, ids)
        return true
      },
      reloadFailureMessage: `${target?.ids.length ?? 0} assets moved to Trash, but the current view could not be refreshed.`,
      operationName: 'trash',
    })
  }

  async function confirmPurge() {
    const target = purgeTarget
    if (!target || (owner.getMode() !== 'legacy' && target.origin !== 'assets'))
      return
    await runLifecycleTarget({
      target,
      clearTarget: setPurgeTarget,
      executeService: (targetPath, ids, isCurrent) =>
        owner.execute(async () => {
          if (
            !isCurrent() ||
            (owner.getMode() !== 'legacy' && target.origin !== 'assets')
          )
            return false
          await ImageService.PurgeImages(targetPath, ids)
          return true
        }),
      reloadFailureMessage:
        'Assets were purged, but the current view could not be refreshed.',
      operationName: 'purge',
    })
  }

  function completeLifecycleAction() {
    const actionId = pendingRecentAction.current
    pendingRecentAction.current = null
    if (actionId)
      setRecentActionIds((ids) =>
        [actionId, ...ids.filter((id) => id !== actionId)].slice(0, 6)
      )
  }

  return {
    go,
    paste,
    importMedia,
    pickImportFiles,
    remove,
    confirmTrash,
    finishTrash,
    confirmPurge,
    reloadForTarget,
  }
}
