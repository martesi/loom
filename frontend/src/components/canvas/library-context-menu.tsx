import { t } from '@lingui/core/macro'
import { Trans } from '@lingui/react/macro'
import {
  type KeyboardEvent as ReactKeyboardEvent,
  useEffect,
  useRef,
  useState,
} from 'react'
import type { LibraryRow } from '../../../bindings/loom/internal/service'
import type { CanvasAction } from '../../lib/action-catalog'

export interface AssetContextMenuState {
  x: number
  y: number
  assetIds: number[]
  repoPath: string
  folder: string
  row: LibraryRow
  opener?: HTMLElement | null
}

interface Props {
  menu: AssetContextMenuState | null
  mode: string
  rows: LibraryRow[]
  itemActions: CanvasAction[]
  onClose: () => void
  onRename: (id: number, name: string, repoPath: string, folder: string) => void
  onRunAction: (
    action: CanvasAction,
    menu: AssetContextMenuState,
    returnFocusTo: HTMLElement | null
  ) => void
}

const dialogActionIds = new Set([
  'compress-selection',
  'trash-selection',
  'purge-selection',
])

const fieldClass =
  'h-8 w-full rounded-sm border border-black/12 bg-card px-2 text-xs text-ink outline-none focus-visible:ring-2 focus-visible:ring-primary/40'

