import { afterEach, expect, it, mock, spyOn } from 'bun:test'
import { cleanup, fireEvent, render, renderHook } from '@testing-library/react'
import { createElement, useRef } from 'react'
import {
  ImageService,
  type LibraryRow,
} from '../../../bindings/loom/internal/service'
import * as clipboard from '../../lib/clipboard'
import { emptySelection } from '../../lib/selection'
import type { CanvasActionsContext } from '../../routes/canvas-actions-context'
import { createCanvasBoardOwner } from './canvas-board-owner'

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

const { LibraryContextMenu } = await import('./library-context-menu')
const { useCanvasActionSystem } = await import('./use-canvas-action-system')

const expectedItemCommandIds = [
  'show-in-folders',
  'copy-original',
  'archive-selection',
  'unarchive-selection',
  'trash-selection',
  'restore-from-trash',
  'purge-selection',
  'compress-selection',
] as const

const excludedGlobalAndInspectorIds = [
  'move-rename-file',
  'add-tag',
  'save-prompt',
  'find-in-assets',
  'go-to-source',
  'go-to-derived',
  'remove-selected-relationships',
  'reverse-relationship',
  'remove-relationship',
  'paste-media',
  'undo',
  'redo',
  'show-commands',
  'select-all',
  'select-all-canvas',
  'clear-selection',
  'rescan-repository',
  'switch-repository',
  'fit-all',
  'auto-arrange-active',
]

function makeRow(overrides: Partial<LibraryRow> = {}): LibraryRow {
  return {
    id: 42,
    fileName: 'clicked.png',
    filePath: '/repo-a/sub/clicked.png',
    thumbUrl: '/thumb/42',
    width: 64,
    height: 64,
    promptText: '',
    tags: [],
    placed: false,
    paired: false,
    createdAt: '2026-01-01T00:00:00Z',
    archived: false,
    trashed: false,
    missing: false,
    groupId: 0,
    ...overrides,
  }
}

function renderActionSystem(
  overrides: Partial<CanvasActionsContext> = {},
  report = mock()
) {
  const owner = overrides.owner ?? createCanvasBoardOwner('/repo-a')
  const context = {
    owner,
    repoPath: '/repo-a',
    selection: { ...emptySelection, surface: 'assets', ids: [1] },
    selectedIds: () => [1],
    selectedImageRecords: [],
    displayNodes: [],
    selectedCanvasNodeIds: [],
    relationshipActions: [],
    canNavigateRelationship: true,
    canRemoveRelationship: true,
    visible: { current: [] },
    data: { images: [], relationships: [], groups: [] },
    go: mock(async () => {}),
    remove: mock(async () => {}),
    confirmTrash: mock(),
    setCompressTarget: mock(),
    reload: mock(async () => {}),
    requestInspectorCommand: mock(),
    undoActions: { undo: async () => {}, redo: async () => {} },
    paste: mock(async () => {}),
    ...overrides,
  } as unknown as CanvasActionsContext

  return renderHook(() =>
    useCanvasActionSystem({
      context,
      report,
      paletteOpen: false,
      setPaletteOpen: mock(),
      setRecentActionIds: mock(),
      pendingRecentAction: useRef(null),
      trashTarget: null,
      purgeTarget: null,
      host: useRef(null),
      paletteAssetRequest: 0,
      setPaletteAssets: mock(),
      setPaletteAssetsLoading: mock(),
      setPaletteAssetsError: mock(),
    })
  )
}

afterEach(() => {
  cleanup()
  mock.restore()
})

const rowCases = [
  {
    name: 'normal',
    row: makeRow(),
    expectedEnabled: [
      'show-in-folders',
      'copy-original',
      'archive-selection',
      'trash-selection',
      'purge-selection',
      'compress-selection',
    ],
  },
  {
    name: 'archived',
    row: makeRow({ archived: true }),
    expectedEnabled: [
      'show-in-folders',
      'copy-original',
      'unarchive-selection',
      'trash-selection',
      'purge-selection',
      'compress-selection',
    ],
  },
  {
    name: 'trashed',
    row: makeRow({ trashed: true }),
    expectedEnabled: [
      'show-in-folders',
      'copy-original',
      'archive-selection',
      'restore-from-trash',
      'purge-selection',
    ],
  },
  {
    name: 'missing',
    row: makeRow({ missing: true }),
    expectedEnabled: [
      'show-in-folders',
      'archive-selection',
      'trash-selection',
      'purge-selection',
    ],
  },
  {
    name: 'video',
    row: makeRow({ fileName: 'clip.mp4', filePath: '/repo-a/clip.mp4' }),
    expectedEnabled: [
      'show-in-folders',
      'copy-original',
      'archive-selection',
      'trash-selection',
      'purge-selection',
    ],
  },
] as const

