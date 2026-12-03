import { t } from '@lingui/core/macro'
import type { Dispatch, MutableRefObject, SetStateAction } from 'react'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { CanvasAction } from '../../lib/action-catalog'
import { clearAssetSearch, loadAssetSearch } from '../../lib/asset-search'
import { sameSelection } from '../../lib/selection'
import {
  readShortcutOverrides,
  shortcutOverridesEvent,
} from '../../lib/shortcut-overrides'
import { canvasAssetActions } from '../../routes/canvas-actions-assets'
import type {
  AssetActionTarget,
  CanvasActionsContext,
  LifecycleDialogTarget,
} from '../../routes/canvas-actions-context'
import { canvasSelectionActions } from '../../routes/canvas-actions-selection'
import { canvasViewActions } from '../../routes/canvas-actions-view'
import { canvasWorkspaceActions } from '../../routes/canvas-actions-workspace'
import {
  allowsCanvasAction,
  canvasActionCapability,
} from './canvas-mode-policy'
import type { PaletteAsset } from './command-palette'

const assetItemMenuActionIds = new Set([
  'show-in-folders',
  'copy-original',
  // No converter is registered in this build (CopyMedia/CopyNative converted=true always fails),
  // so keep copy-converted in the global shortcut catalog without exposing it in item menus.
  'archive-selection',
  'unarchive-selection',
  'trash-selection',
  'restore-from-trash',
  'purge-selection',
  'compress-selection',
])

interface Props {
  context: CanvasActionsContext
  report: (error: unknown) => void
  paletteOpen: boolean
  setPaletteOpen: Dispatch<SetStateAction<boolean>>
  setRecentActionIds: Dispatch<SetStateAction<string[]>>
  pendingRecentAction: MutableRefObject<string | null>
  trashTarget?: LifecycleDialogTarget | null
  purgeTarget?: LifecycleDialogTarget | null
  host: MutableRefObject<HTMLDivElement | null>
  paletteAssetRequest: number
  paletteAssetMode?: boolean
  refresh?: number
  setPaletteAssets: Dispatch<SetStateAction<PaletteAsset[]>>
  setPaletteAssetsLoading: Dispatch<SetStateAction<boolean>>
  setPaletteAssetsError: Dispatch<SetStateAction<boolean>>
}