export function LibraryContextMenu({
  menu,
  mode,
  rows,
  itemActions,
  onClose,
  onRename,
  onRunAction,
}: Props) {
  const [renaming, setRenaming] = useState<{
    menu: AssetContextMenuState
    id: number
    name: string
    repoPath: string
    folder: string
  } | null>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const renameInputRef = useRef<HTMLInputElement>(null)
  const restoreFocusRef = useRef(true)
  const openerFocusRef = useRef<HTMLElement | null>(null)
  const closeRef = useRef(onClose)
  closeRef.current = onClose
  const activeRenaming = menu && renaming?.menu === menu ? renaming : null
  const isRenaming = Boolean(activeRenaming)
  const isRenamingRef = useRef(isRenaming)
  isRenamingRef.current = isRenaming

  useEffect(() => {
    if (!menu) return
    const menuEl = menuRef.current
    const previousFocus =
      document.activeElement instanceof HTMLElement ||
      document.activeElement instanceof SVGElement
        ? document.activeElement
        : null
    const fallbackTarget = menuEl?.ownerDocument.querySelector<HTMLElement>(
      `[data-asset-id="${menu.row.id}"]`
    )
    openerFocusRef.current =
      previousFocus instanceof HTMLElement &&
      previousFocus !== document.body &&
      previousFocus.isConnected &&
      !menuEl?.contains(previousFocus)
        ? previousFocus
        : menu.opener?.isConnected
          ? menu.opener
          : (fallbackTarget ?? null)
    restoreFocusRef.current = true
    menuEl
      ?.querySelector<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')
      ?.focus()
    const onPointerDown = (event: PointerEvent) => {
      if (!menuEl?.contains(event.target as Node)) {
        restoreFocusRef.current = false
        closeRef.current()
      }
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented) return
      if (event.key === 'Escape') {
        if (isRenamingRef.current) setRenaming(null)
        else closeRef.current()
      }
      if (
        event.key === 'Tab' &&
        !isRenamingRef.current &&
        menuEl?.contains(document.activeElement)
      ) {
        restoreFocusRef.current = false
        closeRef.current()
      }
    }
    window.addEventListener('pointerdown', onPointerDown)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('pointerdown', onPointerDown)
      window.removeEventListener('keydown', onKey)
      const restoreTarget =
        openerFocusRef.current ??
        (previousFocus?.isConnected ? previousFocus : null)
      if (
        restoreFocusRef.current &&
        restoreTarget?.isConnected &&
        (menuEl?.contains(document.activeElement) ||
          document.activeElement === document.body)
      )
        restoreTarget.focus()
    }
  }, [menu])

  useEffect(() => {
    if (!menu) return
    if (isRenaming) {
      renameInputRef.current?.focus()
      return
    }
    if (
      document.activeElement === document.body ||
      menuRef.current?.contains(document.activeElement)
    )
      menuRef.current
        ?.querySelector<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')
        ?.focus()
  }, [menu, isRenaming])

  if (!menu) return null
  const compressAction = itemActions.find(
    (action) => action.id === 'compress-selection'
  )
  const menuActions = itemActions.filter(
    (action) => action.id !== 'compress-selection' && action.enabled
  )
  const clampedX = Math.max(8, Math.min(menu.x, window.innerWidth - 232))
  const clampedY = Math.max(8, Math.min(menu.y, window.innerHeight - 360))

  function handleMenuKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      if (activeRenaming) setRenaming(null)
      else closeRef.current()
      return
    }
    if (event.key === 'Tab') {
      if (!activeRenaming) {
        event.stopPropagation()
        event.nativeEvent.stopPropagation()
        restoreFocusRef.current = false
        closeRef.current()
      }
      return
    }
    if (
      !activeRenaming &&
      ['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)
    ) {
      event.preventDefault()
      const buttons = [
        ...(menuRef.current?.querySelectorAll<HTMLButtonElement>(
          '[role="menuitem"]:not(:disabled)'
        ) ?? []),
      ]
      if (buttons.length === 0) return
      const index =
        document.activeElement instanceof HTMLButtonElement
          ? buttons.indexOf(document.activeElement)
          : -1
      const next =
        event.key === 'Home'
          ? 0
          : event.key === 'End'
            ? buttons.length - 1
            : index === -1
              ? event.key === 'ArrowDown'
                ? 0
                : buttons.length - 1
              : (index +
                  (event.key === 'ArrowDown' ? 1 : -1) +
                  buttons.length) %
                buttons.length
      buttons[next]?.focus()
    }
    event.stopPropagation()
  }

  const containerProps = {
    ref: menuRef,
    className:
      'fixed z-50 min-w-44 rounded-lg border border-black/8 bg-card p-1.5 shadow-lg',
    style: { left: clampedX, top: clampedY },
    onClick: (event: { stopPropagation: () => void }) =>
      event.stopPropagation(),
    onKeyDown: handleMenuKeyDown,
  }
  if (activeRenaming) {
    return (
      <div {...containerProps} role="dialog" aria-label={t`Rename`}>
        <form
          className="grid w-56 gap-1.5 p-1"
          onSubmit={(event) => {
            event.preventDefault()
            onRename(
              activeRenaming.id,
              activeRenaming.name.trim(),
              activeRenaming.repoPath,
              activeRenaming.folder
            )
            setRenaming(null)
            onClose()
          }}
        >
          <label
            htmlFor="rename-file"
            className="text-[11px] font-semibold text-ink-muted"
          >
            <Trans>Rename file</Trans>
          </label>
          <input
            ref={renameInputRef}
            id="rename-file"
            name="rename-file"
            aria-label={t`Rename file`}
            value={activeRenaming.name}
            className={fieldClass}
            onChange={(event) =>
              setRenaming({ ...activeRenaming, name: event.target.value })
            }
            onKeyDown={(event) => {
              if (event.key === 'Escape') {
                event.preventDefault()
                event.stopPropagation()
                event.nativeEvent.stopPropagation()
                setRenaming(null)
              }
            }}
          />
          <div className="flex justify-end gap-1">
            <button
              type="button"
              className="rounded-sm px-2 py-1.5 text-[12px] text-ink-muted hover:bg-black/[0.04]"
              onClick={() => setRenaming(null)}
            >
              <Trans>Cancel</Trans>
            </button>
            <button
              type="submit"
              className="rounded-sm bg-primary px-2 py-1.5 text-[12px] font-semibold text-white"
            >
              <Trans>Rename</Trans>
            </button>
          </div>
        </form>
      </div>
    )
  }

  const renameTargetRow =
    mode === 'folders' && menu.assetIds.length === 1
      ? (rows.find((item) => item.id === menu.assetIds[0]) ?? menu.row)
      : null
  const canRename =
    Boolean(renameTargetRow) &&
    !renameTargetRow?.missing &&
    !renameTargetRow?.trashed

  const runMenuAction = (action: CanvasAction) => {
    const returnFocusTo = openerFocusRef.current
    restoreFocusRef.current = !dialogActionIds.has(action.id)
    onClose()
    onRunAction(action, menu, returnFocusTo)
  }

  return (
    <div {...containerProps} role="menu">
      {canRename && renameTargetRow && (
        <button
          type="button"
          role="menuitem"
          tabIndex={-1}
          className="block w-full rounded-md px-3 py-2 text-left text-[12.5px] text-ink hover:bg-black/[0.04]"
          onClick={() => {
            setRenaming({
              menu,
              id: renameTargetRow.id,
              name: renameTargetRow.fileName,
              repoPath: menu.repoPath,
              folder: menu.folder,
            })
          }}
        >
          <Trans>Rename…</Trans>
        </button>
      )}
      {compressAction?.enabled && (
        <button
          type="button"
          role="menuitem"
          tabIndex={-1}
          className="block w-full rounded-md px-3 py-2 text-left text-[12.5px] text-ink hover:bg-black/[0.04]"
          onClick={() => runMenuAction(compressAction)}
        >
          <Trans>Compress…</Trans>
        </button>
      )}
      {menuActions.map((action) => (
        <button
          key={action.id}
          type="button"
          role="menuitem"
          tabIndex={-1}
          className={`block w-full rounded-md px-3 py-2 text-left text-[12.5px] ${
            action.dangerous
              ? 'text-danger hover:bg-danger-soft'
              : 'text-ink hover:bg-black/[0.04]'
          }`}
          onClick={() => runMenuAction(action)}
        >
          {action.label}
        </button>
      ))}
    </div>
  )
}
