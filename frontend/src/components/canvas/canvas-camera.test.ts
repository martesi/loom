import { describe, expect, it, mock } from 'bun:test'
import type { Viewport } from '@xyflow/react'
import { createCanvasCamera } from './canvas-camera'

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((done, fail) => {
    resolve = done
    reject = fail
  })
  return { promise, resolve, reject }
}

function fixture() {
  let visible: Viewport = { x: 0, y: 0, zoom: 2 }
  let now = 0
  let id = 0
  const frames = new Map<number, (time: number) => void>()
  const persist = mock(async (_viewport: Viewport) => {})
  const apply = mock((viewport: Viewport): unknown => {
    visible = viewport
  })
  const camera = createCanvasCamera({
    read: () => visible,
    apply,
    persist,
    report: () => {},
    clock: {
      now: () => now,
      request: (callback) => {
        frames.set(++id, callback)
        return id
      },
      cancel: (key) => frames.delete(key),
    },
  })
  function advance(time: number) {
    now = time
    const callbacks = [...frames.values()]
    frames.clear()
    for (const callback of callbacks) callback(time)
  }
  return {
    camera,
    persist,
    apply,
    advance,
    visible: () => visible,
    callbacks: () => [...frames.values()],
  }
}

describe('canvas camera intent', () => {
  it('retains a failure across cancellation before startup observation', async () => {
    const f = fixture()
    const failure = new Error('viewport failed')
    await expect(
      f.camera.move(async () => {
        throw failure
      })
    ).rejects.toThrow('viewport failed')
    const reservation = f.camera.reserve()
    f.camera.releaseReservation(reservation)
    let ready = 0
    const failures: unknown[] = []
    f.camera.observeStartup(
      () => {
        ready++
      },
      (error) => failures.push(error),
      new AbortController().signal
    )
    expect(failures).toEqual([failure])
    expect(ready).toBe(0)
    const gesture = f.camera.beginGesture()
    f.camera.endGesture(gesture, { x: 4, y: 0, zoom: 1 })
    expect(ready).toBe(1)
  })
  it('waits through repeated current failures until a later pan succeeds', async () => {
    const f = fixture()
    const failures: unknown[] = []
    let ready = 0
    const controller = new AbortController()
    const first = deferred<Viewport>()
    const initial = f.camera.move(() => first.promise)
    f.camera.observeStartup(
      () => {
        ready++
      },
      (error) => failures.push(error),
      controller.signal
    )
    const newer = f.camera.move(async () => {
      throw new Error('newer failed')
    })
    await expect(newer).rejects.toThrow('newer failed')
    expect(failures).toHaveLength(1)
    expect(ready).toBe(0)
    const repeat = f.camera.move(async () => {
      throw null
    })
    await expect(repeat).rejects.toBeNull()
    expect(failures).toEqual([expect.any(Error), null])
    const gesture = f.camera.beginGesture()
    expect(ready).toBe(0)
    f.camera.endGesture(gesture, { x: 9, y: 0, zoom: 1 })
    expect(ready).toBe(1)
    first.reject(new Error('stale'))
    await expect(initial).rejects.toThrow('stale')
    expect(failures).toHaveLength(2)
    expect(f.persist).toHaveBeenCalledTimes(1)
  })

  it('remains gated after a cancelled reservation until a valid camera succeeds', () => {
    const f = fixture()
    let ready = 0
    const controller = new AbortController()
    const pending = f.camera.reserve()
    f.camera.observeStartup(
      () => {
        ready++
      },
      () => {},
      controller.signal
    )
    f.camera.releaseReservation(pending)
    expect(ready).toBe(1)
  })

  it('cancels the startup observer without releasing media', () => {
    const f = fixture()
    const controller = new AbortController()
    const intent = f.camera.beginGesture()
    let ready = 0
    f.camera.observeStartup(
      () => {
        ready++
      },
      () => {},
      controller.signal
    )
    controller.abort()
    f.camera.endGesture(intent, { x: 1, y: 0, zoom: 1 })
    expect(ready).toBe(0)
  })

  it('captures synchronous and falsy application failures', async () => {
    const f = fixture()
    f.apply.mockImplementation(() => {
      throw false
    })
    const move = f.camera.move(async () => ({ x: 1, y: 0, zoom: 1 }))
    const failures: unknown[] = []
    let ready = 0
    f.camera.observeStartup(
      () => {
        ready++
      },
      (error) => failures.push(error),
      new AbortController().signal
    )
    await expect(move).rejects.toBe(false)
    expect(failures).toEqual([false])
    expect(ready).toBe(0)
    expect(f.persist).not.toHaveBeenCalled()
  })
  for (const operation of ['restore', 'fit'] as const) {
    it(`recovers from a failed ${operation} only after a successful later gesture`, async () => {
      const f = fixture()
      f.apply.mockImplementation(() =>
        Promise.reject(new Error('viewport failed'))
      )
      const failed =
        operation === 'restore'
          ? f.camera.restore({ x: 1, y: 2, zoom: 1 })
          : f.camera.move(async () => ({ x: 1, y: 2, zoom: 1 }))
      await expect(failed).rejects.toThrow('viewport failed')
      const controller = new AbortController()
      let done = false
      f.camera.observeStartup(
        () => {
          done = true
        },
        () => {},
        controller.signal
      )
      await Promise.resolve()
      expect(done).toBe(false)
      const gesture = f.camera.beginGesture()
      f.camera.updateGesture(gesture, { x: 20, y: 0, zoom: 1 })
      await Promise.resolve()
      expect(done).toBe(false)
      f.camera.endGesture(gesture, { x: 20, y: 0, zoom: 1 })
      expect(done).toBe(true)
      expect(f.persist).toHaveBeenCalledTimes(1)
    })
  }

  it('waits for a reserved command and releases a cancelled reservation', async () => {
    const f = fixture()
    const reservation = f.camera.reserve()
    let done = false
    f.camera.observeStartup(
      () => {
        done = true
      },
      () => {},
      new AbortController().signal
    )
    await Promise.resolve()
    expect(done).toBe(false)
    f.camera.releaseReservation(reservation)
    expect(done).toBe(true)
  })

  it('does not release a newer camera intent when an old reservation ends', async () => {
    const f = fixture()
    const reservation = f.camera.reserve()
    const target = deferred<Viewport>()
    const move = f.camera.move(() => target.promise)
    f.camera.releaseReservation(reservation)
    let done = false
    f.camera.observeStartup(
      () => {
        done = true
      },
      () => {},
      new AbortController().signal
    )
    await Promise.resolve()
    expect(done).toBe(false)
    target.resolve({ x: 1, y: 0, zoom: 1 })
    await move
    expect(done).toBe(true)
  })
  it('does not persist a rejected viewport application', async () => {
    const f = fixture()
    f.apply.mockImplementation(() => Promise.reject(new Error('apply failed')))
    await expect(
      f.camera.move(async () => ({ x: 1, y: 2, zoom: 1 }))
    ).rejects.toThrow('apply failed')
    expect(f.persist).not.toHaveBeenCalled()
    const failures: unknown[] = []
    f.camera.observeStartup(
      () => {},
      (error) => failures.push(error),
      new AbortController().signal
    )
    expect(failures).toEqual([expect.any(Error)])
  })

  it('waits for a superseding pending move and gesture', async () => {
    const f = fixture()
    const target = deferred<Viewport>()
    const old = f.camera.move(() => target.promise)
    const gesture = f.camera.beginGesture()
    let done = false
    f.camera.observeStartup(
      () => {
        done = true
      },
      () => {},
      new AbortController().signal
    )
    await Promise.resolve()
    expect(done).toBe(false)
    f.camera.endGesture(gesture, { x: 5, y: 0, zoom: 1 })
    expect(done).toBe(true)
    target.resolve({ x: 9, y: 0, zoom: 1 })
    expect(await old).toBe(false)
    expect(f.persist).toHaveBeenCalledWith({ x: 5, y: 0, zoom: 1 })
  })

  it('waits for the latest delayed command instead of an interrupted one', async () => {
    const f = fixture()
    const target = deferred<Viewport>()
    const moving = f.camera.move(() => target.promise)
    let done = false
    f.camera.observeStartup(
      () => {
        done = true
      },
      () => {},
      new AbortController().signal
    )
    await Promise.resolve()
    expect(done).toBe(false)
    target.resolve({ x: 10, y: 0, zoom: 1 })
    await moving
    expect(done).toBe(true)
    expect(f.persist).toHaveBeenCalledTimes(1)
  })
  it('interrupts recenter at the visible position when Fit is requested', async () => {
    const f = fixture()
    const recenter = f.camera.move(
      async () => ({ x: 100, y: 50, zoom: 2 }),
      100
    )
    await Promise.resolve()
    f.advance(50)
    const visible = f.visible()
    const fit = f.camera.move(async () => ({ x: -20, y: -30, zoom: 1 }), 100)
    expect(await recenter).toBe(false)
    await Promise.resolve()
    expect(f.visible()).toEqual(visible)
    f.advance(150)
    expect(await fit).toBe(true)
    expect(f.visible()).toEqual({ x: -20, y: -30, zoom: 1 })
    expect(f.persist).toHaveBeenCalledTimes(1)
  })

  it('ignores a delayed Fit target after a later recenter intent', async () => {
    const f = fixture()
    const target = deferred<Viewport>()
    const fit = f.camera.move(() => target.promise)
    const recenter = f.camera.move(async () => ({ x: 10, y: 20, zoom: 2 }))
    expect(await recenter).toBe(true)
    target.resolve({ x: 300, y: 400, zoom: 1 })
    expect(await fit).toBe(false)
    expect(f.visible()).toEqual({ x: 10, y: 20, zoom: 2 })
    expect(f.persist).toHaveBeenCalledTimes(1)
  })

  it('serializes writes so a slower old save cannot overwrite the latest view', async () => {
    const first = deferred<void>()
    const writes: Viewport[] = []
    const f = fixture()
    f.persist.mockImplementation((viewport) => {
      writes.push(viewport)
      return writes.length === 1 ? first.promise : Promise.resolve()
    })
    f.camera.accept({ x: 1, y: 2, zoom: 2 })
    f.camera.accept({ x: 3, y: 4, zoom: 2 })
    expect(writes).toEqual([{ x: 1, y: 2, zoom: 2 }])
    first.resolve()
    await first.promise
    await Promise.resolve()
    await Promise.resolve()
    expect(writes).toEqual([
      { x: 1, y: 2, zoom: 2 },
      { x: 3, y: 4, zoom: 2 },
    ])
  })

  it('does not apply or persist an already queued stale animation callback', async () => {
    const f = fixture()
    const old = f.camera.move(async () => ({ x: 100, y: 50, zoom: 2 }), 100)
    await Promise.resolve()
    const stale = f.callbacks()[0]
    const latest = f.camera.move(async () => ({ x: 5, y: 8, zoom: 2 }))
    expect(await old).toBe(false)
    expect(await latest).toBe(true)
    stale(100)
    expect(f.visible()).toEqual({ x: 5, y: 8, zoom: 2 })
    expect(f.persist).toHaveBeenCalledTimes(1)
  })

  it('drops a queued save as soon as a later intent is accepted', async () => {
    const first = deferred<void>()
    const target = deferred<Viewport>()
    const writes: Viewport[] = []
    const f = fixture()
    f.persist.mockImplementation((viewport) => {
      writes.push(viewport)
      return writes.length === 1 ? first.promise : Promise.resolve()
    })
    f.camera.accept({ x: 1, y: 0, zoom: 2 })
    f.camera.accept({ x: 2, y: 0, zoom: 2 })
    const latest = f.camera.move(() => target.promise)
    first.resolve()
    await first.promise
    await Promise.resolve()
    await Promise.resolve()
    expect(writes).toEqual([{ x: 1, y: 0, zoom: 2 }])
    target.resolve({ x: 3, y: 0, zoom: 2 })
    expect(await latest).toBe(true)
    expect(writes).toEqual([
      { x: 1, y: 0, zoom: 2 },
      { x: 3, y: 0, zoom: 2 },
    ])
  })

  it('settles an interrupted animation and ignores callbacks after disposal', async () => {
    const f = fixture()
    const moving = f.camera.move(async () => ({ x: 100, y: 0, zoom: 2 }), 100)
    await Promise.resolve()
    const stale = f.callbacks()[0]
    f.camera.dispose()
    expect(await moving).toBe(false)
    stale(100)
    expect(f.visible()).toEqual({ x: 0, y: 0, zoom: 2 })
    expect(f.persist).toHaveBeenCalledTimes(0)
  })

  it('drains an accepted queued save after disposal', async () => {
    const first = deferred<void>()
    const f = fixture()
    const writes: Viewport[] = []
    f.persist.mockImplementation((viewport) => {
      writes.push(viewport)
      return writes.length === 1 ? first.promise : Promise.resolve()
    })
    f.camera.accept({ x: 1, y: 0, zoom: 2 })
    f.camera.accept({ x: 2, y: 0, zoom: 2 })
    f.camera.dispose()
    const drained = f.camera.drain()
    first.resolve()
    await drained
    expect(writes).toEqual([
      { x: 1, y: 0, zoom: 2 },
      { x: 2, y: 0, zoom: 2 },
    ])
  })

  it('fails closed when a viewport write has an unknown outcome', async () => {
    const f = fixture()
    const first = deferred<void>()
    f.persist.mockImplementation(() => first.promise)
    f.camera.accept({ x: 1, y: 0, zoom: 2 })
    f.camera.accept({ x: 2, y: 0, zoom: 2 })
    first.reject(new Error('unknown write outcome'))
    await f.camera.drain()
    f.camera.accept({ x: 3, y: 0, zoom: 2 })
    expect(f.persist).toHaveBeenCalledTimes(1)
  })

  it('rejects a late physical gesture after a newer command', async () => {
    const f = fixture()
    const gesture = f.camera.beginGesture()
    f.camera.updateGesture(gesture, { x: 20, y: 0, zoom: 2 })
    const move = f.camera.move(async () => ({ x: 100, y: 0, zoom: 2 }), 100)
    await Promise.resolve()
    f.advance(50)
    const current = f.visible()
    f.camera.endGesture(gesture, { x: -500, y: 0, zoom: 2 })
    expect(f.visible()).toEqual(current)
    f.advance(100)
    expect(await move).toBe(true)
    expect(f.persist).toHaveBeenCalledTimes(1)
  })
})