export function useCanvasActionSystem({
  context,
  report,
  paletteOpen,
  setPaletteOpen,
  setRecentActionIds,
  pendingRecentAction,
  trashTarget = null,
  purgeTarget = null,
  host,
  paletteAssetRequest,
  paletteAssetMode = false,
  refresh = 0,
  setPaletteAssets,
  setPaletteAssetsLoading,
  setPaletteAssetsError,
}: Props) {
  const currentRepoPathRef = useRef(context.repoPath)
  const scopeRef = useRef(0)
  if (currentRepoPathRef.current !== context.repoPath) {
    currentRepoPathRef.current = context.repoPath
    scopeRef.current++
  }
  useEffect(() => {
    return () => {
      scopeRef.current++
    }
  }, [])
  const [shortcutOverrides, setShortcutOverrides] = useState(
    readShortcutOverrides
  )
  const paletteIntent = useRef({ selection: context.selection, revision: 0 })
  useEffect(() => () => clearAssetSearch(context.repoPath), [context.repoPath])
  if (!sameSelection(paletteIntent.current.selection, context.selection)) {
    paletteIntent.current.selection = context.selection
    paletteIntent.current.revision++
  }
  useEffect(() => {
    const sync = () => setShortcutOverrides(readShortcutOverrides())
    window.addEventListener(shortcutOverridesEvent, sync)
    return () => window.removeEventListener(shortcutOverridesEvent, sync)
  }, [])
  function applyActionPolicy(action: CanvasAction): CanvasAction {
    const allowed = allowsCanvasAction(context.owner.getMode(), action.id)
    return {
      ...action,
      shortcut: shortcutOverrides[action.id] ?? action.shortcut,
      enabled: action.enabled && allowed,
      disabledReason: allowed
        ? action.disabledReason
        : context.owner.getMode() === 'edit'
          ? t`Not available in Edit mode`
          : t`Available in Edit mode`,
      execute: () => {
        const capability = canvasActionCapability(action.id)
        if (!allowsCanvasAction(context.owner.getMode(), action.id)) return
        // Other actions may own their own queue, such as paste and history.
        if (capability !== 'geometry' && capability !== 'relationship')
          return action.execute()
        return context.owner.execute(async () => {
          if (allowsCanvasAction(context.owner.getMode(), action.id))
            await action.execute()
        })
      },
    }
  }
  const baseActionCatalog: CanvasAction[] = [
    ...canvasWorkspaceActions(context),
    ...canvasViewActions(context),
    ...canvasSelectionActions(context),
    ...canvasAssetActions(context),
  ]
  const actionCatalog: CanvasAction[] = baseActionCatalog.map(applyActionPolicy)
  const defaultShortcuts = Object.fromEntries(
    baseActionCatalog.flatMap((action) =>
      action.shortcut ? [[action.id, action.shortcut] as const] : []
    )
  )
  const actionById = new Map(actionCatalog.map((action) => [action.id, action]))
  const actionRef = useRef(actionCatalog)
  actionRef.current = actionCatalog

  function executeAction(action: CanvasAction) {
    const currentAction = actionRef.current.find(
      (item) => item.id === action.id
    )
    if (
      !currentAction?.enabled ||
      !allowsCanvasAction(context.owner.getMode(), action.id)
    )
      return Promise.resolve()
    return Promise.resolve(currentAction.execute()).catch(report)
  }
  function executeActionById(id: string) {
    const action = actionById.get(id)
    if (action) void executeAction(action)
  }
  function itemActionsFor(target: AssetActionTarget): CanvasAction[] {
    const capturedScope = scopeRef.current
    const isTargetCurrent = () =>
      scopeRef.current === capturedScope &&
      currentRepoPathRef.current === target.repoPath
    const itemContext: CanvasActionsContext = {
      ...context,
      repoPath: target.repoPath,
      assetTarget: {
        repoPath: target.repoPath,
        ids: [...target.ids],
        origin: target.origin,
        records: target.records ? [...target.records] : undefined,
        returnFocusTo: target.returnFocusTo,
      },
      go: (id, folder, options) =>
        context.go(id, folder, {
          repoPath: options?.repoPath ?? target.repoPath,
          preserveSelection: options?.preserveSelection ?? true,
        }),
      remove: (purge, explicitTarget) =>
        context.remove(purge, explicitTarget ?? target),
      reloadForTarget: (targetPath, preserveSelection) =>
        isTargetCurrent() && context.reloadForTarget
          ? context.reloadForTarget(targetPath, preserveSelection)
          : Promise.resolve(),
    }
    return [
      ...canvasAssetActions(itemContext),
      ...canvasSelectionActions(itemContext),
    ]
      .filter((action) => assetItemMenuActionIds.has(action.id))
      .map(applyActionPolicy)
  }
  function executeItemAction(id: string, target: AssetActionTarget) {
    if (target.repoPath !== currentRepoPathRef.current) return Promise.resolve()
    const itemAction = itemActionsFor(target).find((action) => action.id === id)
    if (
      !itemAction?.enabled ||
      !allowsCanvasAction(context.owner.getMode(), id)
    )
      return Promise.resolve()
    const capturedScope = scopeRef.current
    return Promise.resolve(itemAction.execute()).catch((error) => {
      if (
        scopeRef.current === capturedScope &&
        currentRepoPathRef.current === target.repoPath
      ) {
        report(error)
        return
      }
      console.error('item action failed after repository switch', {
        actionId: id,
        repoPath: target.repoPath,
        cause: error,
      })
    })
  }
  const dockActionRef = useRef(executeActionById)
  dockActionRef.current = executeActionById
  const runDockAction = useCallback(
    (id: string) => dockActionRef.current(id),
    []
  )
  const setAssetsOpenAction = useCallback(
    (open: boolean) => runDockAction(open ? 'open-assets' : 'close-assets'),
    [runDockAction]
  )
  const setAssetsPinnedAction = useCallback(
    (pinned: boolean) => runDockAction(pinned ? 'pin-assets' : 'unpin-assets'),
    [runDockAction]
  )
  const setInspectorOpenAction = useCallback(
    (open: boolean) =>
      runDockAction(open ? 'open-inspector' : 'close-inspector'),
    [runDockAction]
  )
  const setInspectorPinnedAction = useCallback(
    (pinned: boolean) =>
      runDockAction(pinned ? 'pin-inspector' : 'unpin-inspector'),
    [runDockAction]
  )
  const markAssetsVisible = useCallback(
    (ids: number[]) => {
      context.visible.current = ids
    },
    [context.visible]
  )
  const goDetail = useCallback(
    (id: number, folder?: boolean) => void context.go(id, folder).catch(report),
    [context.go, report]
  )

  function runPaletteAction(action: CanvasAction) {
    const currentAction = actionById.get(action.id)
    if (!currentAction?.enabled) return
    const changesCamera = [
      'fit-all',
      'fit-selection',
      'reset-zoom',
      'zoom-in',
      'zoom-out',
      'locate-selection',
    ].includes(currentAction.id)
    const camera = changesCamera ? context.cameraIntent : undefined
    const cameraRevision = camera?.reserve()
    // The route owns focus after palette commands; do not race dialog restoration.
    setPaletteOpen(false)
    if (
      currentAction.id === 'open-settings' ||
      currentAction.id === 'open-prompt-library' ||
      currentAction.id === 'open-appearance-settings' ||
      currentAction.id === 'show-shortcuts'
    ) {
      requestAnimationFrame(() => void executeAction(currentAction))
      return
    }
    const isLifecycleAction =
      currentAction.id === 'trash-selection' ||
      currentAction.id === 'trash-canvas-selection' ||
      currentAction.id === 'purge-selection'
    if (isLifecycleAction) pendingRecentAction.current = currentAction.id
    requestAnimationFrame(() => {
      if (
        camera &&
        (camera.version() !== cameraRevision ||
          context.owner.isActive?.() === false)
      ) {
        if (cameraRevision !== undefined)
          camera.releaseReservation(cameraRevision)
        return
      }
      void executeAction(currentAction)
        .finally(() => {
          if (cameraRevision !== undefined)
            camera?.releaseReservation(cameraRevision)
        })
        .then(() => {
          if (!isLifecycleAction)
            setRecentActionIds((ids) =>
              [
                currentAction.id,
                ...ids.filter((id) => id !== currentAction.id),
              ].slice(0, 6)
            )
          if (isLifecycleAction && !trashTarget && !purgeTarget)
            pendingRecentAction.current = null
          requestAnimationFrame(() => {
            if (
              currentAction.id.includes('assets') ||
              currentAction.id === 'show-folders' ||
              currentAction.id === 'show-all-assets' ||
              currentAction.id === 'focus-asset-search' ||
              currentAction.id === 'find-in-assets' ||
              currentAction.id === 'locate-selection'
            ) {
              document
                .querySelector<HTMLElement>(
                  '[aria-label="Assets"][data-visible="true"] input, [aria-label="Assets"][data-visible="true"] button, [aria-label="Assets"][data-visible="true"] [tabindex="0"]'
                )
                ?.focus()
            } else if (currentAction.id.includes('inspector')) {
              document
                .querySelector<HTMLElement>(
                  '[aria-label="Inspector"][data-visible="true"] input, [aria-label="Inspector"][data-visible="true"] button, [aria-label="Inspector"][data-visible="true"] [tabindex="0"]'
                )
                ?.focus()
            } else if (
              currentAction.id.includes('trash') ||
              currentAction.id.includes('purge') ||
              currentAction.id.includes('unplace') ||
              currentAction.id.includes('archive') ||
              currentAction.id.includes('create-set')
            ) {
              host.current?.focus()
            }
          })
        }, report)
    })
  }

  function choosePaletteAsset(asset: PaletteAsset) {
    const revision = ++paletteIntent.current.revision
    const camera = context.cameraIntent
    const cameraRevision = camera?.reserve()
    setPaletteOpen(false)
    requestAnimationFrame(() => {
      if (paletteIntent.current.revision !== revision) {
        if (cameraRevision !== undefined)
          camera?.releaseReservation(cameraRevision)
        return
      }
      if (
        camera &&
        (camera.version() !== cameraRevision ||
          context.owner.isActive?.() === false)
      ) {
        if (cameraRevision !== undefined)
          camera.releaseReservation(cameraRevision)
        return
      }
      void context
        .go(asset.id)
        .finally(() => {
          if (cameraRevision !== undefined)
            camera?.releaseReservation(cameraRevision)
        })
        .catch(report)
    })
  }

  // Retry changes this request token to rerun the repository asset query.
  // biome-ignore lint/correctness/useExhaustiveDependencies: paletteAssetRequest is a retry trigger.
  useEffect(() => {
    if (!paletteOpen || !paletteAssetMode) {
      setPaletteAssetsLoading(false)
      return
    }
    let cancelled = false
    setPaletteAssets([])
    setPaletteAssetsLoading(true)
    setPaletteAssetsError(false)
    void loadAssetSearch(context.repoPath, refresh)
      .then(({ rows }) => {
        if (cancelled) return
        setPaletteAssets(
          (rows ?? [])
            .filter((row) => !row.trashed)
            .map((row) => ({
              id: row.id,
              fileName: row.fileName,
              filePath: row.filePath,
              tags: row.tags ?? [],
            }))
        )
        setPaletteAssetsLoading(false)
      })
      .catch((reason) => {
        if (cancelled) return
        setPaletteAssetsError(true)
        setPaletteAssetsLoading(false)
        report(reason)
      })
    return () => {
      cancelled = true
    }
  }, [
    paletteOpen,
    paletteAssetMode,
    context.repoPath,
    paletteAssetRequest,
    refresh,
  ])

  return {
    actionCatalog,
    defaultShortcuts,
    actionById,
    actionRef,
    executeAction,
    executeActionById,
    itemActionsFor,
    executeItemAction,
    runDockAction,
    setAssetsOpenAction,
    setAssetsPinnedAction,
    setInspectorOpenAction,
    setInspectorPinnedAction,
    markAssetsVisible,
    goDetail,
    runPaletteAction,
    choosePaletteAsset,
  }
}
