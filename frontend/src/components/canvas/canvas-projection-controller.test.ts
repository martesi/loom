import { afterEach, expect, it, mock, spyOn } from 'bun:test'
import { act, cleanup, renderHook } from '@testing-library/react'
import type { Edge, Node, Viewport } from '@xyflow/react'
import { StrictMode, useEffect, useState } from 'react'
import {
  ImageService,
  SettingsService,
} from '../../../bindings/loom/internal/service'
import { GROUP_SPACING_KEY } from '../../lib/group-spacing'
import { createCanvasBoardOwner } from './canvas-board-owner'
import { useCanvasCamera } from './use-canvas-camera'
import { useCanvasProjectionController } from './use-canvas-projection-controller'

afterEach(() => {
  cleanup()
  mock.restore()
})

const nodes: Node[] = ['a', 'a1', 'a2', 'b', 'b1', 'b2', 'c', 'c1'].map(
  (id) => ({ id, position: { x: 0, y: 0 }, width: 150, height: 110, data: {} })
)
const edge = (id: string, source: string, target: string): Edge => ({
  id,
  source,
  target,
})
const initialEdges = [
  edge('a', 'a', 'a1'),
  edge('b', 'b', 'b1'),
  edge('c', 'c', 'c1'),
]
const orders = new Map([
  ['a', 1],
  ['a2', 4],
  ['b', 2],
  ['b2', 5],
  ['c', 3],
])

function setupOwner() {
  spyOn(ImageService, 'LoadCanvas').mockResolvedValue({
    images: [],
    relationships: [],
    groups: [],
  } as never)
  spyOn(ImageService, 'GetLayoutSnapshot').mockResolvedValue({
    revision: '1',
    images: [],
    relationships: [],
  } as never)
  return createCanvasBoardOwner('/repo')
}

for (const explicit of [false, true])
  it(`${explicit ? 'preserves an explicit anchor' : 'uses the current viewport center'} after panning between compensated layouts`, async () => {
    const owner = setupOwner()
    const board = await owner.refresh()
    if (!board) throw new Error('missing board')
    let viewport: Viewport = { x: 0, y: 0, zoom: 1 }
    const flow = {
      getViewport: () => viewport,
      setViewport: async (next: Viewport) => {
        viewport = next
        return true
      },
    }
    const { result } = renderHook(() => {
      const [display, setNodes] = useState<Node[]>([])
      const controller = useCanvasProjectionController({
        owner,
        nodes: display,
        setNodes,
        setEdges: () => {},
        host: { current: null },
        flow,
        report: mock(),
        reconcileSelection: mock(),
      })
      return { controller, display }
    })
    const reconcile = (edges: Edge[]) =>
      result.current.controller.reconcile(
        board,
        { nodes, edges, pairingOrders: orders },
        []
      )
    act(() => {
      reconcile(initialEdges)
    })
    await act(async () => {
      await result.current.controller.transitionMode('view')
    })
    const position = (id: string) => {
      const node = result.current.display.find((item) => item.id === id)
      if (!node) throw new Error(`missing ${id}`)
      return node.position
    }
    viewport = { x: -position('b').x, y: -position('b').y, zoom: 1 }
    act(() => result.current.controller.updateViewport(viewport))
    if (explicit) act(() => result.current.controller.setAnchor(position('b')))
    const extendedA = [...initialEdges, edge('a2', 'a', 'a2')]
    act(() => {
      reconcile(extendedA)
    })
    viewport = { x: -position('c').x * 2, y: -position('c').y * 2, zoom: 2 }
    act(() => result.current.controller.updateViewport(viewport))
    const target = explicit ? 'b' : 'c'
    const before = {
      x: position(target).x * viewport.zoom + viewport.x,
      y: position(target).y * viewport.zoom + viewport.y,
    }
    act(() => {
      reconcile([...extendedA, edge('b2', 'b', 'b2')])
    })
    expect({
      x: position(target).x * viewport.zoom + viewport.x,
      y: position(target).y * viewport.zoom + viewport.y,
    }).toEqual(before)
  })

async function setupPublicController(report: (error: unknown) => void) {
  spyOn(globalThis, 'requestAnimationFrame').mockImplementation((callback) => {
    queueMicrotask(() => callback(performance.now() + 300))
    return 1
  })
  const owner = setupOwner()
  const board = await owner.refresh()
  if (!board) throw new Error('missing board')
  const commit = spyOn(owner, 'commitDisplayedLayout').mockResolvedValue(
    undefined as never
  )
  let viewport: Viewport = { x: 0, y: 0, zoom: 1 }
  const setViewport = mock(async (next: Viewport) => {
    viewport = next
    return true
  })
  const flow = {
    getViewport: () => viewport,
    setViewport,
  }
  const host = {
    current: { clientWidth: 1000, clientHeight: 700 } as HTMLDivElement,
  }
  const hook = renderHook(() => {
    const [display, setNodes] = useState<Node[]>([])
    const camera = useCanvasCamera('/repo', flow as never, host, report)
    const controller = useCanvasProjectionController({
      owner,
      nodes: display,
      setNodes,
      setEdges: () => {},
      host,
      flow,
      camera,
      repoPath: '/repo',
      report,
      reconcileSelection: mock(),
    })
    return { controller, camera }
  })
  act(() =>
    hook.result.current.controller.reconcile(
      board,
      { nodes, edges: initialEdges, pairingOrders: orders },
      []
    )
  )
  return { owner, hook, commit, flow, setViewport }
}

