import { t } from '@lingui/core/macro'
import {
  getNodesBounds,
  getViewportForBounds,
  type Node,
  type ReactFlowInstance,
} from '@xyflow/react'
import type { Dispatch, SetStateAction } from 'react'
import { useCallback, useEffect, useRef, useState } from 'react'
import {
  type CanvasData,
  type ImageInfo,
  ImageService,
  SettingsService,
} from '../../../bindings/loom/internal/service'
import type { Selection } from '../../lib/selection'
import type { CanvasBoardOwner } from './canvas-board-owner'
import type { createCanvasCamera } from './canvas-camera'
import { loadCanvasViewport } from './canvas-viewport-store'

interface AssetSelectionRecords {
  key: string
  records: ImageInfo[]
}

interface Props {
  repoPath: string
  executor: CanvasBoardOwner
  flow: ReactFlowInstance
  camera: ReturnType<typeof createCanvasCamera>
  host: { current: HTMLDivElement | null }
  updateZoomCompensation: (zoom: number) => void
  selection: Selection
  refresh: number
  setRefresh: Dispatch<SetStateAction<number>>
  setError: Dispatch<SetStateAction<string>>
  setReady: Dispatch<SetStateAction<boolean>>
  setAssetSelectionRecords: Dispatch<SetStateAction<AssetSelectionRecords>>
}

export function useCanvasRepository({
  repoPath,
  executor,
  camera,
  host,
  updateZoomCompensation,
  selection,
  refresh,
  setRefresh,
  setError,
  setReady,
  setAssetSelectionRecords,
}: Props) {
  const [initialMode, setInitialMode] = useState<'view' | 'edit' | null>(null)
  const [startup, setStartup] = useState<{
    version: number
    fit: boolean
    signal: AbortSignal
  } | null>(null)
  const [mediaReady, setMediaReady] = useState(false)
  const finishing = useRef(false)
  const startupLifetime = useRef(0)
  const report = useCallback(
    (error: unknown) => {
      console.error('canvas operation failed', error)
      setError(error instanceof Error ? error.message : String(error))
    },
    [setError]
  )
  const reportCameraRecovery = useCallback(
    (error: unknown) => {
      console.error('canvas startup camera failed', error)
      setError(
        t`Could not restore the canvas view. Pan the canvas or reopen the repository to recover.`
      )
    },
    [setError]
  )
  const reload = useCallback(async (): Promise<void> => {
    await executor.refresh()
  }, [executor])
  const reloadForData = useCallback(async (): Promise<CanvasData | null> => {
    const result = await executor.refresh()
    return result?.data ?? null
  }, [executor])
  useEffect(
    () => executor.subscribe(() => setRefresh((current) => current + 1)),
    [executor, setRefresh]
  )
  const assetSelectionKey =
    selection.surface === 'assets' && selection.ids.length
      ? `${refresh}:${selection.ids.join(',')}`
      : ''
  useEffect(() => {
    if (!assetSelectionKey) {
      setAssetSelectionRecords({ key: '', records: [] })
      return
    }
    let cancelled = false
    const ids = assetSelectionKey.split(':', 2)[1]?.split(',').map(Number) ?? []
    void Promise.all(ids.map((id) => ImageService.GetImage(repoPath, id)))
      .then((images) => {
        if (cancelled) return
        setAssetSelectionRecords({
          key: assetSelectionKey,
          records: images.filter((image): image is ImageInfo => image !== null),
        })
      })
      .catch(report)
    return () => {
      cancelled = true
    }
  }, [assetSelectionKey, repoPath, report, setAssetSelectionRecords])
  const run = useCallback(
    (action: () => Promise<unknown>) => {
      void executor
        .execute(async () => {
          await action()
          await reload()
        })
        .catch(report)
    },
    [executor, reload, report]
  )
  useEffect(() => {
    let cancelled = false
    const lifetime = ++startupLifetime.current
    const recovery = new AbortController()
    const cameraVersion = camera.version()
    finishing.current = false
    setStartup(null)
    setMediaReady(false)
    setInitialMode(null)
    void Promise.all([
      executor.refresh(),
      loadCanvasViewport(repoPath),
      SettingsService.Get(repoPath, 'canvas_mode'),
    ])
      .then(([result, viewport, savedMode]) => {
        if (cancelled) return
        if (viewport && camera.version() === cameraVersion) {
          updateZoomCompensation(viewport.zoom)
          void camera.restore(viewport).catch(() => {})
        }
        setInitialMode(savedMode === 'edit' ? 'edit' : 'view')
        setReady(true)
        setStartup({
          version: cameraVersion,
          signal: recovery.signal,
          fit:
            !viewport &&
            (result?.data.images ?? []).some(
              (image) => image.placed && !image.trashed
            ),
        })
      })
      .catch((error) => {
        if (!cancelled) report(error)
      })
    return () => {
      cancelled = true
      recovery.abort()
      if (startupLifetime.current === lifetime) startupLifetime.current++
    }
  }, [executor, repoPath, camera, updateZoomCompensation, setReady, report])
  const finishStartup = useCallback(
    (nodes: Node[]) => {
      if (!startup || finishing.current) return
      finishing.current = true
      const lifetime = startupLifetime.current
      const element = host.current
      const finish = () => {
        if (
          startup.fit &&
          camera.version() === startup.version &&
          nodes.length &&
          element
        ) {
          const target = getViewportForBounds(
            getNodesBounds(nodes),
            element.clientWidth,
            element.clientHeight,
            0.05,
            1,
            0.2
          )
          void camera.move(async () => target).catch(() => {})
        }
        camera.observeStartup(
          () => {
            if (startupLifetime.current === lifetime) setMediaReady(true)
          },
          reportCameraRecovery,
          startup.signal
        )
      }
      finish()
    },
    [startup, camera, host, reportCameraRecovery]
  )
  return {
    report,
    reload,
    reloadForData,
    run,
    assetSelectionKey,
    initialMode,
    mediaReady,
    finishStartup,
  }
}
