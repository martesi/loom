import { Dialog } from '@base-ui-components/react/dialog'
import { plural } from '@lingui/core/macro'
import { Trans } from '@lingui/react/macro'
import {
  type Dispatch,
  type MutableRefObject,
  type SetStateAction,
  useEffect,
  useRef,
} from 'react'
import type {
  CanvasData,
  ImageInfo,
} from '../../../bindings/loom/internal/service'
import { ImageService } from '../../../bindings/loom/internal/service'
import type { CanvasAction } from '../../lib/action-catalog'
import { useDialogReturnFocus } from '../../lib/dialog-focus'
import { renditionGenerationUrl } from '../../lib/preview-tier'
import type {
  AssetDialogTarget,
  LifecycleDialogTarget,
} from '../../routes/canvas-actions-context'
import { CompressionDialog } from '../compression-dialog'
import { SettingsDialog } from '../settings-dialog'
import { Button } from '../ui/button'
import type { PaletteAsset } from './command-palette'
import { CommandPalette } from './command-palette'
import { LightboxViewer } from './lightbox'
import { PromptLibraryDialog } from './prompt-library-dialog'

interface Props {
  repoPath: string
  promptLibraryOpen: boolean
  setPromptLibraryOpen: Dispatch<SetStateAction<boolean>>
  refresh: number
  actionCatalog: CanvasAction[]
  defaultShortcuts: Record<string, string>
  paletteOpen: boolean
  shortcutsOnly: boolean
  paletteInitialQuery: string
  recentActionIds: string[]
  paletteAssets: PaletteAsset[]
  setPaletteAssetMode: (active: boolean) => void
  paletteAssetsLoading: boolean
  paletteAssetsError: boolean
  retryPaletteAssets: () => void
  changePaletteOpen: (open: boolean) => void
  runPaletteAction: (action: CanvasAction) => void
  choosePaletteAsset: (asset: PaletteAsset) => void
  settingsSection: 'appearance' | 'keyboard' | null
  closeSettings: () => void
  previewImageId: number | null
  previewIndex: number
  previewImages: ImageInfo[]
  closePreview: () => void
  setPreviewImageId: Dispatch<SetStateAction<number | null>>
  relatedImages: (
    id: number,
    direction: 'sources' | 'children'
  ) => { id: number; fileName: string; thumbUrl: string }[]
  onPreviewJump: (id: number) => void
  previewInfoOpen: boolean
  setPreviewInfoOpen: Dispatch<SetStateAction<boolean>>
  data: CanvasData
  canvasImageIds?: number[]
  renditionGeneration: number
  onRenditionsInvalidated: () => void
  compressTarget: AssetDialogTarget | null
  setCompressTarget: Dispatch<SetStateAction<AssetDialogTarget | null>>
  reload: () => Promise<void>
  reloadForTarget: (
    repoPath: string,
    preserveSelection?: boolean
  ) => Promise<void>
  purgeTarget: LifecycleDialogTarget | null
  trashTarget: LifecycleDialogTarget | null
  lifecyclePending: boolean
  pendingRecentAction: MutableRefObject<string | null>
  setPurgeTarget: Dispatch<SetStateAction<LifecycleDialogTarget | null>>
  setTrashTarget: Dispatch<SetStateAction<LifecycleDialogTarget | null>>
  confirmPurge: () => Promise<void>
  finishTrash: () => Promise<void>
}