for (const failedKey of ['canvas_layout_width', GROUP_SPACING_KEY]) {
  it(`keeps camera and mode intact after ${failedKey} fails, then retries through the owner queue`, async () => {
    const error = new Error(`${failedKey} unavailable`)
    const report = mock()
    const { owner, hook, commit, flow, setViewport } =
      await setupPublicController(report)
    const persistViewport = spyOn(
      ImageService,
      'SetViewport'
    ).mockResolvedValue(undefined as never)
    let failRead = true
    spyOn(SettingsService, 'Get').mockImplementation((_path, key) => {
      if (key === failedKey && failRead) {
        failRead = false
        return Promise.reject(error)
      }
      if (key === 'canvas_layout_width') return Promise.resolve('1800')
      if (key === GROUP_SPACING_KEY) return Promise.resolve('180')
      return Promise.resolve('')
    })

    await expect(
      hook.result.current.controller.transitionMode('view')
    ).rejects.toThrow(error)

    expect(report).toHaveBeenCalledWith(error)
    expect(commit).not.toHaveBeenCalled()
    expect(owner.getMode()).toBe('legacy')
    expect(flow.getViewport()).toEqual({ x: 0, y: 0, zoom: 1 })
    expect(setViewport).not.toHaveBeenCalled()
    expect(persistViewport).not.toHaveBeenCalled()
    expect(hook.result.current.camera.layoutPending()).toBe(false)

    await act(async () => {
      await hook.result.current.controller.transitionMode('view')
      await hook.result.current.camera.camera.drain()
    })

    expect(owner.getMode()).toBe('view')
    expect(commit).toHaveBeenCalledTimes(1)
    expect(setViewport).toHaveBeenCalledTimes(1)
    expect(persistViewport).toHaveBeenCalledTimes(1)
    expect(hook.result.current.camera.layoutPending()).toBe(false)
  })
}

for (const ending of ['unmount', 'owner change'] as const) {
  for (const strict of [false, true]) {
    it(`drops a transition queued behind refresh on ${ending}${strict ? ' in StrictMode' : ''}`, async () => {
      const owner = setupOwner()
      const board = await owner.refresh()
      if (!board) throw new Error('missing board')
      const setNodes = mock(() => {})
      const setEdges = mock(() => {})
      const setViewport = mock(async (_viewport: Viewport) => true)
      const flow = { getViewport: () => ({ x: 0, y: 0, zoom: 1 }), setViewport }
      const hook = renderHook(
        ({ currentOwner }) =>
          useCanvasProjectionController({
            owner: currentOwner,
            nodes: [],
            setNodes,
            setEdges,
            host: { current: null },
            flow,
            report: mock(),
            reconcileSelection: mock(),
          }),
        {
          initialProps: { currentOwner: owner },
          wrapper: strict ? StrictMode : undefined,
        }
      )
      act(() => {
        hook.result.current.reconcile(
          board,
          { nodes, edges: initialEdges, pairingOrders: orders },
          []
        )
      })
      await act(async () => {
        await hook.result.current.transitionMode('view')
      })
      setNodes.mockClear()
      setEdges.mockClear()
      setViewport.mockClear()
      let release: (value: never) => void = () => {}
      spyOn(ImageService, 'LoadCanvas').mockImplementation(
        () =>
          new Promise((resolve) => {
            release = resolve
          })
      )
      const refresh = owner.execute(() => owner.refresh())
      await act(async () => {
        await Promise.resolve()
      })
      const transition = hook.result.current.transitionMode('edit')
      if (ending === 'unmount') hook.unmount()
      else hook.rerender({ currentOwner: createCanvasBoardOwner('/other') })
      owner.dispose()
      await act(async () => {
        release({ images: [], relationships: [], groups: [] } as never)
        await refresh
        await transition
      })
      expect(setNodes).not.toHaveBeenCalled()
      expect(setEdges).not.toHaveBeenCalled()
      expect(setViewport).not.toHaveBeenCalled()
    })
  }
}

