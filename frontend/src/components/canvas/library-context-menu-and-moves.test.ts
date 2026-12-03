import { afterEach, describe, expect, it, mock, spyOn } from 'bun:test'
import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { createElement, type DragEvent } from 'react'
import {
  ImageService,
  type LibraryRow,
} from '../../../bindings/loom/internal/service'
import type { CanvasAction } from '../../lib/action-catalog'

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
function Plural({
  value,
  one,
  other,
}: {
  value: number
  one: string
  other: string
}) {
  return (value === 1 ? one : other).replace('#', String(value))
}
mock.module('@lingui/react/macro', () => ({ Trans, Plural }))

const { LibraryContextMenu } = await import('./library-context-menu')
const { useLibraryFileActions } = await import('./use-library-file-actions')

function deferred<T = void>() {
  let resolve!: (value: T | PromiseLike<T>) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

const sampleRow = (id: number, fileName: string): LibraryRow =>
  ({
    id,
    fileName,
    archived: false,
    trashed: false,
    missing: false,
  }) as LibraryRow

const makeAction = (id: string, label: string): CanvasAction => ({
  id,
  category: 'Assets',
  label,
  defaultShortcut: '',
  shortcut: '',
  keywords: '',
  enabled: true,
  dangerous: false,
  run: () => {},
})

afterEach(() => {
  cleanup()
  mock.restore()
})

describe('LibraryContextMenu dismissal, focus, and keyboard navigation', () => {
  it('focuses the first item, navigates with Arrow/Home/End, and closes on outside pointerdown or Escape/Tab', () => {
    const onClose = mock(() => {})
    const onRename = mock(() => {})
    const onRunAction = mock(() => {})
    const row = sampleRow(11, 'alpha.png')
    const menu = {
      x: 40,
      y: 40,
      assetIds: [11],
      repoPath: '/repo-a',
      folder: 'nested',
      row,
    }
    const { container, getByRole, rerender } = render(
      createElement(
        'div',
        null,
        createElement('button', { type: 'button' }, 'Outside target'),
        createElement(LibraryContextMenu, {
          menu,
          mode: 'folders',
          rows: [row],
          itemActions: [
            makeAction('compress-selection', 'Compress…'),
            makeAction('reveal-assets-in-folders', 'Show in Folders'),
            makeAction('archive-selection', 'Archive'),
          ],
          onClose,
          onRename,
          onRunAction,
        })
      )
    )

    const renameButton = getByRole('menuitem', { name: 'Rename…' })
    const compressButton = getByRole('menuitem', { name: 'Compress…' })
    const showButton = getByRole('menuitem', { name: 'Show in Folders' })
    const archiveButton = getByRole('menuitem', { name: 'Archive' })

    expect(document.activeElement).toBe(renameButton)
    const menuEl = getByRole('menu')
    fireEvent.keyDown(menuEl, { key: 'ArrowDown' })
    expect(document.activeElement).toBe(compressButton)
    fireEvent.keyDown(menuEl, { key: 'End' })
    expect(document.activeElement).toBe(archiveButton)
    fireEvent.keyDown(menuEl, { key: 'ArrowDown' })
    expect(document.activeElement).toBe(renameButton)
    fireEvent.keyDown(menuEl, { key: 'ArrowUp' })
    expect(document.activeElement).toBe(archiveButton)
    fireEvent.keyDown(menuEl, { key: 'Home' })
    expect(document.activeElement).toBe(renameButton)

    // Pointerdown inside menu does not dismiss
    fireEvent.pointerDown(showButton, { button: 2 })
    expect(onClose).not.toHaveBeenCalled()

    // Outside secondary pointerdown dismisses immediately
    const outsideButton = container.querySelector('button')
    if (!outsideButton) throw new Error('Expected outside button')
    fireEvent.pointerDown(outsideButton, { button: 2 })
    expect(onClose).toHaveBeenCalledTimes(1)

    // Inline rename focuses input and returns focus to menu on Escape
    fireEvent.click(renameButton)
    expect(getByRole('dialog', { name: 'Rename' })).toBeTruthy()
    const renameInput = getByRole('textbox', { name: 'Rename file' })
    expect(document.activeElement).toBe(renameInput)
    fireEvent.keyDown(renameInput, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(1)
    expect(document.activeElement).toBe(
      getByRole('menuitem', { name: 'Rename…' })
    )

    // Tab, Shift+Tab, and Escape dismiss cleanly with expected focus behavior
    fireEvent.keyDown(getByRole('menu'), { key: 'Tab' })
    expect(onClose).toHaveBeenCalledTimes(2)
    fireEvent.keyDown(getByRole('menu'), { key: 'Tab', shiftKey: true })
    expect(onClose).toHaveBeenCalledTimes(3)
    fireEvent.keyDown(getByRole('menu'), { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(4)

    rerender(
      createElement(LibraryContextMenu, {
        menu: null,
        mode: 'folders',
        rows: [row],
        itemActions: [],
        onClose,
        onRename,
        onRunAction,
      })
    )
  })

  it('leaves focus free on Tab and Shift+Tab close while restoring trigger focus on Escape close', () => {
    for (const dismissKey of [
      { key: 'Escape', shiftKey: false, restoresTrigger: true },
      { key: 'Tab', shiftKey: false, restoresTrigger: false },
      { key: 'Tab', shiftKey: true, restoresTrigger: false },
    ]) {
      const row = sampleRow(11, 'alpha.png')
      const menu = {
        x: 40,
        y: 40,
        assetIds: [11],
        repoPath: '/repo-a',
        folder: 'nested',
        row,
      }
      const { getByRole, rerender } = render(
        createElement(
          'div',
          null,
          createElement('button', { type: 'button' }, 'Trigger item'),
          createElement(LibraryContextMenu, {
            menu: null,
            mode: 'all',
            rows: [row],
            itemActions: [makeAction('show-in-folders', 'Show in Folders')],
            onClose: () => {},
            onRename: () => {},
            onRunAction: () => {},
          })
        )
      )
      const trigger = getByRole('button', { name: 'Trigger item' })
      trigger.focus()
      rerender(
        createElement(
          'div',
          null,
          createElement('button', { type: 'button' }, 'Trigger item'),
          createElement(LibraryContextMenu, {
            menu,
            mode: 'all',
            rows: [row],
            itemActions: [makeAction('show-in-folders', 'Show in Folders')],
            onClose: () => {},
            onRename: () => {},
            onRunAction: () => {},
          })
        )
      )
      expect(document.activeElement).toBe(
        getByRole('menuitem', { name: 'Show in Folders' })
      )
      fireEvent.keyDown(getByRole('menu'), {
        key: dismissKey.key,
        shiftKey: dismissKey.shiftKey,
      })
      rerender(
        createElement(
          'div',
          null,
          createElement('button', { type: 'button' }, 'Trigger item'),
          createElement(LibraryContextMenu, {
            menu: null,
            mode: 'all',
            rows: [row],
            itemActions: [makeAction('show-in-folders', 'Show in Folders')],
            onClose: () => {},
            onRename: () => {},
            onRunAction: () => {},
          })
        )
      )
      if (dismissKey.restoresTrigger)
        expect(document.activeElement).toBe(trigger)
      else expect(document.activeElement).not.toBe(trigger)
      cleanup()
    }
  })
})

function MoveHarness({
  path,
  rows,
  change,
  onError,
  onReady,
}: {
  path: string
  rows: LibraryRow[]
  change: () => Promise<void>
  onError: (error: unknown) => void
  onReady: (value: ReturnType<typeof useLibraryFileActions>) => void
}) {
  onReady(useLibraryFileActions({ path, rows, change, onError }))
  return null
}

describe('useLibraryFileActions repository switch and unmount guards', () => {
  it('ignores delayed drag-move settlement and refresh failures after repo switches (A->B, A->B->A) and unmount', async () => {
    const moveGates: ReturnType<typeof deferred<void>>[] = []
    spyOn(ImageService, 'MoveFile').mockImplementation(() => {
      const gate = deferred<void>()
      moveGates.push(gate)
      return gate.promise as ReturnType<typeof ImageService.MoveFile>
    })
    spyOn(console, 'error').mockImplementation(() => {})

    const change = mock(async () => {})
    const onError = mock((_error: unknown) => {})
    let actions!: ReturnType<typeof useLibraryFileActions>
    const setActions = (value: ReturnType<typeof useLibraryFileActions>) => {
      actions = value
    }
    const rows = [sampleRow(1, 'alpha.png')]

    const startDrop = (repoPath: string) => {
      const event = {
        preventDefault: () => {},
        dataTransfer: {
          getData: () => JSON.stringify({ repoPath, ids: [1] }),
        },
      } as unknown as DragEvent
      actions.dropInto(event, 'target-folder')
    }

    // 1. A -> B while MoveFile is pending
    const view = render(
      createElement(MoveHarness, {
        path: '/repo-a',
        rows,
        change,
        onError,
        onReady: setActions,
      })
    )
    startDrop('/repo-a')
    expect(moveGates).toHaveLength(1)
    view.rerender(
      createElement(MoveHarness, {
        path: '/repo-b',
        rows,
        change,
        onError,
        onReady: setActions,
      })
    )
    await act(async () => {
      moveGates[0]?.reject(new Error('late move error after switch'))
      await Promise.resolve()
    })
    expect(change).not.toHaveBeenCalled()
    expect(onError).not.toHaveBeenCalled()

    // 2. A -> B -> A (same path revisited) while MoveFile is pending
    view.rerender(
      createElement(MoveHarness, {
        path: '/repo-a',
        rows,
        change,
        onError,
        onReady: setActions,
      })
    )
    startDrop('/repo-a')
    expect(moveGates).toHaveLength(2)
    view.rerender(
      createElement(MoveHarness, {
        path: '/repo-b',
        rows,
        change,
        onError,
        onReady: setActions,
      })
    )
    view.rerender(
      createElement(MoveHarness, {
        path: '/repo-a',
        rows,
        change,
        onError,
        onReady: setActions,
      })
    )
    await act(async () => {
      moveGates[1]?.resolve()
      await Promise.resolve()
    })
    expect(change).not.toHaveBeenCalled()
    expect(onError).not.toHaveBeenCalled()

    // 3. Delayed change() failure after unmount is ignored
    const refreshGate = deferred<void>()
    const failingChange = mock(() => refreshGate.promise)
    const unmountView = render(
      createElement(MoveHarness, {
        path: '/repo-a',
        rows,
        change: failingChange,
        onError,
        onReady: setActions,
      })
    )
    startDrop('/repo-a')
    expect(moveGates).toHaveLength(3)
    await act(async () => {
      moveGates[2]?.resolve()
      await Promise.resolve()
    })
    expect(failingChange).toHaveBeenCalledTimes(1)
    unmountView.unmount()
    await act(async () => {
      refreshGate.reject(new Error('late refresh failure after unmount'))
      await Promise.resolve()
    })
    expect(onError).not.toHaveBeenCalled()

    // 4. Same-repo failure without switching reports aggregated move error normally
    view.rerender(
      createElement(MoveHarness, {
        path: '/repo-a',
        rows,
        change,
        onError,
        onReady: setActions,
      })
    )
    startDrop('/repo-a')
    expect(moveGates).toHaveLength(4)
    await act(async () => {
      moveGates[3]?.reject(new Error('permission denied'))
      await Promise.resolve()
    })
    expect(change).toHaveBeenCalledTimes(1)
    expect(onError).toHaveBeenCalledTimes(1)
    expect(String((onError.mock.calls[0]?.[0] as Error)?.message)).toContain(
      'permission denied'
    )
  })
})

describe('Context menu opener focus capture', () => {
  it('restores focus for non-dialog commands and inline rename while forwarding returnFocusTo for dialog commands', () => {
    const row = sampleRow(11, 'alpha.png')
    const onClose = mock(() => {})
    const onRename = mock(() => {})
    const onRunAction = mock(() => {})
    const compress = makeAction('compress-selection', 'Compress…')
    const copy = makeAction('copy-original', 'Copy original media')
    const menu = {
      x: 40,
      y: 40,
      assetIds: [11],
      repoPath: '/repo-a',
      folder: 'nested',
      row,
    }
    const renderMenu = (openMenu: typeof menu | null) =>
      createElement(
        'div',
        null,
        createElement('button', { type: 'button' }, 'Trigger item'),
        createElement(LibraryContextMenu, {
          menu: openMenu,
          mode: 'folders',
          rows: [row],
          itemActions: [compress, copy],
          onClose,
          onRename,
          onRunAction,
        })
      )
    const { getByRole, rerender } = render(renderMenu(null))
    const trigger = getByRole('button', { name: 'Trigger item' })

    trigger.focus()
    rerender(renderMenu(menu))
    fireEvent.click(getByRole('menuitem', { name: 'Copy original media' }))
    expect(onRunAction).toHaveBeenLastCalledWith(copy, menu, trigger)
    rerender(renderMenu(null))
    expect(document.activeElement).toBe(trigger)

    trigger.focus()
    rerender(renderMenu(menu))
    fireEvent.click(getByRole('menuitem', { name: 'Rename…' }))
    fireEvent.click(getByRole('button', { name: 'Rename', exact: true }))
    expect(onRename).toHaveBeenCalledTimes(1)
    rerender(renderMenu(null))
    expect(document.activeElement).toBe(trigger)

    trigger.focus()
    rerender(renderMenu(menu))
    fireEvent.click(getByRole('menuitem', { name: 'Compress…' }))
    expect(onRunAction).toHaveBeenLastCalledWith(compress, menu, trigger)
    rerender(renderMenu(null))
    expect(document.activeElement).not.toBe(trigger)
  })
})
