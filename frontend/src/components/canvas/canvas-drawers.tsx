import { t } from '@lingui/core/macro'
import type { ComponentProps } from 'react'
import { DetailPanel } from './detail-panel'
import { LibraryPanel } from './library-panel'
import { ShelfPanel } from './shelf-panel'

interface AssetsDrawerProps extends ComponentProps<typeof LibraryPanel> {
  open: boolean
  onOpenChange: (open: boolean) => void
  pinned: boolean
  onPinnedChange: (pinned: boolean) => void
  focusHidden: boolean
  shortcutHint?: string
}

/** Floating Assets drawer docked on the left edge of the Canvas workspace. */
export function CanvasAssetsDrawer({
  open,
  onOpenChange,
  pinned,
  onPinnedChange,
  focusHidden,
  shortcutHint,
  ...libraryProps
}: AssetsDrawerProps) {
  return (
    <ShelfPanel
      title={t`Assets`}
      side="left"
      open={open}
      onOpenChange={onOpenChange}
      pinned={pinned}
      onPinnedChange={onPinnedChange}
      focusHidden={focusHidden}
      shortcutHint={shortcutHint}
    >
      <LibraryPanel {...libraryProps} />
    </ShelfPanel>
  )
}

interface InspectorDrawerProps extends ComponentProps<typeof DetailPanel> {
  deferOpeningFocus: boolean
  onOpenChange: (open: boolean) => void
  pinned: boolean
  onPinnedChange: (pinned: boolean) => void
  focusHidden: boolean
  shortcutHint?: string
}

/** Floating Inspector drawer docked on the right edge of the Canvas workspace. */
export function CanvasInspectorDrawer({
  deferOpeningFocus,
  open,
  onOpenChange,
  pinned,
  onPinnedChange,
  focusHidden,
  shortcutHint,
  ...detailProps
}: InspectorDrawerProps) {
  return (
    <ShelfPanel
      title={t`Inspector`}
      deferOpeningFocus={deferOpeningFocus}
      side="right"
      open={open}
      onOpenChange={onOpenChange}
      pinned={pinned}
      onPinnedChange={onPinnedChange}
      focusHidden={focusHidden}
      shortcutHint={shortcutHint}
    >
      <DetailPanel open={open} {...detailProps} />
    </ShelfPanel>
  )
}
