import { Dialog } from '@base-ui-components/react/dialog'
import { t } from '@lingui/core/macro'
import { Plural, Trans } from '@lingui/react/macro'
import { useEffect, useRef, useState } from 'react'
import {
  ImageService,
  MediaService,
  SettingsService,
} from '../../bindings/loom/internal/service'
import { useDialogReturnFocus } from '../lib/dialog-focus'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from './ui/select'

type ImageFormat = 'avif' | 'webp' | 'jpeg' | 'png'
type CompressionMode = 'copy' | 'replace'

const settingsPrefix = 'image_tools.compress'

interface Props {
  path: string
  assetIds: number[]
  returnFocusTo?: HTMLElement | null
  onClose: () => void
  onChange: () => Promise<void>
}

export function CompressionDialog({
  path,
  assetIds,
  returnFocusTo = null,
  onClose,
  onChange,
}: Props) {
  const [mode, setMode] = useState<CompressionMode>('copy')
  const [format, setFormat] = useState<ImageFormat>('avif')
  const [quality, setQuality] = useState(60)
  const [maxWidth, setMaxWidth] = useState('')
  const [maxHeight, setMaxHeight] = useState('')
  const [running, setRunning] = useState(false)
  const [settingsLoaded, setSettingsLoaded] = useState(false)
  const [summary, setSummary] = useState('')
  const [error, setError] = useState('')
  const currentPathRef = useRef(path)
  const scopeRef = useRef(0)
  const focusReturn = useDialogReturnFocus(true, returnFocusTo)
  if (currentPathRef.current !== path) {
    currentPathRef.current = path
    scopeRef.current++
  }
  useEffect(() => {
    return () => {
      scopeRef.current++
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    setSettingsLoaded(false)
    void Promise.all([
      SettingsService.Get(path, `${settingsPrefix}.mode`),
      SettingsService.Get(path, `${settingsPrefix}.format`),
      SettingsService.Get(path, `${settingsPrefix}.quality`),
      SettingsService.Get(path, `${settingsPrefix}.max_width`),
      SettingsService.Get(path, `${settingsPrefix}.max_height`),
    ])
      .then(
        ([savedMode, savedFormat, savedQuality, savedWidth, savedHeight]) => {
          if (cancelled) return
          if (savedMode === 'copy' || savedMode === 'replace')
            setMode(savedMode)
          if (isImageFormat(savedFormat)) setFormat(savedFormat)
          const parsedQuality = Number(savedQuality)
          if (parsedQuality >= 1 && parsedQuality <= 100)
            setQuality(parsedQuality)
          if (Number(savedWidth) > 0) setMaxWidth(savedWidth)
          if (Number(savedHeight) > 0) setMaxHeight(savedHeight)
        }
      )
      .catch((cause: unknown) => {
        if (cancelled) return
        console.error('compression settings load failed', cause)
        setError(
          t`Could not load saved settings. Review the defaults before compressing.`
        )
      })
      .finally(() => {
        if (!cancelled) setSettingsLoaded(true)
      })
    return () => {
      cancelled = true
    }
  }, [path])

  async function compress() {
    const targetPath = path
    const targetIds = [...assetIds]
    const operationScope = scopeRef.current
    const isCurrent = () =>
      scopeRef.current === operationScope &&
      currentPathRef.current === targetPath

    setRunning(true)
    setSummary('')
    setError('')
    let compressed = 0
    const failures: string[] = []

    const settingsSaved = await Promise.all([
      SettingsService.Set(targetPath, `${settingsPrefix}.mode`, mode),
      SettingsService.Set(targetPath, `${settingsPrefix}.format`, format),
      SettingsService.Set(
        targetPath,
        `${settingsPrefix}.quality`,
        String(quality)
      ),
      SettingsService.Set(targetPath, `${settingsPrefix}.max_width`, maxWidth),
      SettingsService.Set(
        targetPath,
        `${settingsPrefix}.max_height`,
        maxHeight
      ),
    ]).then(
      () => true,
      (cause: unknown) => {
        if (!isCurrent()) {
          console.error('compression settings save failed after switch', {
            repoPath: targetPath,
            cause,
          })
          return false
        }
        setError(cause instanceof Error ? cause.message : String(cause))
        setRunning(false)
        return false
      }
    )
    if (!settingsSaved || !isCurrent()) {
      if (isCurrent()) setRunning(false)
      return
    }

    for (const id of targetIds) {
      if (!isCurrent()) return
      const itemOutcome = await MediaService.Transcode(targetPath, id, {
        targetExt: format === 'jpeg' ? '.jpg' : `.${format}`,
        quality,
        maxWidth: positiveInt(maxWidth) ?? 0,
        maxHeight: positiveInt(maxHeight) ?? 0,
      })
        .then(async (media) => {
          if (!isCurrent()) return 'stale' as const
          if (!media) throw new Error(t`Media transcode returned no result`)
          if (mode === 'replace') {
            await ImageService.ReplaceMedia(targetPath, id, media)
          } else {
            await ImageService.ImportMedia(targetPath, [media], false, 0, 0)
          }
          return isCurrent() ? ('ok' as const) : ('stale' as const)
        })
        .catch((cause: unknown) => {
          if (!isCurrent()) {
            console.error('compression failed after repository switch', {
              repoPath: targetPath,
              assetId: id,
              cause,
            })
            return 'stale' as const
          }
          console.error('compression failed', {
            repoPath: targetPath,
            assetId: id,
            cause,
          })
          failures.push(cause instanceof Error ? cause.message : String(cause))
          return 'failed' as const
        })
      if (itemOutcome === 'stale' || !isCurrent()) return
      if (itemOutcome === 'ok') compressed++
    }

    const refreshError = await onChange().then(
      () => null,
      (cause: unknown) => cause
    )
    if (!isCurrent()) {
      if (refreshError)
        console.error('compression refresh failed after repository switch', {
          repoPath: targetPath,
          cause: refreshError,
        })
      return
    }
    setSummary(
      failures.length
        ? t`${compressed} compressed, ${failures.length} failed`
        : t`${compressed} compressed`
    )
    if (refreshError) {
      failures.push(
        refreshError instanceof Error
          ? refreshError.message
          : String(refreshError)
      )
    }
    if (failures.length) setError(failures.join('\n'))
    setRunning(false)
  }

  return (
    <Dialog.Root
      open
      onOpenChange={(open, details) => {
        // Keep the modal open while a transcode run is in flight so the
        // operation cannot be interrupted mid-batch (matches Close button).
        if (!open && !running) {
          focusReturn.markClosed(details?.reason)
          onClose()
        }
      }}
    >
      <Dialog.Portal>
        <Dialog.Backdrop className="fixed inset-0 z-[60] bg-black/20" />
        <Dialog.Popup
          aria-label={t`Compress images`}
          finalFocus={focusReturn.finalFocus}
          className="fixed left-1/2 top-1/2 z-[60] w-[min(32rem,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-lg border border-black/10 bg-card p-4 shadow-xl outline-none"
        >
          <header className="mb-4 flex items-center justify-between gap-3">
            <Dialog.Title className="text-sm font-semibold text-ink">
              <Trans>Compress images</Trans>
            </Dialog.Title>
            <Dialog.Close
              type="button"
              aria-label={t`Close operation`}
              className="rounded-sm px-2 py-1 text-xs text-ink-muted hover:bg-black/[0.04] disabled:opacity-40"
              disabled={running}
            >
              <Trans>Close</Trans>
            </Dialog.Close>
          </header>
          <div className="grid gap-4 text-xs text-ink">
            <p className="text-ink-muted">
              <Plural
                value={assetIds.length}
                one="# asset selected"
                other="# assets selected"
              />
            </p>
            <div className="grid gap-1">
              <span className="font-medium">
                <Trans>Result</Trans>
              </span>
              <Select
                items={[
                  { value: 'copy', label: t`Create compressed copy` },
                  { value: 'replace', label: t`Replace original` },
                ]}
                value={mode}
                onValueChange={(value) => {
                  if (value === 'copy' || value === 'replace') setMode(value)
                }}
              >
                <SelectTrigger
                  aria-label={t`Compression result`}
                  disabled={!settingsLoaded || running}
                  className="h-8 w-full rounded-sm border border-black/12 bg-card px-2 py-0"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent layerClassName="z-[70]">
                  <SelectItem value="copy">
                    <Trans>Create compressed copy</Trans>
                  </SelectItem>
                  <SelectItem value="replace">
                    <Trans>Replace original</Trans>
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1">
              <span className="font-medium">
                <Trans>Format</Trans>
              </span>
              <Select
                items={[
                  { value: 'avif', label: 'AVIF' },
                  { value: 'webp', label: 'WebP' },
                  { value: 'jpeg', label: 'JPEG' },
                  { value: 'png', label: 'PNG' },
                ]}
                value={format}
                onValueChange={(value) => {
                  if (
                    value === 'avif' ||
                    value === 'webp' ||
                    value === 'jpeg' ||
                    value === 'png'
                  )
                    setFormat(value satisfies ImageFormat)
                }}
              >
                <SelectTrigger
                  aria-label={t`Compression format`}
                  disabled={!settingsLoaded || running}
                  className="h-8 w-full rounded-sm border border-black/12 bg-card px-2 py-0"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent layerClassName="z-[70]">
                  <SelectItem value="avif">AVIF</SelectItem>
                  <SelectItem value="webp">WebP</SelectItem>
                  <SelectItem value="jpeg">JPEG</SelectItem>
                  <SelectItem value="png">PNG</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <label className="grid gap-1">
              <span className="font-medium">
                <Trans>Quality: {quality}</Trans>
              </span>
              <input
                aria-label={t`Compression quality`}
                type="range"
                disabled={!settingsLoaded || running}
                min={1}
                max={100}
                value={quality}
                onChange={(event) => setQuality(Number(event.target.value))}
              />
            </label>
            <div className="grid grid-cols-2 gap-2">
              <label className="grid gap-1">
                <span className="font-medium">
                  <Trans>Max width</Trans>
                </span>
                <input
                  aria-label={t`Maximum width`}
                  type="number"
                  disabled={!settingsLoaded || running}
                  min={1}
                  placeholder={t`Original`}
                  className="h-8 rounded-sm border border-black/12 bg-card px-2"
                  value={maxWidth}
                  onChange={(event) => setMaxWidth(event.target.value)}
                />
              </label>
              <label className="grid gap-1">
                <span className="font-medium">
                  <Trans>Max height</Trans>
                </span>
                <input
                  aria-label={t`Maximum height`}
                  type="number"
                  disabled={!settingsLoaded || running}
                  min={1}
                  placeholder={t`Original`}
                  className="h-8 rounded-sm border border-black/12 bg-card px-2"
                  value={maxHeight}
                  onChange={(event) => setMaxHeight(event.target.value)}
                />
              </label>
            </div>
            {mode === 'replace' && (
              <p className="text-ink-muted">
                <Trans>Replacement keeps the asset ID and can be undone.</Trans>
              </p>
            )}
            {summary && <p role="status">{summary}</p>}
            {error && (
              <pre className="whitespace-pre-wrap rounded bg-danger-soft p-2 text-danger">
                {error}
              </pre>
            )}
            <button
              type="button"
              className="h-9 rounded-sm bg-primary px-3 font-semibold text-white disabled:opacity-40"
              disabled={!settingsLoaded || !assetIds.length || running}
              onClick={() => void compress()}
            >
              {running ? <Trans>Compressing…</Trans> : <Trans>Compress</Trans>}
            </button>
          </div>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

function positiveInt(value: string) {
  const parsed = Number(value)
  return Number.isInteger(parsed) && parsed > 0 ? parsed : undefined
}

function isImageFormat(value: string): value is ImageFormat {
  return ['avif', 'webp', 'png', 'jpeg'].includes(value)
}