for (const rowCase of rowCases) {
  for (const mode of ['legacy', 'view', 'edit'] as const) {
    it(`evaluates item menu availability for ${rowCase.name} row in ${mode} mode without data.images entry`, () => {
      const owner = createCanvasBoardOwner('/repo-a')
      owner.setMode(mode)
      const { result } = renderActionSystem({
        owner,
        selection: { surface: 'canvas', ids: [99], edges: [5], group: null },
        selectedIds: () => [99],
        data: {
          images: [],
          relationships: [{ id: 5, sourceImageId: 99, derivedImageId: 42 }],
          groups: [],
        },
      })
      const target = {
        repoPath: '/repo-a',
        ids: [rowCase.row.id],
        origin: 'assets' as const,
        records: [rowCase.row],
      }
      const actions = result.current.itemActionsFor(target)
      const actionIds = actions.map((action) => action.id)
      expect(actionIds.sort()).toEqual([...expectedItemCommandIds].sort())
      for (const excluded of excludedGlobalAndInspectorIds) {
        expect(actionIds).not.toContain(excluded)
      }
      const enabledIds = actions
        .filter((action) => action.enabled)
        .map((action) => action.id)
      expect(enabledIds.sort()).toEqual([...rowCase.expectedEnabled].sort())
    })
  }
}

it('executes every applicable item command against clicked item and captured repo without touching unrelated selection', async () => {
  const go = mock(async () => {})
  const remove = mock(async () => {})
  const confirmTrash = mock()
  const setCompressTarget = mock()
  const reloadForTarget = mock(async () => {})
  const requestInspectorCommand = mock()
  const setArchived = spyOn(ImageService, 'SetArchived').mockResolvedValue(
    undefined
  )
  const restore = spyOn(ImageService, 'RestoreImages').mockResolvedValue(
    undefined
  )
  const copy = spyOn(clipboard, 'copyMedia').mockResolvedValue(undefined)
  const { result } = renderActionSystem({
    repoPath: '/repo-a',
    selection: { surface: 'assets', ids: [1, 2], edges: [], group: null },
    selectedIds: () => [1, 2],
    go,
    remove,
    confirmTrash,
    setCompressTarget,
    reloadForTarget,
    requestInspectorCommand,
  })
  const trashedArchivedRow = makeRow({ id: 42, archived: true, trashed: true })
  const target = {
    repoPath: '/repo-a',
    ids: [42],
    origin: 'assets' as const,
    records: [trashedArchivedRow],
  }

  await result.current.executeItemAction('show-in-folders', target)
  expect(go).toHaveBeenCalledWith(42, true, {
    repoPath: '/repo-a',
    preserveSelection: true,
  })

  await result.current.executeItemAction('copy-original', target)
  expect(copy).toHaveBeenCalledWith('/repo-a', [42], false)
  copy.mockClear()
  await result.current.executeItemAction('copy-original', {
    repoPath: '/repo-a',
    ids: [7, 42],
    origin: 'assets',
    records: [makeRow({ id: 7, missing: true }), trashedArchivedRow],
  })
  expect(copy).toHaveBeenCalledWith('/repo-a', [42], false)
  copy.mockClear()
  await result.current.executeItemAction('copy-converted', target)
  expect(copy).not.toHaveBeenCalled()

  await result.current.executeItemAction('unarchive-selection', target)
  expect(setArchived).toHaveBeenCalledWith('/repo-a', 42, false)
  expect(reloadForTarget).toHaveBeenCalledWith('/repo-a', true)

  await result.current.executeItemAction('restore-from-trash', target)
  expect(restore).toHaveBeenCalledWith('/repo-a', [42])
  expect(reloadForTarget).toHaveBeenCalledWith('/repo-a', true)

  await result.current.executeItemAction('compress-selection', target)
  expect(setCompressTarget).not.toHaveBeenCalled()
  await result.current.executeItemAction('compress-selection', {
    ...target,
    records: [makeRow({ id: 42 })],
  })
  expect(setCompressTarget).toHaveBeenCalledWith({
    repoPath: '/repo-a',
    ids: [42],
    preserveSelection: true,
    returnFocusTo: null,
  })

  await result.current.executeItemAction('trash-selection', target)
  expect(confirmTrash).not.toHaveBeenCalled()
  await result.current.executeItemAction('trash-selection', {
    ...target,
    ids: [42, 43],
    records: [trashedArchivedRow, makeRow({ id: 43 })],
  })
  expect(confirmTrash).toHaveBeenCalledWith([43], {
    repoPath: '/repo-a',
    preserveSelection: true,
  })

  await result.current.executeItemAction('purge-selection', target)
  expect(remove).toHaveBeenCalledWith(true, target)
  expect(requestInspectorCommand).not.toHaveBeenCalled()
})

