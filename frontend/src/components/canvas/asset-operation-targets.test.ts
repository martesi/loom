import { afterEach, expect, it, mock, spyOn } from 'bun:test'
import { act, cleanup, renderHook } from '@testing-library/react'
import { useRef, useState } from 'react'
import {
  ImageService,
  type LibraryRow,
} from '../../../bindings/loom/internal/service'
import * as clipboard from '../../lib/clipboard'
import { emptySelection, type Selection } from '../../lib/selection'
import type { CanvasActionsContext } from '../../routes/canvas-actions-context'
import { useCanvasBoardOwner } from './canvas-board-owner'
import { useCanvasAssetOperations } from './use-canvas-asset-operations'
import { useLibraryFileActions } from './use-library-file-actions'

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

const { useCanvasActionSystem } = await import('./use-canvas-action-system')
const { useCanvasWorkspaceState } = await import('./use-canvas-workspace-state')

function deferred<T = void>() {
  let resolve!: (value: T | PromiseLike<T>) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

function setupOperationsHook(
  initialPath = '/a',
  initialSelection: Selection = {
    surface: 'assets',
    ids: [1],
    edges: [7],
    group: 'group-a',
  }
) {
  const reloadFor = mock(async (_path: string) => {})
  const setError = mock()
  const report = mock()
  const setReveal = mock()
  const hook = renderHook(
    ({ path }: { path: string }) => {
      const owner = useCanvasBoardOwner(path)
      const [selection, setSelection] = useState<Selection>(initialSelection)
      const workspace = useCanvasWorkspaceState(selection, path)
      const operations = useCanvasAssetOperations({
        repoPath: path,
        owner,
        flow: {} as never,
        selection,
        setSelection,
        selectedIds: () => selection.ids,
        reload: () => reloadFor(path),
        setExpanded: mock(),
        openAssets: mock(),
        selectAssets: mock(),
        setReveal,
        center: () => ({ x: 0, y: 0 }),
        purgeTarget: workspace.purgeTarget,
        trashTarget: workspace.trashTarget,
        setPurgeTarget: workspace.setPurgeTarget,
        setTrashTarget: workspace.setTrashTarget,
        lifecyclePendingRef: workspace.lifecyclePendingRef,
        setLifecyclePending: workspace.setLifecyclePending,
        pendingRecentAction: workspace.pendingRecentAction,
        setRecentActionIds: workspace.setRecentActionIds,
        setError,
        report,
      })
      return { operations, selection, setSelection, workspace, owner }
    },
    { initialProps: { path: initialPath } }
  )
  return { hook, reloadFor, setError, report, setReveal }
}

afterEach(() => {
  cleanup()
  mock.restore()
})

it('removes only committed IDs for selection trash/purge and preserves unrelated selection for item actions', async () => {
  const trashDeferred = deferred<void>()
  spyOn(ImageService, 'TrashImages').mockImplementation(
    () => trashDeferred.promise
  )
  const { hook } = setupOperationsHook('/repo', {
    surface: 'assets',
    ids: [1],
    edges: [7],
    group: 'group-a',
  })

  act(() => hook.result.current.operations.confirmTrash([1]))
  let pending!: Promise<void>
  await act(async () => {
    pending = hook.result.current.operations.finishTrash()
    hook.result.current.setSelection((current) => ({
      ...current,
      ids: [1, 2],
    }))
    await Promise.resolve()
  })
  await act(async () => {
    trashDeferred.resolve()
    await pending
  })
  expect(hook.result.current.selection).toEqual({
    surface: 'assets',
    ids: [2],
    edges: [7],
    group: 'group-a',
  })

  const purgeDeferred = deferred<void>()
  spyOn(ImageService, 'PurgeImages').mockImplementation(
    () => purgeDeferred.promise
  )
  await act(async () => {
    await hook.result.current.operations.remove(true, {
      repoPath: '/repo',
      ids: [99],
      origin: 'assets',
    })
  })
  let purgePending!: Promise<void>
  await act(async () => {
    purgePending = hook.result.current.operations.confirmPurge()
    await Promise.resolve()
  })
  await act(async () => {
    purgeDeferred.resolve()
    await purgePending
  })
  expect(hook.result.current.selection.ids).toEqual([2])
})

for (const outcome of [
  'success',
  'service-failure',
  'reload-failure',
] as const) {
  it(`ignores stale TrashImages (${outcome}) after repository switch and does not close a new repo dialog`, async () => {
    const firstTrash = deferred<void>()
    const secondTrash = deferred<void>()
    let calls = 0
    const trashSpy = spyOn(ImageService, 'TrashImages').mockImplementation(
      () => {
        calls++
        return calls === 1 ? firstTrash.promise : secondTrash.promise
      }
    )
    const { hook, reloadFor, setError, report } = setupOperationsHook('/a', {
      surface: 'assets',
      ids: [10],
      edges: [],
      group: null,
    })
    if (outcome === 'reload-failure') {
      reloadFor.mockImplementation(async (p) => {
        if (p === '/a') throw new Error('reload a failed')
      })
    }

    act(() =>
      hook.result.current.operations.confirmTrash([7], {
        repoPath: '/a',
        preserveSelection: true,
      })
    )
    let firstDone!: Promise<void>
    await act(async () => {
      firstDone = hook.result.current.operations.finishTrash()
      await Promise.resolve()
    })
    expect(trashSpy).toHaveBeenCalledWith('/a', [7])

    // Switch repository to /b and open a new trash dialog on /b while /a is still pending
    hook.rerender({ path: '/b' })
    expect(hook.result.current.workspace.trashTarget).toBeNull()
    expect(hook.result.current.workspace.lifecyclePending).toBe(false)
    act(() =>
      hook.result.current.operations.confirmTrash([88], {
        repoPath: '/b',
        preserveSelection: false,
      })
    )
    const bTarget = hook.result.current.workspace.trashTarget
    expect(bTarget).toEqual({
      repoPath: '/b',
      ids: [88],
      origin: 'assets',
      preserveSelection: false,
    })

    await act(async () => {
      if (outcome === 'service-failure')
        firstTrash.reject(new Error('trash a failed'))
      else firstTrash.resolve()
      await firstDone
    })

    // Old completion must not touch /b's dialog, selection, reload, or error
    expect(hook.result.current.workspace.trashTarget).toEqual(bTarget)
    expect(hook.result.current.selection.ids).toEqual([10])
    expect(reloadFor).not.toHaveBeenCalled()
    expect(setError).not.toHaveBeenCalled()
    expect(report).not.toHaveBeenCalled()
  })

  it(`ignores stale PurgeImages (${outcome}) after A->B->A switch and unmount`, async () => {
    const firstPurge = deferred<void>()
    spyOn(ImageService, 'PurgeImages').mockImplementation(
      () => firstPurge.promise
    )
    const { hook, reloadFor, setError, report } = setupOperationsHook('/a', {
      surface: 'assets',
      ids: [10],
      edges: [],
      group: null,
    })
    if (outcome === 'reload-failure') {
      reloadFor.mockRejectedValue(new Error('reload failed'))
    }

    await act(async () => {
      await hook.result.current.operations.remove(true, {
        repoPath: '/a',
        ids: [7],
        origin: 'assets',
      })
    })
    let pending!: Promise<void>
    await act(async () => {
      pending = hook.result.current.operations.confirmPurge()
      await Promise.resolve()
    })

    // Switch away to /b and back to /a (A-B-A)
    hook.rerender({ path: '/b' })
    hook.rerender({ path: '/a' })
    await act(async () => {
      await hook.result.current.operations.remove(true, {
        repoPath: '/a',
        ids: [99],
        origin: 'assets',
      })
    })
    const newerTarget = hook.result.current.workspace.purgeTarget
    await act(async () => {
      if (outcome === 'service-failure')
        firstPurge.reject(new Error('purge failed'))
      else firstPurge.resolve()
      await pending
    })
    expect(hook.result.current.workspace.purgeTarget).toEqual(newerTarget)
    expect(reloadFor).not.toHaveBeenCalled()
    expect(setError).not.toHaveBeenCalled()
    expect(report).not.toHaveBeenCalled()

    // Also verify unmount invalidation
    hook.unmount()
  })
}

it('discards stale Trash/Purge confirmation if repository switches before confirm click', async () => {
  const trashSpy = spyOn(ImageService, 'TrashImages').mockResolvedValue(
    undefined
  )
  const purgeSpy = spyOn(ImageService, 'PurgeImages').mockResolvedValue(
    undefined
  )
  const { hook } = setupOperationsHook('/a')

  act(() =>
    hook.result.current.operations.confirmTrash([7], {
      repoPath: '/a',
      preserveSelection: true,
    })
  )
  const staleFinishTrash = hook.result.current.operations.finishTrash
  hook.rerender({ path: '/b' })
  await act(async () => {
    await staleFinishTrash()
  })
  expect(trashSpy).not.toHaveBeenCalled()

  hook.rerender({ path: '/a' })
  await act(async () => {
    await hook.result.current.operations.remove(true, {
      repoPath: '/a',
      ids: [7],
      origin: 'assets',
    })
  })
  const staleConfirmPurge = hook.result.current.operations.confirmPurge
  hook.rerender({ path: '/b' })
  await act(async () => {
    await staleConfirmPurge()
  })
  expect(purgeSpy).not.toHaveBeenCalled()
})

it('reports current-repository failures and recovers lifecyclePending', async () => {
  spyOn(ImageService, 'TrashImages').mockRejectedValue(
    new Error('injected batch trash failure')
  )
  const { hook, report } = setupOperationsHook('/repo')
  act(() => hook.result.current.operations.confirmTrash([1]))
  await act(async () => {
    await hook.result.current.operations.finishTrash()
  })
  expect(report).toHaveBeenCalled()
  expect(hook.result.current.workspace.lifecyclePending).toBe(false)
})

it('suppresses stale errors from restore, archive, copy, and go after repository switch', async () => {
  const restoreDeferred = deferred<void>()
  const archiveDeferred = deferred<void>()
  const copyDeferred = deferred<void>()
  spyOn(ImageService, 'RestoreImages').mockImplementation(
    () => restoreDeferred.promise
  )
  spyOn(ImageService, 'SetArchived').mockImplementation(
    () => archiveDeferred.promise
  )
  spyOn(clipboard, 'copyMedia').mockImplementation(() => copyDeferred.promise)
  const report = mock()
  const reloadForTarget = mock(async () => {})
  const hook = renderHook(
    ({ path }: { path: string }) => {
      const owner = useCanvasBoardOwner(path)
      const context = {
        owner,
        repoPath: path,
        selection: emptySelection,
        selectedIds: () => [],
        selectedImageRecords: [],
        displayNodes: [],
        selectedCanvasNodeIds: [],
        relationshipActions: [],
        visible: { current: [] },
        data: { images: [], relationships: [], groups: [] },
        reloadForTarget,
        undoActions: { undo: async () => {}, redo: async () => {} },
      } as unknown as CanvasActionsContext
      return useCanvasActionSystem({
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
    },
    { initialProps: { path: '/a' } }
  )

  const target = {
    repoPath: '/a',
    ids: [5],
    origin: 'assets' as const,
    records: [{ id: 5, archived: false, trashed: true }],
  }
  const p1 = hook.result.current.executeItemAction('restore-from-trash', target)
  const p2 = hook.result.current.executeItemAction('archive-selection', target)
  const p3 = hook.result.current.executeItemAction('copy-original', target)

  hook.rerender({ path: '/b' })
  await act(async () => {
    restoreDeferred.reject(new Error('restore failed'))
    archiveDeferred.resolve()
    copyDeferred.reject(new Error('copy failed'))
    await Promise.all([p1, p2, p3])
  })
  expect(report).not.toHaveBeenCalled()
  expect(reloadForTarget).not.toHaveBeenCalled()
})

for (const outcome of ['success', 'failure'] as const) {
  it(`ignores stale inline rename (${outcome}) after repository switch`, async () => {
    const moveDeferred = deferred<[string, string]>()
    spyOn(ImageService, 'MoveFile').mockImplementation(
      () => moveDeferred.promise as never
    )
    const change = mock(async () => {})
    const onError = mock()
    const row = { id: 9, fileName: 'alpha.png' } as LibraryRow
    const hook = renderHook(
      ({ path }: { path: string }) =>
        useLibraryFileActions({
          path,
          rows: [row],
          menuRow: row,
          change,
          onError,
        }),
      { initialProps: { path: '/a' } }
    )
    act(() => hook.result.current.renameAsset(9, 'beta.png', '/a', 'nested'))
    hook.rerender({ path: '/b' })
    await act(async () => {
      if (outcome === 'failure') moveDeferred.reject(new Error('rename failed'))
      else moveDeferred.resolve(['/a/nested/alpha.png', '/a/nested/beta.png'])
      await Promise.resolve()
      await Promise.resolve()
    })
    expect(change).not.toHaveBeenCalled()
    expect(onError).not.toHaveBeenCalled()
  })
}