it('invalidates the first StrictMode effect lifetime without cancelling the second', async () => {
  const owner = setupOwner()
  const board = await owner.refresh()
  if (!board) throw new Error('missing board')
  let release = () => {}
  const blocker = owner.execute(
    () =>
      new Promise<void>((resolve) => {
        release = resolve
      })
  )
  await act(async () => {
    await Promise.resolve()
  })
  const setNodes = mock(() => {})
  const setEdges = mock(() => {})
  const setViewport = mock(async (_viewport: Viewport) => true)
  const flow = { getViewport: () => ({ x: 0, y: 0, zoom: 1 }), setViewport }
  const transitions: Promise<void>[] = []
  renderHook(
    () => {
      const controller = useCanvasProjectionController({
        owner,
        nodes: [],
        setNodes,
        setEdges,
        host: { current: null },
        flow,
        report: mock(),
        reconcileSelection: mock(),
      })
      // biome-ignore lint/correctness/useExhaustiveDependencies: exercise the two StrictMode mount lifetimes only.
      useEffect(() => {
        controller.reconcile(
          board,
          { nodes, edges: initialEdges, pairingOrders: orders },
          []
        )
        transitions.push(controller.transitionMode('view'))
      }, [])
    },
    { wrapper: StrictMode }
  )
  expect(transitions).toHaveLength(2)
  await act(async () => {
    release()
    await blocker
    await Promise.all(transitions)
  })
  expect(setNodes).toHaveBeenCalledTimes(1)
  expect(setEdges).toHaveBeenCalledTimes(1)
  expect(setViewport).toHaveBeenCalledTimes(1)
})

it('samples the queued transition viewport when layout starts', async () => {
  const owner = setupOwner()
  const board = await owner.refresh()
  if (!board) throw new Error('missing board')
  const commits: Array<{
    modeTransition?: boolean
    projectionSettings?: Record<string, string>
  }> = []
  spyOn(owner, 'commitDisplayedLayout').mockImplementation(
    async (
      _board,
      _before,
      _after,
      accept,
      modeTransition,
      projectionSettings
    ) => {
      commits.push({ modeTransition, projectionSettings })
      accept()
    }
  )
  spyOn(SettingsService, 'Get').mockResolvedValue('' as never)
  const saveSetting = spyOn(SettingsService, 'Set').mockResolvedValue(
    undefined as never
  )
  let viewport: Viewport = { x: 0, y: 0, zoom: 1 }
  let release = () => {}
  const blocker = owner.execute(
    () =>
      new Promise<void>((resolve) => {
        release = resolve
      })
  )
  await Promise.resolve()
  let movedTo: Viewport | undefined
  const camera = {
    layoutPending: () => false,
    trackLayout: () => {},
    camera: {
      move: async (target: () => Promise<Viewport>) => {
        movedTo = await target()
      },
    },
  }
  const host = {
    current: { clientWidth: 1000, clientHeight: 700 } as HTMLDivElement,
  }
  const hook = renderHook(() => {
    const [display, setNodes] = useState<Node[]>([])
    const controller = useCanvasProjectionController({
      owner,
      nodes: display,
      setNodes,
      setEdges: () => {},
      host,
      flow: { getViewport: () => viewport, setViewport: async () => true },
      camera: camera as never,
      repoPath: '/repo',
      report: mock(),
      reconcileSelection: mock(),
    })
    return { controller }
  })
  const numericNodes = nodes.map((node, index) => ({
    ...node,
    id: String(index + 1),
  }))
  const numericEdges = initialEdges.map((item) => ({
    ...item,
    source: String(nodes.findIndex((node) => node.id === item.source) + 1),
    target: String(nodes.findIndex((node) => node.id === item.target) + 1),
  }))
  act(() =>
    hook.result.current.controller.reconcile(
      board,
      { nodes: numericNodes, edges: numericEdges, pairingOrders: orders },
      []
    )
  )
  const transition = hook.result.current.controller.transitionMode('view')
  viewport = { x: -215, y: -90, zoom: 1.75 }
  host.current.clientWidth = 1300
  release()
  await act(async () => {
    await blocker
    await transition
  })
  expect(movedTo?.zoom).toBe(1.75)
  expect(movedTo?.x).toBe(335)
  expect(movedTo?.y).toBe(-148.75)

  expect(commits[0]).toEqual({
    modeTransition: true,
    projectionSettings: {
      canvas_mode: 'view',
      canvas_projection_group_spacing: '120',
      canvas_view_layout_width: String(
        host.current.clientWidth / viewport.zoom
      ),
    },
  })
  await act(async () => {
    await hook.result.current.controller.transitionMode('edit')
  })
  expect(commits[1]).toEqual({
    modeTransition: true,
    projectionSettings: {
      canvas_mode: 'edit',
      canvas_projection_group_spacing: '120',
    },
  })
  await act(async () => {
    await hook.result.current.controller.arrangeEdit()
  })
  expect(commits[2]?.projectionSettings).toEqual({
    canvas_projection_group_spacing: '120',
  })
  await act(async () => {
    await hook.result.current.controller.arrangeEdit(['1', '2'])
  })
  expect(commits[3]?.projectionSettings).toBeUndefined()
  expect(saveSetting).not.toHaveBeenCalled()
})