export function CanvasOverlays({
  repoPath,
  promptLibraryOpen,
  setPromptLibraryOpen,
  refresh,
  actionCatalog,
  defaultShortcuts,
  paletteOpen,
  shortcutsOnly,
  paletteInitialQuery,
  recentActionIds,
  paletteAssets,
  setPaletteAssetMode,
  paletteAssetsLoading,
  paletteAssetsError,
  retryPaletteAssets,
  changePaletteOpen,
  runPaletteAction,
  choosePaletteAsset,
  settingsSection,
  closeSettings,
  previewImageId,
  previewIndex,
  previewImages,
  closePreview,
  setPreviewImageId,
  relatedImages,
  onPreviewJump,
  previewInfoOpen,
  setPreviewInfoOpen,
  data,
  canvasImageIds,
  renditionGeneration,
  onRenditionsInvalidated,
  compressTarget,
  setCompressTarget,
  reload,
  reloadForTarget,
  purgeTarget,
  trashTarget,
  lifecyclePending,
  pendingRecentAction,
  setPurgeTarget,
  setTrashTarget,
  confirmPurge,
  finishTrash,
}: Props) {
  const currentRepoPathRef = useRef(repoPath)
  currentRepoPathRef.current = repoPath
  const mountedRef = useRef(true)
  const lifecycleFocus = useDialogReturnFocus(
    purgeTarget !== null || trashTarget !== null,
    (purgeTarget ?? trashTarget)?.returnFocusTo ?? null
  )
  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])
  return (
    <>
      <PromptLibraryDialog
        repoPath={repoPath}
        open={promptLibraryOpen}
        onOpenChange={(open) => {
          setPromptLibraryOpen(open)
          if (!open)
            requestAnimationFrame(() =>
              document
                .querySelector<HTMLButtonElement>(
                  '[data-testid="repository-actions"]'
                )
                ?.focus()
            )
        }}
      />
      <CommandPalette
        open={paletteOpen}
        shortcutsOnly={shortcutsOnly}
        initialQuery={paletteInitialQuery}
        actions={actionCatalog}
        recentActionIds={recentActionIds}
        assets={paletteAssets}
        onAssetModeChange={setPaletteAssetMode}
        repoPath={repoPath}
        refresh={refresh}
        assetsLoading={paletteAssetsLoading}
        assetsError={paletteAssetsError}
        onRetryAssets={retryPaletteAssets}
        onOpenChange={changePaletteOpen}
        onRunAction={runPaletteAction}
        onChooseAsset={choosePaletteAsset}
      />
      {settingsSection && (
        <SettingsDialog
          initialSection={settingsSection}
          actions={actionCatalog}
          defaultShortcuts={defaultShortcuts}
          repoPath={repoPath || null}
          rescanRepository={(path) => ImageService.RescanRepository(path)}
          invalidateRenditions={(path) =>
            ImageService.InvalidateRenditions(path)
          }
          refreshRepository={reload}
          onRenditionsInvalidated={onRenditionsInvalidated}
          onClose={closeSettings}
        />
      )}
      {previewImageId !== null && previewIndex >= 0 && (
        <LightboxViewer
          images={previewImages.map((image) => ({
            ...image,
            thumbUrl: renditionGenerationUrl(
              image.thumbUrl,
              renditionGeneration
            ),
          }))}
          index={previewIndex}
          onClose={closePreview}
          onIndexChange={(idx) => {
            if (previewImages[idx]) setPreviewImageId(previewImages[idx].id)
          }}
          tagsForImage={() => []}
          placementLabel={
            (
              canvasImageIds
                ? canvasImageIds.includes(previewImageId)
                : (data.images ?? []).find((i) => i.id === previewImageId)
                    ?.placed
            )
              ? 'Canvas'
              : 'Library'
          }
          sourcesFor={(id) =>
            relatedImages(id, 'sources').map((image) => ({
              ...image,
              thumbUrl: renditionGenerationUrl(
                image.thumbUrl,
                renditionGeneration
              ),
            }))
          }
          childrenFor={(id) =>
            relatedImages(id, 'children').map((image) => ({
              ...image,
              thumbUrl: renditionGenerationUrl(
                image.thumbUrl,
                renditionGeneration
              ),
            }))
          }
          onJumpTo={onPreviewJump}
          infoOpen={previewInfoOpen}
          onInfoOpenChange={setPreviewInfoOpen}
        />
      )}
      {compressTarget && (
        <CompressionDialog
          key={`${compressTarget.repoPath}\u0000${compressTarget.ids.join(',')}`}
          path={compressTarget.repoPath}
          assetIds={compressTarget.ids}
          returnFocusTo={compressTarget.returnFocusTo}
          onClose={() =>
            setCompressTarget((current) =>
              current === compressTarget ? null : current
            )
          }
          onChange={() =>
            mountedRef.current &&
            currentRepoPathRef.current === compressTarget.repoPath
              ? reloadForTarget(
                  compressTarget.repoPath,
                  Boolean(compressTarget.preserveSelection)
                )
              : Promise.resolve()
          }
        />
      )}
      <Dialog.Root
        open={purgeTarget !== null || trashTarget !== null}
        onOpenChange={(open, details) => {
          if (!open) {
            lifecycleFocus.markClosed(details?.reason)
            setPurgeTarget(null)
            setTrashTarget(null)
            if (!lifecyclePending) pendingRecentAction.current = null
          }
        }}
      >
        <Dialog.Portal>
          <Dialog.Backdrop className="fixed inset-0 z-50 bg-black/20 backdrop-blur-[1px]" />
          <Dialog.Popup
            finalFocus={lifecycleFocus.finalFocus}
            className="fixed left-1/2 top-1/2 z-50 w-[min(420px,calc(100vw-32px))] -translate-x-1/2 -translate-y-1/2 rounded-lg border border-black/8 bg-card p-5 shadow-lg outline-none"
          >
            <Dialog.Title className="text-sm font-semibold text-ink">
              {purgeTarget
                ? plural(purgeTarget.ids.length, {
                    one: 'Permanently delete # asset?',
                    other: 'Permanently delete # assets?',
                  })
                : plural(trashTarget?.ids.length ?? 0, {
                    one: 'Move # asset to trash?',
                    other: 'Move # assets to trash?',
                  })}
            </Dialog.Title>
            <Dialog.Description className="mt-2 text-xs leading-relaxed text-ink-muted">
              <Trans>
                {purgeTarget ? (
                  <Trans>
                    This removes the files and Loom metadata immediately. Trash
                    retention does not apply, and this action cannot be undone.
                  </Trans>
                ) : (
                  <Trans>
                    The selected assets will move to repository trash. They are
                    retained for 30 days, then permanently purged automatically.
                  </Trans>
                )}
              </Trans>
            </Dialog.Description>
            <div className="mt-5 flex justify-end gap-2">
              <Dialog.Close render={<Button variant="secondary" size="sm" />}>
                <Trans>Cancel</Trans>
              </Dialog.Close>
              <Button
                variant="danger"
                size="sm"
                onClick={() => {
                  lifecycleFocus.markClosed('confirm')
                  void (purgeTarget ? confirmPurge() : finishTrash())
                }}
                disabled={lifecyclePending}
              >
                {purgeTarget ? (
                  <Trans>Permanently delete</Trans>
                ) : (
                  <Trans>Move to trash</Trans>
                )}
              </Button>
            </div>
          </Dialog.Popup>
        </Dialog.Portal>
      </Dialog.Root>
    </>
  )
}
