import { afterEach, describe, expect, it, mock } from 'bun:test'
import { Dialog } from '@base-ui-components/react/dialog'
import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { createElement, useState } from 'react'
import type { LibraryRow } from '../../../bindings/loom/internal/service'
import { useDialogReturnFocus } from '../../lib/dialog-focus'

mock.module('@lingui/core/macro', () => ({
  plural: (count: number, messages: { one: string; other: string }) =>
    (count === 1 ? messages.one : messages.other).replace('#', String(count)),
  t: (parts: TemplateStringsArray, ...values: unknown[]) =>
    parts.reduce(
      (message, part, index) =>
        `${message}${part}${String(values[index] ?? '')}`,
      ''
    ),
}))
function Trans({ children }: { children: unknown }) {
  return children
}
mock.module('@lingui/react/macro', () => ({ Trans }))

const { AssetGallery } = await import('./asset-gallery')
const { AssetList } = await import('./asset-list')

const sampleRow = (id: number, fileName: string): LibraryRow =>
  ({
    id,
    fileName,
    archived: false,
    trashed: false,
    missing: false,
  }) as unknown as LibraryRow

afterEach(() => {
  cleanup()
  mock.restore()
})

function LifecycleHarness({ triggerTabIndex }: { triggerTabIndex: number }) {
  const [target, setTarget] = useState<HTMLElement | null>(null)
  const [open, setOpen] = useState(false)
  const focusReturn = useDialogReturnFocus(open, target)
  return createElement(
    'div',
    null,
    createElement(
      'button',
      {
        type: 'button',
        tabIndex: triggerTabIndex,
        onClick: (event) => {
          setTarget(event.currentTarget)
          setOpen(true)
        },
      },
      'Asset opener'
    ),
    createElement(
      Dialog.Root,
      {
        open,
        onOpenChange: (nextOpen, details) => {
          if (!nextOpen) {
            focusReturn.markClosed(details?.reason)
            setTarget(null)
            setOpen(false)
          }
        },
      },
      createElement(
        Dialog.Portal,
        null,
        createElement(
          Dialog.Popup,
          { finalFocus: focusReturn.finalFocus },
          createElement(Dialog.Title, null, 'Confirm lifecycle'),
          createElement(Dialog.Close, { type: 'button' }, 'Cancel')
        )
      )
    )
  )
}

describe('Asset view context menu batch targeting', () => {
  it('targets active selection when right-clicking an already-selected asset and targets one row when unselected', () => {
    const rows = [
      sampleRow(11, 'alpha.png'),
      sampleRow(12, 'beta.png'),
      sampleRow(13, 'gamma.png'),
    ]
    const onSelect = mock(() => {})
    const onContextMenu = mock(() => {})
    const listView = render(
      createElement(AssetList, {
        path: '/repo-a',
        rows,
        selected: [11, 12],
        search: '',
        status: 'active',
        pairing: 'all',
        tagId: 0,
        mode: 'all',
        loading: false,
        error: false,
        onSelect,
        onContextMenu,
        onRetry: () => {},
      })
    )
    const listBeta = listView.container.querySelector('[data-asset-id="12"]')
    const listGamma = listView.container.querySelector('[data-asset-id="13"]')
    if (
      !(listBeta instanceof HTMLElement) ||
      !(listGamma instanceof HTMLElement)
    )
      throw new Error('Expected asset list buttons')
    fireEvent.contextMenu(listBeta, { clientX: 25, clientY: 35 })
    expect(onContextMenu).toHaveBeenLastCalledWith([12, 11], 25, 35, listBeta)
    fireEvent.contextMenu(listGamma, { clientX: 45, clientY: 55 })
    expect(onContextMenu).toHaveBeenLastCalledWith([13], 45, 55, listGamma)
    expect(onSelect).not.toHaveBeenCalled()
    listView.unmount()

    const gallerySelect = mock(() => {})
    const galleryMenu = mock(() => {})
    const galleryView = render(
      createElement(AssetGallery, {
        path: '/repo-a',
        rows,
        selected: [11, 12],
        select: gallerySelect,
        onContextMenu: galleryMenu,
        density: 160,
        fit: 'cover',
        overlays: {
          filename: true,
          dimensions: false,
          tags: false,
          prompt: false,
        },
      })
    )
    const cardBeta = galleryView.container.querySelector('[data-asset-id="12"]')
    const cardGamma = galleryView.container.querySelector(
      '[data-asset-id="13"]'
    )
    if (
      !(cardBeta instanceof HTMLElement) ||
      !(cardGamma instanceof HTMLElement)
    )
      throw new Error('Expected asset gallery buttons')
    fireEvent.contextMenu(cardBeta, { clientX: 15, clientY: 20 })
    expect(galleryMenu).toHaveBeenLastCalledWith([12, 11], 15, 20, cardBeta)
    fireEvent.contextMenu(cardGamma, { clientX: 30, clientY: 40 })
    expect(galleryMenu).toHaveBeenLastCalledWith([13], 30, 40, cardGamma)
    expect(gallerySelect).not.toHaveBeenCalled()
  })

  it('restores focus to opener targets across controlled lifecycle dialog closes', async () => {
    for (const [tabIndex, dismiss] of [
      [0, 'cancel'],
      [-1, 'escape'],
    ] as const) {
      const view = render(
        createElement(LifecycleHarness, { triggerTabIndex: tabIndex })
      )
      const opener = view.getByRole('button', { name: 'Asset opener' })
      opener.focus()
      fireEvent.click(opener)
      await act(async () => {
        await Promise.resolve()
      })
      const dialog = view.getByRole('dialog', { name: 'Confirm lifecycle' })
      expect(dialog.contains(document.activeElement)).toBe(true)
      if (dismiss === 'cancel')
        fireEvent.click(view.getByRole('button', { name: 'Cancel' }))
      else fireEvent.keyDown(dialog, { key: 'Escape' })
      await act(async () => {
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(document.activeElement).toBe(opener)
      cleanup()
    }
  })
})