it('renders inline Rename in folders mode only, excludes global commands, and dismisses on Escape or outside click', () => {
  const row = makeRow({ id: 42, fileName: 'clicked.png' })
  const onClose = mock()
  const onRename = mock()
  const onRunAction = mock()
  const { result } = renderActionSystem()
  const itemActions = result.current.itemActionsFor({
    repoPath: '/repo-a',
    ids: [42],
    origin: 'assets',
    records: [row],
  })
  const view = render(
    createElement(LibraryContextMenu, {
      menu: {
        x: 10,
        y: 20,
        assetIds: [42],
        repoPath: '/repo-a',
        folder: 'sub',
        row,
      },
      mode: 'all',
      rows: [row],
      itemActions,
      onClose,
      onRename,
      onRunAction,
    })
  )
  expect(view.queryByRole('menuitem', { name: 'Rename…' })).toBeNull()
  expect(view.queryByRole('menuitem', { name: 'Show commands' })).toBeNull()
  expect(view.getByRole('menuitem', { name: 'Compress…' })).toBeTruthy()
  expect(view.getByRole('menuitem', { name: 'Show in Folders' })).toBeTruthy()

  view.rerender(
    createElement(LibraryContextMenu, {
      menu: {
        x: 10,
        y: 20,
        assetIds: [42],
        repoPath: '/repo-a',
        folder: 'sub',
        row,
      },
      mode: 'folders',
      rows: [row],
      itemActions,
      onClose,
      onRename,
      onRunAction,
    })
  )
  fireEvent.click(view.getByRole('menuitem', { name: 'Rename…' }))
  expect(view.getByRole('dialog', { name: 'Rename' })).toBeTruthy()
  fireEvent.change(view.getByLabelText('Rename file'), {
    target: { value: 'renamed.png' },
  })
  fireEvent.click(view.getByRole('button', { name: 'Rename', exact: true }))
  expect(onRename).toHaveBeenCalledWith(42, 'renamed.png', '/repo-a', 'sub')

  fireEvent.keyDown(window, { key: 'Escape' })
  expect(onClose).toHaveBeenCalledTimes(2)
  fireEvent.pointerDown(document.body)
  expect(onClose).toHaveBeenCalledTimes(3)

  for (const blockedRow of [
    makeRow({ id: 44, fileName: 'missing.png', missing: true }),
    makeRow({ id: 45, fileName: 'trashed.png', trashed: true }),
  ]) {
    view.rerender(
      createElement(LibraryContextMenu, {
        menu: {
          x: 10,
          y: 20,
          assetIds: [blockedRow.id],
          repoPath: '/repo-a',
          folder: 'sub',
          row: blockedRow,
        },
        mode: 'folders',
        rows: [blockedRow],
        itemActions,
        onClose,
        onRename,
        onRunAction,
      })
    )
    expect(view.queryByRole('menuitem', { name: 'Rename…' })).toBeNull()
  }
})

it('gates compress-selection on backend preconditions across video extensions and mixed selections', async () => {
  const owner = createCanvasBoardOwner('/repo-a')
  owner.setMode('edit')
  const setCompressTarget = mock()
  const { result } = renderActionSystem({
    owner,
    setCompressTarget,
  })
  for (const name of ['a.MOV', 'b.webm', 'c.mkv', 'd.avi']) {
    const actions = result.current.itemActionsFor({
      repoPath: '/repo-a',
      ids: [9],
      origin: 'assets',
      records: [
        makeRow({ id: 9, fileName: name, filePath: `/repo-a/${name}` }),
      ],
    })
    expect(
      actions.find((action) => action.id === 'compress-selection')?.enabled
    ).toBe(false)
  }
  const opener = document.createElement('button')
  document.body.append(opener)
  await result.current.executeItemAction('compress-selection', {
    repoPath: '/repo-a',
    ids: [1, 2, 3, 4],
    origin: 'assets',
    returnFocusTo: opener,
    records: [
      makeRow({ id: 1, trashed: true }),
      makeRow({ id: 2, missing: true }),
      makeRow({ id: 3, fileName: 'clip.mp4', filePath: '/repo-a/clip.mp4' }),
      makeRow({ id: 4, fileName: 'ok.png', filePath: '/repo-a/ok.png' }),
    ],
  })
  const targetCall = setCompressTarget.mock.calls.at(-1)?.[0] as
    | {
        repoPath: string
        ids: number[]
        preserveSelection?: boolean
        returnFocusTo?: HTMLElement | null
      }
    | undefined
  expect(targetCall?.repoPath).toBe('/repo-a')
  expect(targetCall?.ids).toEqual([4])
  expect(targetCall?.preserveSelection).toBe(true)
  expect(targetCall?.returnFocusTo).toBe(opener)
  opener.remove()

  const archiveSpy = spyOn(ImageService, 'SetArchived').mockResolvedValue()
  await result.current.executeItemAction('archive-selection', {
    repoPath: '/repo-a',
    ids: [1, 2],
    origin: 'assets',
    records: [
      makeRow({ id: 1, archived: false }),
      makeRow({ id: 2, archived: true }),
    ],
  })
  expect(archiveSpy).toHaveBeenCalledTimes(1)
  expect(archiveSpy).toHaveBeenCalledWith('/repo-a', 1, true)
  archiveSpy.mockClear()

  await result.current.executeItemAction('unarchive-selection', {
    repoPath: '/repo-a',
    ids: [1, 2],
    origin: 'assets',
    records: [
      makeRow({ id: 1, archived: false }),
      makeRow({ id: 2, archived: true }),
    ],
  })
  expect(archiveSpy).toHaveBeenCalledTimes(1)
  expect(archiveSpy).toHaveBeenCalledWith('/repo-a', 2, false)
})
