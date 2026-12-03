import { type DragEvent, type MutableRefObject, useEffect, useRef } from 'react'
import {
  ImageService,
  type LibraryRow,
} from '../../../bindings/loom/internal/service'
import { parseAssetDragPayload } from '../../lib/asset-drag-payload'

interface Props {
  path: string
  rows: LibraryRow[]
  menuRow?: LibraryRow
  change: () => Promise<void>
  onError: (error: unknown) => void
  preserveSelectionOnRefreshRef?: MutableRefObject<boolean>
}

/** Handles drag-and-drop moves and scoped inline renames inside LibraryPanel. */
export function useLibraryFileActions({
  path,
  rows,
  menuRow,
  change,
  onError,
  preserveSelectionOnRefreshRef,
}: Props) {
  const currentRepoPathRef = useRef(path)
  const scopeRef = useRef(0)
  if (currentRepoPathRef.current !== path) {
    currentRepoPathRef.current = path
    scopeRef.current++
  }
  useEffect(() => {
    return () => {
      scopeRef.current++
    }
  }, [])

  function createScopeGuard(targetRepoPath: string) {
    const operationScope = scopeRef.current
    return () =>
      scopeRef.current === operationScope &&
      currentRepoPathRef.current === targetRepoPath
  }

  async function moveAssets(ids: number[], targetFolder: string) {
    const targetRepoPath = path
    const sourceRows = rows
    const isCurrent = createScopeGuard(targetRepoPath)
    const uniqueIds = [...new Set(ids)]
    const outcomes = await Promise.allSettled(
      uniqueIds.map(async (id) => {
        const row = sourceRows.find((item) => item.id === id)
        if (!row) throw new Error(`Asset ${id} is not in the current folder`)
        await ImageService.MoveFile(
          targetRepoPath,
          id,
          [targetFolder, row.fileName].filter(Boolean).join('/')
        )
      })
    )
    const failures = outcomes.flatMap((result, index) =>
      result.status === 'rejected'
        ? [{ id: uniqueIds[index], cause: result.reason }]
        : []
    )
    const logMoveFailures = (
      label: string,
      extra?: Record<string, unknown>
    ) => {
      for (const failure of failures)
        console.error(label, {
          ...extra,
          assetId: failure.id,
          cause: failure.cause,
        })
    }
    if (!isCurrent()) {
      logMoveFailures('asset move failed after repository switch', {
        repoPath: targetRepoPath,
      })
      return
    }
    let refreshError: unknown
    await change().then(
      () => undefined,
      (error: unknown) => {
        refreshError = error
      }
    )
    if (!isCurrent()) {
      logMoveFailures('asset move failed after repository switch', {
        repoPath: targetRepoPath,
      })
      if (refreshError) {
        console.error('asset move refresh failed after repository switch', {
          repoPath: targetRepoPath,
          cause: refreshError,
        })
      }
      return
    }
    if (failures.length || refreshError) {
      logMoveFailures('asset move failed')
      if (refreshError)
        console.error('asset move refresh failed', { cause: refreshError })
      const contexts = failures.map(
        ({ id, cause }) =>
          `Asset ${id}: ${cause instanceof Error ? cause.message : String(cause)}`
      )
      const refreshed = refreshError
        ? ` Refresh failed: ${refreshError instanceof Error ? refreshError.message : String(refreshError)}`
        : ' The current state was refreshed.'
      throw new Error(
        `${uniqueIds.length - failures.length} of ${uniqueIds.length} assets moved.${contexts.length ? ` ${contexts.join('; ')}` : ''}${refreshed}`
      )
    }
  }

  function dropInto(event: DragEvent, targetFolder: string) {
    const raw = event.dataTransfer.getData('application/x-loom-assets')
    if (!raw) return
    event.preventDefault()
    const payload = parseAssetDragPayload(raw)
    if (!payload) {
      onError(new Error('Invalid asset drag'))
      return
    }
    if (payload.repoPath !== path) {
      onError(new Error('This asset drag belongs to another repository'))
      return
    }
    void moveAssets(payload.ids, targetFolder).catch(onError)
  }

  function renameAsset(
    id: number,
    name: string,
    targetRepoPath: string,
    targetFolder: string
  ) {
    const isCurrent = createScopeGuard(targetRepoPath)
    if (!isCurrent()) return
    const row = rows.find((item) => item.id === id) ?? menuRow
    if (!row || row.id !== id) return
    if (!name || name === row.fileName) return
    if (/[\\/]/.test(name)) {
      onError(new Error('File name cannot contain / or \\'))
      return
    }
    void ImageService.MoveFile(
      targetRepoPath,
      id,
      [targetFolder, name].filter(Boolean).join('/')
    )
      .then(() => {
        if (!isCurrent()) return
        if (preserveSelectionOnRefreshRef)
          preserveSelectionOnRefreshRef.current = true
        return change()
      })
      .catch((error) => {
        if (preserveSelectionOnRefreshRef && isCurrent())
          preserveSelectionOnRefreshRef.current = false
        if (isCurrent()) onError(error)
        else
          console.error('asset rename failed after repository switch', {
            repoPath: targetRepoPath,
            assetId: id,
            cause: error,
          })
      })
  }

  return { dropInto, renameAsset }
}
